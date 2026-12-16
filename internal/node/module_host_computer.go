//go:build !sailry_no_computer

package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/fantasy"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/computer"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h nodeModuleHost) checkComputerEnabled(ctx context.Context) error {
	installed, pluginEnabled, err := h.PluginInstalled(ctx, "computer")
	if err != nil {
		return err
	}
	if installed {
		if !pluginEnabled {
			return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "plugin is disabled"}
		}
		return nil
	}
	enabled, err := h.ComputerEnabled(ctx)
	if err != nil {
		return err
	}
	if !enabled {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "computer use is disabled"}
	}
	return nil
}

func (h nodeModuleHost) ComputerEnabled(ctx context.Context) (bool, error) {
	var settings protocol.ComputerSettings
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var readErr error
		settings, readErr = store.ReadComputerSettings(ctx, db)
		return readErr
	})
	if err != nil {
		return false, err
	}
	if !settings.Enabled {
		return false, nil
	}
	// When enabled by default (never explicitly saved) and the bundled helper
	// is not staged on this build/host, gracefully skip attaching computer tools
	// instead of failing ordinary chat turns.
	if settings.Revision == 0 {
		if ok, _ := h.node.nativeComputerAvailable(); !ok {
			return false, nil
		}
	}
	return true, nil
}

// The helper's batch command accepts arbitrary CLI operations. Keep using
// individually captured tools instead. This allowlist controls order only;
// it never grants read-only status or changes approvals.
func computerSequence(name string) *engine.ToolSequence {
	policy := &engine.ToolSequence{Limit: 4}
	switch name {
	case "desktop_get", "desktop_is", "desktop_wait", "desktop_find", "desktop_snapshot",
		"desktop_list_apps", "desktop_list_windows", "desktop_list_surfaces", "desktop_skills_get":
		policy.Observation = true
	}
	return policy
}

// Computer tools are optional. A failed helper must not tear down the other
// modules already bound for a turn. Only retry initialize, never a tool call.
func (h nodeModuleHost) ConnectComputerMCP(ctx context.Context, inv *store.AgentInvocation, catalog moduleapi.CatalogSpec) ([]engine.Tool, error) {
	for attempt := 1; ; attempt++ {
		tools, err := h.connectComputerMCP(ctx, inv, catalog, attempt > 1)
		if err == nil {
			return tools, nil
		}
		if terminal := terminalMCPBindingError(err); terminal != nil {
			return nil, terminal
		}
		if ctx.Err() != nil {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "MCP startup was cancelled"}
		}
		if !computerStartupUnavailable(err) {
			return nil, err
		}
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Message != mcp.StdioHandshakeExit || attempt > 1 {
			slog.Warn("computer tools unavailable for this turn", "attempts", attempt)
			return nil, nil
		}
		// Acquire released the failed helper and its overlay lease. Recheck the
		// feature and attach a fresh lease before trying again.
		select {
		case <-ctx.Done():
			return nil, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "MCP startup was cancelled"}
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Acquire and ListCached can join a transport fault with an independent
// cleanup failure. Preserve any error outside the optional availability case.
func computerStartupUnavailable(err error) bool {
	switch e := err.(type) {
	case *protocol.Fault:
		return e.Code == protocol.ErrorCodeUnavailable
	case interface{ Unwrap() []error }:
		for _, cause := range e.Unwrap() {
			if !computerStartupUnavailable(cause) {
				return false
			}
		}
		return len(e.Unwrap()) != 0
	case interface{ Unwrap() error }:
		return computerStartupUnavailable(e.Unwrap())
	default:
		return false
	}
}

func (h nodeModuleHost) connectComputerMCP(ctx context.Context, inv *store.AgentInvocation, catalog moduleapi.CatalogSpec, legacyHandshake bool) ([]engine.Tool, error) {
	if ctx.Err() != nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "MCP startup was cancelled"}
	}
	ctx = store.WithUser(ctx, inv.User)
	if err := h.checkComputerEnabled(ctx); err != nil {
		return nil, err
	}
	nativeLaunch, err := h.node.nativeComputerInvocation()
	if err != nil {
		return nil, err
	}
	userID := inv.StorageUser.String()
	if inv.StorageUser == (protocol.UserID{}) {
		userID = "local"
	}
	owner := userID + "\x00" + nativeComputerOverlayOwner
	session, attached, detach := h.node.computerOverlay.AttachSession(owner, true, nativeLaunch, inv.Session.ID.String())
	env := make(map[string]string, len(nativeLaunch.Env)+1)
	for k, v := range nativeLaunch.Env {
		env[k] = v
	}
	if attached {
		env[computer.SessionVariable] = session
	}
	cmd, args := computer.Disclaim(nativeLaunch.Command, []string{"mcp"})
	keepImages := uint64(3)
	prepared := mcp.Configuration{
		User:   userID,
		Server: "desktop",
		Launch: mcp.Launch{
			Kind:        "stdio",
			Command:     cmd,
			Args:        args,
			Directory:   nativeLaunch.Directory,
			Env:         env,
			Environment: nativeLaunch.Environment,
		},
		Options: protocol.PluginMcpOptions{
			// Each turn owns its transport. The Node's Screen serializes all
			// conflicting calls through transport completion. A second lock
			// across every desktop server would also block unrelated windows.
			Exclusive:  false,
			KeepImages: &keepImages,
			Reuse:      false,
		},
		// The pool owns cleanup even if startup fails or cancellation leaves
		// an interrupted helper draining after its turn has settled.
		Release: func() error { detach(); return nil },
		Validate: func(ctx context.Context) error {
			return h.checkComputerEnabled(store.WithUser(ctx, inv.User))
		},
	}
	if legacyHandshake {
		// The SDK can fall back from server/discover to initialize on a live
		// stream. Older helpers that exit on discover need a new stream instead.
		prepared.Launch.ProtocolVersion = "2025-11-25"
	}
	lease, err := h.node.plugins.mcp.Acquire(ctx, prepared)
	if err != nil {
		return nil, err
	}
	descriptors, err := lease.ListCached(ctx)
	if err != nil {
		return nil, errors.Join(err, lease.Close())
	}
	var closeOnce sync.Once
	var closeErr error
	screenTask := h.node.computerScreen.Task(computerTaskLabel(inv))
	closeLease := func() error {
		closeOnce.Do(func() {
			screenTask.Finish()
			h.node.computerMirror.ClearTurn(inv.Session.ID.String(), inv.Run.Turn.String())
			closeErr = lease.Close()
		})
		return closeErr
	}
	specsByName := make(map[string]moduleapi.ToolSpec, len(catalog.Tools))
	for _, spec := range catalog.Tools {
		specsByName[spec.Name] = spec
	}
	var tools []engine.Tool
	for _, descriptor := range descriptors {
		spec, allowed := specsByName[descriptor.Name]
		if !allowed || !spec.Available(inv) {
			continue
		}
		body, err := json.Marshal(descriptor.InputSchema)
		if err != nil {
			return nil, errors.Join(err, closeLease())
		}
		var schema map[string]any
		if json.Unmarshal(body, &schema) != nil || schema["type"] != "object" {
			return nil, errors.Join(&protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "MCP tool input schema must describe an object"}, closeLease())
		}
		readOnly := descriptor.Annotations != nil && descriptor.Annotations.ReadOnlyHint
		// agent-desktop 1.4.1 omits annotations. Scheduling a known window
		// observation does not change its approval or transport semantics.
		canObserve := descriptor.Annotations == nil || readOnly
		if descriptor.Name == "desktop_mouse_click" {
			props, _ := schema["properties"].(map[string]any)
			if props["window_xy"] == nil || props["window_id"] == nil {
				continue // older helpers only accept absolute coordinates
			}
			delete(props, "xy")
			schema["required"] = []any{"window_id", "window_xy"}
			body, err = json.Marshal(schema)
			if err != nil {
				return nil, errors.Join(err, closeLease())
			}
			readOnly = false
		}
		desc := descriptor.Description
		if spec.Description != "" {
			desc = spec.Description
		}
		descriptorName := descriptor.Name
		tool := engine.Tool{
			Definition:    fantasy.FunctionTool{Name: spec.Name, Description: desc, InputSchema: schema},
			SchemaJSON:    body,
			ReadOnly:      readOnly,
			Sequence:      computerSequence(spec.Name),
			Deferred:      !spec.Initial,
			Approval:      !readOnly,
			Binding:       &store.ApprovalBinding{Module: h.moduleID, Tool: spec.Name},
			MCPAuthority:  lease.AuthorityKey(),
			Instruction:   strings.TrimSpace(catalog.Instructions),
			SearchLabels:  spec.SearchLabels(),
			LegacyPackage: spec.LegacyPackage,
			LegacyServer:  spec.LegacyServer,
			LegacyName:    spec.LegacyName,
			Close:         closeLease,
		}
		tool.Execute = func(ctx context.Context, call canonical.ToolRequest) engine.ToolResult {
			var arguments map[string]any
			if json.Unmarshal(call.Arguments, &arguments) != nil {
				return workspaceToolFault(&protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid MCP tool arguments"})
			}
			release, err := screenTask.AcquireOperation(ctx, descriptorName, arguments, canObserve, func(owner string) func() { return h.node.computerWait(inv, owner) })
			if err != nil {
				if errors.Is(err, computer.ErrWindowClick) {
					return workspaceToolFault(&protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: err.Error()})
				}
				if errors.Is(err, computer.ErrScreenTimeout) {
					return workspaceToolFault(&protocol.Fault{Code: protocol.ErrorCodeBusy, Message: err.Error()})
				}
				return workspaceToolFault(&protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "waiting for the executor screen was cancelled"})
			}
			hintApp, hintWindow, _ := computerToolOutcome(arguments, nil)
			activityToken := h.node.computerMirror.BeginActivity(computer.Activity{
				SessionID: inv.Session.ID.String(),
				TurnID:    inv.Run.Turn.String(),
				Tool:      spec.Name,
				App:       hintApp,
				WindowID:  hintWindow,
				Label:     spec.Name,
				Mutating:  !readOnly,
			})
			result, err := lease.CallTracked(ctx, descriptorName, arguments, readOnly, func(ctx context.Context, request *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
				return h.node.agent.Elicit(ctx, inv.Run.Turn, call, request)
			}, release)
			doneApp, doneWindow, data := computerToolOutcome(arguments, result)
			if descriptorName == "desktop_list_windows" {
				if canObserve && err == nil && result != nil && !result.IsError {
					screenTask.RecordWindows(data)
				} else {
					screenTask.RecordWindows(nil)
				}
			}
			h.node.computerMirror.EndActivity(activityToken, doneApp, doneWindow)
			if err != nil {
				return workspaceToolFault(err)
			}
			boundToolImages(result)
			remaining := keepImages
			result.Content = slices.DeleteFunc(result.Content, func(content sdk.Content) bool {
				if _, image := content.(*sdk.ImageContent); !image {
					return false
				}
				if remaining == 0 {
					return true
				}
				remaining--
				return false
			})
			return engine.ToolResult{Value: result, Format: canonical.MCP, Error: result.IsError || data == nil}
		}
		tools = append(tools, tool)
	}
	if len(tools) == 0 {
		return nil, closeLease()
	}
	return tools, nil
}
