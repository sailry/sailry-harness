package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"charm.land/fantasy"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/computer"
	"github.com/sailry/sailry-harness/internal/node/externalbrowser"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/host"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type nodeModuleHost struct {
	node              *Node
	moduleID          string
	wakeNamespace     string
	turnSession       protocol.SessionID
	browserBg         *browserBackgroundTracker
	discussionProject bool // Set only for the registered discussion project module.
	projectWorkPolicy bool // Derived from the assembled module, not its request.
}

var (
	_ moduleapi.Host                = nodeModuleHost{}
	_ moduleapi.MediaHost           = nodeModuleHost{}
	_ moduleapi.CapabilityMediaHost = nodeModuleHost{}
	_ moduleapi.MediaOptionsHost    = nodeModuleHost{}
	_ moduleapi.SpeechHost          = nodeModuleHost{}
	_ moduleapi.SpeechModelHost     = nodeModuleHost{}
	_ moduleapi.SpeechReferenceHost = nodeModuleHost{}
)

func (node *Node) moduleHostFor(m moduleapi.Module) nodeModuleHost {
	host := nodeModuleHost{node: node}
	if m == nil {
		return host
	}
	host.moduleID = m.ID()
	host.browserBg = &browserBackgroundTracker{}
	_, host.projectWorkPolicy = m.(moduleapi.ProjectWorkDefaultsProvider)
	if provider, ok := m.(moduleapi.WakeProvider); ok {
		host.wakeNamespace = provider.WakeNamespace()
	}
	return host
}

func (node *Node) moduleHostByID(moduleID string) nodeModuleHost {
	for _, m := range node.modules.Modules {
		if m.ID() == moduleID {
			return node.moduleHostFor(m)
		}
	}
	return nodeModuleHost{node: node, moduleID: moduleID}
}

func (h nodeModuleHost) AuthorizeCommand(ctx context.Context, caller protocol.NodeID, request protocol.Request) error {
	if h.node == nil || h.node.profile == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node storage is unavailable"}
	}
	_, err := h.node.authorizeCommand(ctx, caller, request)
	return err
}

func (h nodeModuleHost) OpenModuleDB(ctx context.Context, namespace string) (moduleapi.ModuleDB, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return nil, core.ErrStopped
	}
	return h.node.profile.Store.OpenModuleDB(ctx, namespace)
}

func (h nodeModuleHost) PrepareDatabaseOperation(ctx context.Context, command protocol.Command) (store.DatabaseOperation, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return store.DatabaseOperation{}, core.ErrStopped
	}
	var prepared store.DatabaseOperation
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		prepared, err = store.PrepareDatabase(ctx, db, h.node.profile.Ownership.Path, command)
		return err
	})
	return prepared, err
}

func (h nodeModuleHost) WorkspaceRoot(ctx context.Context, worktree protocol.WorktreeID, allowMissing bool) (string, error) {
	if h.node == nil {
		return "", core.ErrStopped
	}
	return h.node.workspaceRoot(ctx, worktree, allowMissing)
}

func (h nodeModuleHost) TerminalEnvironment() []string {
	if h.node == nil {
		return nil
	}
	return h.node.environment.TerminalValues()
}

func (h nodeModuleHost) SandboxTerminal(root string, command, environment []string) ([]string, []string, func(), error) {
	if h.node == nil || h.node.processes == nil {
		return nil, nil, nil, core.ErrStopped
	}
	return h.node.processes.SandboxTerminal(root, command, environment)
}

func (h nodeModuleHost) ListWSLDistributions(ctx context.Context, env []string) ([]protocol.WslDistribution, error) {
	if h.node == nil || h.node.wsl == nil {
		return nil, nil
	}
	return h.node.wsl.List(ctx, env)
}

func (h nodeModuleHost) Transfers() *files.Transfers {
	if h.node == nil {
		return nil
	}
	return h.node.transfers
}

func (h nodeModuleHost) HostInstallations() *host.Installations {
	if h.node == nil {
		return nil
	}
	return h.node.hostInstalls
}

func (h nodeModuleHost) Link() *link.Link {
	if h.node == nil {
		return nil
	}
	return h.node.Link()
}

func (h nodeModuleHost) RecoverTerminals(ctx context.Context) error {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return core.ErrStopped
	}
	return h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error { return store.RecoverTerminals(ctx, db) })
}

func (h nodeModuleHost) SaveTerminal(ctx context.Context, info protocol.TerminalInfo, notify bool) error {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return core.ErrStopped
	}
	if notify {
		if err := h.node.begin(); err != nil {
			return err
		}
		defer h.node.work.Done()
	}
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		changes, err := store.SaveTerminal(ctx, db, info, notify)
		if err == nil {
			_, err = store.RecordEvents(ctx, db, h.node.ID(), changes)
		}
		return err
	})
	if err == nil {
		h.node.publish()
	}
	return err
}

func (h nodeModuleHost) ListWorktreeTerminals(ctx context.Context, worktree protocol.WorktreeID) ([]protocol.TerminalInfo, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return nil, core.ErrStopped
	}
	values := []protocol.TerminalInfo{}
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		snapshot, err := store.Snapshot(ctx, db, h.node.ID())
		for _, value := range snapshot.Terminals {
			if value.Worktree != nil && *value.Worktree == worktree {
				values = append(values, value)
			}
		}
		return err
	})
	return values, err
}

func (h nodeModuleHost) ListSSHTerminals(ctx context.Context, profile protocol.SshID, caller protocol.NodeID) ([]protocol.TerminalInfo, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return nil, core.ErrStopped
	}
	var values []protocol.TerminalInfo
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		values, err = store.ListSshTerminals(ctx, db, profile, caller)
		return err
	})
	return values, err
}

func (h nodeModuleHost) ReadTerminalSettings(ctx context.Context) (protocol.TerminalSettings, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return protocol.TerminalSettings{}, core.ErrStopped
	}
	var settings protocol.TerminalSettings
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		settings, err = store.ReadTerminalSettings(ctx, db)
		return err
	})
	return settings, err
}

func (h nodeModuleHost) SaveTerminalSettings(ctx context.Context, settings protocol.TerminalSettings) (protocol.TerminalSettings, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return protocol.TerminalSettings{}, core.ErrStopped
	}
	var saved protocol.TerminalSettings
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var changes []protocol.Event
		var err error
		saved, changes, err = store.SaveTerminalSettings(ctx, db, settings)
		if err == nil {
			_, err = store.RecordEvents(ctx, db, h.node.ID(), changes)
		}
		return err
	})
	if err == nil {
		h.node.publish()
	}
	return saved, err
}

func (h nodeModuleHost) ReadSSHProfile(ctx context.Context, id protocol.SshID, revision uint64) (protocol.SshProfile, protocol.SshCredential, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return protocol.SshProfile{}, protocol.SshCredential{}, core.ErrStopped
	}
	var profile protocol.SshProfile
	var credential protocol.SshCredential
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		profile, credential, err = store.ReadSsh(ctx, db, id, revision)
		return err
	})
	return profile, credential, err
}

func (h nodeModuleHost) BrowserAvailable(inv *store.AgentInvocation) bool {
	return h.node.browsers.available(inv.Caller)
}

func (h nodeModuleHost) ExternalBrowserAvailable() bool {
	return h.node.externalBrowser.Available()
}

func (h nodeModuleHost) ExternalBrowserEnabled(ctx context.Context) (bool, error) {
	var enabled bool
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		settings, err := store.ReadExternalBrowserSettings(ctx, db)
		if err != nil {
			return err
		}
		enabled = settings.Enabled
		return nil
	})
	return enabled, err
}

func (h nodeModuleHost) checkExternalBrowserEnabled(ctx context.Context) error {
	installed, pluginEnabled, err := h.PluginInstalled(ctx, "external-browser")
	if err != nil {
		return err
	}
	if installed {
		if !pluginEnabled {
			return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "plugin is disabled"}
		}
		return nil
	}
	enabled, err := h.ExternalBrowserEnabled(ctx)
	if err != nil {
		return err
	}
	if !enabled {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "external browser is disabled"}
	}
	return nil
}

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

func (h nodeModuleHost) ConnectComputerMCP(ctx context.Context, inv *store.AgentInvocation, catalog moduleapi.CatalogSpec) ([]engine.Tool, error) {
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
	session, attached := h.node.computerOverlay.Attach(owner, true, nativeLaunch)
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
			Exclusive:  true,
			KeepImages: &keepImages,
			Reuse:      false,
		},
		Validate: func(ctx context.Context) error {
			return h.checkComputerEnabled(store.WithUser(ctx, inv.User))
		},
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
			h.node.computerMirror.ClearActive(inv.Session.ID.String())
			screenTask.Finish()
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
		desc := descriptor.Description
		if spec.Description != "" {
			desc = spec.Description
		}
		descriptorName := descriptor.Name
		tool := engine.Tool{
			Definition:    fantasy.FunctionTool{Name: spec.Name, Description: desc, InputSchema: schema},
			SchemaJSON:    body,
			ReadOnly:      readOnly,
			Concurrent:    readOnly,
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
			release, err := screenTask.Acquire(ctx, func(owner string) func() { return h.node.computerWait(inv, owner) })
			if err != nil {
				if errors.Is(err, computer.ErrScreenTimeout) {
					return workspaceToolFault(&protocol.Fault{Code: protocol.ErrorCodeBusy, Message: err.Error()})
				}
				return workspaceToolFault(&protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "waiting for the executor screen was cancelled"})
			}
			hintApp, hintWindow := extractComputerToolHint(arguments, nil)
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
			doneApp, doneWindow := extractComputerToolHint(arguments, result)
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
			return engine.ToolResult{Value: result, Format: canonical.MCP, Error: result.IsError}
		}
		tools = append(tools, tool)
	}
	if len(tools) == 0 {
		return nil, closeLease()
	}
	return tools, nil
}

func (h nodeModuleHost) ExternalBrowserCloseOnCancel(ctx context.Context, session protocol.SessionID) func() error {
	var closing sync.Once
	return func() error {
		if ctx.Err() != nil {
			closing.Do(func() { h.node.externalBrowser.Close(session) })
		}
		return nil
	}
}

func (h nodeModuleHost) PluginCaptured(inv *store.AgentInvocation, name string) (protocol.PluginReference, bool) {
	for _, ref := range inv.Turn.Plugins {
		if ref.Name == name && legacyNativeToolPackage(ref.Name, ref.Digest) {
			return ref, true
		}
	}
	return protocol.PluginReference{}, false
}

func (h nodeModuleHost) PluginInstalled(ctx context.Context, name string) (bool, bool, error) {
	var installed, enabled bool
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		current, err := store.ReadPlugin(ctx, db, name)
		if err != nil {
			return err
		}
		if current != nil && legacyNativeToolPackage(name, current.Summary.Digest) {
			installed = true
			enabled = current.Summary.Enabled
		} else if current != nil {
			if _, isNative := store.NativeStorageReference(name); isNative {
				// Native modules cannot borrow a persisted namespace occupied by
				// a third-party package.
				installed = true
			}
		}
		return nil
	})
	return installed, enabled, err
}

func (h nodeModuleHost) EnabledPackageNamesForAction(ctx context.Context, action string) ([]string, error) {
	names := []string{}
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		infos, err := store.ReadPluginInfos(ctx, db)
		if err != nil {
			return err
		}
		for _, info := range infos {
			if info.Summary.Enabled && info.Summary.Compatibility.Kind == "compatible" && info.Extension != nil && slices.Contains(info.Extension.Actions, protocol.PluginAction(action)) {
				names = append(names, info.Summary.Name)
			}
		}
		return nil
	})
	return names, err
}

func (h nodeModuleHost) pluginGateEnabled(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	installed, enabled, err := h.PluginInstalled(ctx, name)
	if err != nil {
		return err
	}
	if installed && !enabled {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "plugin is disabled"}
	}
	return nil
}

func (h nodeModuleHost) ListLocalModels(_ context.Context, kind protocol.ModelsKind) ([]protocol.ModelsLocalModel, error) {
	if h.node.localModels == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "local models are unavailable"}
	}
	return h.node.localModels.registry.List(kind)
}

func (h nodeModuleHost) ConnectionCatalog(ctx context.Context, inv *store.AgentInvocation) (store.ConnectionCatalog, error) {
	return h.node.connectionCatalog(ctx, inv)
}

func (h nodeModuleHost) CaptureConnectionTargets(inv *store.AgentInvocation, targets []protocol.ConnectionResource) {
	inv.ConnectionTargets = targets
}

func (h nodeModuleHost) RunWorkspaceOperation(ctx context.Context, inv *store.AgentInvocation, op protocol.ToolOperation, args json.RawMessage) (protocol.Output, error) {
	if store.DiscussionOnly(inv.Session) && !inv.FullConversationTools {
		return protocol.Output{}, permissionDenied()
	}
	readOnly, _ := operations.Policy(op)
	if !readOnly {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "workflow helper only runs read-only workspace operations"}
	}
	command, err := operations.Command(op, args, inv.Run.Worktree, inv.Session.ID, inv.Run.Turn, inv.Worktree.Project, true)
	if err != nil {
		return protocol.Output{}, err
	}
	request := protocol.NewRequest(h.node.ID(), command)
	turn := inv.Run.Turn
	effect := &workspaceCompletion{turn: &turn}
	defer effect.close()
	return h.node.workspaceIO(ctx, inv.Caller, request, nil, effect)
}

func (h nodeModuleHost) WorkspaceTool(inv *store.AgentInvocation, cfg moduleapi.WorkspaceToolConfig) (engine.Tool, error) {
	spec := cfg.Spec
	var schema map[string]any
	if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
		return engine.Tool{}, err
	}
	readOnly, concurrent := spec.ReadOnly, spec.Concurrent
	if spec.Operation != "" {
		readOnly, concurrent = operations.Policy(spec.Operation)
	}
	op := spec.Operation
	binding := &store.ApprovalBinding{Module: h.moduleID, Tool: spec.Name, Operation: &op}
	var artifactScope *protocol.PluginContext
	run := h.node.workspaceIO
	approvedRequest := store.ApprovedWorkspaceRequest
	if cfg.ArtifactPackage.Name != "" {
		artifactScope = &protocol.PluginContext{
			Package: cfg.ArtifactPackage, Session: &inv.Session.ID, Turn: &inv.Run.Turn,
			Worktree: &inv.Run.Worktree, Surface: protocol.PluginDesktopSurface{Kind: "workspace"},
		}
		if op == protocol.ToolOperationWriteArtifact {
			binding.ArtifactPackage = &artifactScope.Package
		}
		if inv.Session.IsSailryBotDiscussion() && !inv.FullConversationTools {
			switch op {
			case protocol.ToolOperationListArtifacts, protocol.ToolOperationReadArtifact, protocol.ToolOperationWriteArtifact:
				binding.DiscussionDocument = true
				binding.ArtifactPackage = &artifactScope.Package
				run = h.node.discussionDocumentIO
				approvedRequest = store.ApprovedDiscussionDocumentRequest
			default:
				return engine.Tool{}, permissionDenied()
			}
		}
	}
	if store.DiscussionOnly(inv.Session) && !inv.FullConversationTools && !store.IsDiscussionDocumentBinding(binding) {
		return engine.Tool{}, permissionDenied()
	}
	if op == protocol.ToolOperationRunCommand && inv.Turn.Config.Mode == protocol.WorkModePlan {
		spec.Description = planRunCommandDescription
	}
	var mu sync.Mutex
	calls := map[string]*workspaceToolCall{}
	preparedArgs := map[string]json.RawMessage{}
	tool := engine.Tool{
		Definition:      fantasy.FunctionTool{Name: spec.Name, Description: spec.Description, InputSchema: schema},
		SchemaJSON:      spec.Parameters,
		ReadOnly:        readOnly,
		Concurrent:      concurrent,
		StreamRead:      spec.StreamRead && inv.Worktree.Project != nil && readOnly && concurrent,
		Deferred:        !spec.Initial,
		Approval:        !readOnly,
		Binding:         binding,
		LegacyPackage:   spec.LegacyPackage,
		LegacyName:      spec.LegacyName,
		Instruction:     strings.TrimSpace(cfg.Instruction),
		TurnInstruction: cfg.TurnInstruction,
		ContextParts:    cfg.ContextParts,
		SearchLabels:    spec.SearchLabels(),
	}
	if cfg.FileWritePaths {
		switch op {
		case protocol.ToolOperationReadFile, protocol.ToolOperationReadFileLines, protocol.ToolOperationReadNotebook,
			protocol.ToolOperationWriteFile, protocol.ToolOperationEditFile, protocol.ToolOperationApplyChanges,
			protocol.ToolOperationDeleteFile, protocol.ToolOperationMoveFile, protocol.ToolOperationEditNotebook:
			tool.FilePaths = func(call canonical.ToolRequest) []string {
				paths := collectFileArgPaths(op, call.Arguments)
				for i, path := range paths {
					paths[i] = workspaceFileKey(inv.Worktree.Path, path)
				}
				return paths
			}
		}
	}
	tool.ReleasePrepared = func(call canonical.ToolRequest) {
		mu.Lock()
		delete(calls, call.ID)
		delete(preparedArgs, call.ID)
		mu.Unlock()
	}
	observed := workspaceRevisions{worktreeID: inv.Run.Worktree, worktree: inv.Worktree.Path}
	fullFiles := inv.Turn.Config.Permission == protocol.PermissionFull && externalFileOperation(op)
	externalReadFiles := !fullFiles && externalReadFileOperation(op)
	if observesRevisions(op) {
		tool.ObserveHistory = observed.update
	}
	tool.Prepare = func(ctx context.Context, call canonical.ToolRequest) error {
		args := call.Arguments
		if cfg.PrepareArgs != nil {
			var err error
			args, err = cfg.PrepareArgs(ctx, args)
			if err != nil {
				return err
			}
		}
		worktree := filepath.Clean(inv.Worktree.Path)
		var scope externalFileScope
		if fullFiles || externalReadFiles {
			worktree = resolvedPath(worktree)
			canonical := func(path string) (string, error) {
				return localPath(worktree, canonicalPath(resolveRelativeExternalPath(worktree, path))), nil
			}
			var err error
			if args, err = fileArgPaths(op, args, canonical); err != nil {
				return err
			}
			paths := collectFileArgPaths(op, args)
			scope.root = externalRoot(worktree, paths)
			if scope.root != "" {
				if externalReadFiles {
					for _, path := range paths {
						if filepath.IsAbs(path) && !withinWorkspace(filepath.Clean(path), worktree) {
							if err := h.node.checkExternalReadAllowed(op, path); err != nil {
								return err
							}
						}
					}
				}
				for _, path := range paths {
					if !filepath.IsAbs(path) {
						scope.worktree = worktree
						break
					}
				}
			}
		}
		args, err := observed.resolve(op, args)
		if err != nil {
			return err
		}
		root := worktree
		if scope.root != "" {
			root = scope.root
			if args, err = fileArgPaths(op, args, func(path string) (string, error) { return rootPath(worktree, root, path) }); err != nil {
				return err
			}
		}
		if !readOnly {
			if err := h.node.locks.waitFiles(ctx, root, collectFileArgPaths(op, args)); err != nil {
				return err
			}
		}
		command, patchChanges, err := h.node.prepareWorkspaceToolCommand(ctx, inv, op, args, root)
		if err != nil {
			return err
		}
		if target, ok := commandWorktree(command); ok && target != inv.Run.Worktree {
			allowed := false
			if inv.Worktree.Project != nil {
				err = h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
					capture, e := store.ReadProjectWorktree(ctx, db, target)
					if e != nil {
						return e
					}
					allowed = capture.Project.ID == *inv.Worktree.Project
					return nil
				})
				if err != nil {
					return err
				}
			}
			if !allowed {
				return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "tool worktree is outside the captured project"}
			}
		}
		request := protocol.NewRequest(h.node.ID(), command)
		request.Plugin = artifactScope
		current := &workspaceToolCall{request: request, fileScope: scope, prepared: patchChanges, patchInput: extractPatchInput(op, args), patchRoot: root}
		if current.prepared == nil && fileTextMutation(command.Kind) {
			current.prepared, err = files.Prepare(ctx, root, command, core.RestrictedFiles)
			if err != nil {
				return err
			}
		}
		if files.SupportsMutation(command.Kind) {
			target := root
			if scope.worktree != "" {
				target = inv.Worktree.Path
			}
			if err = h.node.protectWorkspaceMutation(target, target, command, current.prepared, scope); err != nil {
				return err
			}
		}
		mu.Lock()
		calls[call.ID] = current
		preparedArgs[call.ID] = args
		mu.Unlock()
		return nil
	}
	tool.ConfigureApproval = func(ctx context.Context, db *sql.Conn, call canonical.ToolRequest, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
		mu.Lock()
		current := calls[call.ID]
		mu.Unlock()
		var changes *protocol.ChangePreview
		if current.prepared != nil {
			changes = &current.prepared.Preview
		}
		return store.ConfigureWorkspaceApproval(ctx, db, inv.Run.Turn, value, op, current.request.Command, changes)
	}
	tool.Approved = func(call canonical.ToolRequest, approval protocol.ApprovalID, request protocol.RequestID) {
		mu.Lock()
		defer mu.Unlock()
		current := calls[call.ID]
		current.approval = approval
		current.request.ID = request
	}
	tool.Execute = func(ctx context.Context, call canonical.ToolRequest) engine.ToolResult {
		mu.Lock()
		current := calls[call.ID]
		args := preparedArgs[call.ID]
		delete(calls, call.ID)
		delete(preparedArgs, call.ID)
		mu.Unlock()
		if current == nil {
			return workspaceToolFault(errors.New("native tool was not prepared"))
		}
		scope := current.fileScope
		if op == protocol.ToolOperationApplyChanges && inv.Turn.Config.Permission == protocol.PermissionFull {
			if err := h.node.refreshWorkspacePatch(ctx, current, inv.Worktree.Path); err != nil {
				return workspaceToolFault(err)
			}
		}
		request := current.request
		if scope.root != "" && scope.worktree == "" {
			output, err := h.node.externalFileIO(ctx, inv.Caller, request, current.prepared, scope.root)
			if err != nil {
				return workspaceToolFault(err)
			}
			value := h.node.workspaceToolValue(inv.Session, request, scope.result(output), false, inv.Turn.Config.Mode == protocol.WorkModePlan)
			result := engine.ToolResult{Value: value, ReturnedError: workspaceOutputFailed(output), ReturnedFailure: workspaceOutputFailure(output)}
			if cfg.FormatResult != nil && result.Failure == nil {
				result = cfg.FormatResult(ctx, args, result)
			}
			return result
		}
		if !readOnly {
			body, err := json.Marshal(request)
			if err != nil {
				return workspaceToolFault(err)
			}
			unlock := h.node.agent.LockPublication()
			err = h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
				if err := approvedRequest(ctx, db, inv.Run.Turn, current.approval, request); err != nil {
					return err
				}
				previous, err := admission.Admit(ctx, db, inv.Caller, request, body)
				if err != nil {
					return err
				}
				if previous != nil {
					return &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "tool effect was already admitted and will not replay"}
				}
				if current.prepared != nil && current.prepared.Rejected == nil {
					return store.CaptureFileCheckpointsRequest(ctx, db, inv.Run.Turn, current.approval, request, scope.checkpoints(current.prepared))
				}
				return nil
			})
			unlock()
			if err != nil {
				return workspaceToolFault(err)
			}
		}
		turn := inv.Run.Turn
		effect := &workspaceCompletion{commandControl: current.commandControl, fileScope: scope, turn: &turn}
		defer effect.close()
		output, effectErr := run(ctx, inv.Caller, request, current.prepared, effect)
		if !readOnly {
			output, effectErr = h.node.recordWorkspaceEffect(context.WithoutCancel(ctx), inv.Caller, request, output, effectErr, effect)
		}
		if effectErr != nil {
			return workspaceToolFault(effectErr)
		}
		value := h.node.workspaceToolValue(inv.Session, request, output, effect.timedOut, inv.Turn.Config.Mode == protocol.WorkModePlan)
		if written, ok := output.Data.(protocol.OutputArtifactWrittenPayload); ok && output.Kind == "artifact_written" {
			value = map[string]any{"kind": output.Kind, "data": output.Data, "sailry_content": protocol.ToolContent{Version: 1,
				Blocks: []protocol.ToolContentBlock{{Kind: "artifact", Data: protocol.ToolContentBlockArtifactPayload{Artifact: written.Artifact}}}}}
		}
		result := engine.ToolResult{Value: value, ReturnedError: workspaceOutputFailed(output), ReturnedFailure: workspaceOutputFailure(output)}
		if cfg.FormatResult != nil && result.Failure == nil {
			result = cfg.FormatResult(ctx, args, result)
		}
		return result
	}
	return tool, nil
}

func (h nodeModuleHost) ScopedTool(inv *store.AgentInvocation, cfg moduleapi.ScopedToolConfig) (engine.Tool, error) {
	return h.buildScopedTool(inv, protocol.PluginReference{}, cfg)
}

type scopedToolCall struct {
	request        protocol.Request
	approval       protocol.ApprovalID
	projectStart   *protocol.StartProjectTaskInput
	projectRead    *protocol.ReadProjectTaskInput
	projectReport  *protocol.ReportProjectTaskInput
	projectCreate  *protocol.CreateProjectTodoInput
	projectAssign  *protocol.AssignProjectTaskOwnerInput
	legacyTodo     bool
	projectPolicy  bool
	policyApproved bool
}

func (h nodeModuleHost) buildScopedTool(inv *store.AgentInvocation, owner protocol.PluginReference, cfg moduleapi.ScopedToolConfig) (engine.Tool, error) {
	spec := cfg.Spec
	op := spec.Operation
	if inv.Session.IsSailryBotDiscussion() && !inv.FullConversationTools && (!h.discussionProject || !store.GroupChatOperation(op)) {
		return engine.Tool{}, permissionDenied()
	}
	report := op == protocol.ToolOperationReportProjectTask
	create := op == protocol.ToolOperationCreateProjectTodo
	assign := op == protocol.ToolOperationAssignProjectTaskOwner
	// Preserve generic native modules' approved Node todos. Only the trusted
	// native Bot capture can opt into direct card mutations on its local board.
	var board moduleapi.ProjectTaskBoard
	if h.discussionProject && inv.Session.IsSailryBotDiscussion() {
		board = cfg.ProjectTaskBoard
	}
	boardMutation := board != nil && (create || assign)
	association := inv.Session.Association
	projectPolicy := cfg.ProjectTaskAutonomy != nil && board != nil && association != nil &&
		(association.IsDirectoryDiscussion() || association.Members == nil && association.ID == "sailry" &&
			(association.Kind == protocol.GroupChatAssociationKind || association.Kind == protocol.LegacyAssistantAssociationKind)) &&
		(boardMutation || op == protocol.ToolOperationStartProjectTask)
	projectTask := report || create || assign || op == protocol.ToolOperationStartProjectTask || op == protocol.ToolOperationReadProjectTask
	if projectTask {
		if owner != (protocol.PluginReference{}) || report && inv.ProjectTask == nil || assign && board == nil || create && h.discussionProject && board == nil {
			return engine.Tool{}, permissionDenied()
		}
		if len(spec.Parameters) == 0 {
			spec.Parameters = operations.Parameters(op)
		}
	}
	var schema map[string]any
	if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
		return engine.Tool{}, err
	}
	readOnly, concurrent := operations.Policy(op)
	source, parent := inv.Session.ID, inv.Run.Turn
	scope := protocol.PluginContext{Turn: &inv.Run.Turn, Package: owner, Worktree: &inv.Run.Worktree, Session: &inv.Session.ID, Surface: protocol.PluginDesktopSurface{Kind: "workspace"}}
	var mu sync.Mutex
	calls := map[string]*scopedToolCall{}
	tool := engine.Tool{
		Definition: fantasy.FunctionTool{Name: spec.Name, Description: spec.Description, InputSchema: schema},
		SchemaJSON: spec.Parameters,
		ReadOnly:   readOnly,
		Concurrent: concurrent,
		Deferred:   !spec.Initial,
		Approval:   !readOnly && !report && (!boardMutation || projectPolicy),
		Binding: &store.ApprovalBinding{
			Owner:                 owner,
			Module:                h.moduleID,
			Tool:                  spec.Name,
			Operation:             &op,
			DiscussionProject:     h.discussionProject,
			ProjectTaskPolicy:     projectPolicy,
			AllowStandingApproval: owner == (protocol.PluginReference{}) && cfg.AllowStandingApproval && !projectPolicy,
		},
		LegacyPackage:   spec.LegacyPackage,
		LegacyName:      spec.LegacyName,
		Instruction:     strings.TrimSpace(cfg.Instruction),
		TurnInstruction: cfg.TurnInstruction,
		SearchLabels:    spec.SearchLabels(),
	}
	tool.ReleasePrepared = releasePrepared(&mu, calls)
	tool.Prepare = func(ctx context.Context, call canonical.ToolRequest) error {
		args := call.Arguments
		if cfg.PrepareArgs != nil {
			var err error
			args, err = cfg.PrepareArgs(ctx, args)
			if err != nil {
				return err
			}
		}
		prepared := &scopedToolCall{projectPolicy: projectPolicy}
		if projectTask {
			if err := prepared.projectTask(op, args, board != nil); err != nil {
				return err
			}
			if association.IsDirectoryDiscussion() && (prepared.projectStart != nil || prepared.projectCreate != nil) {
				err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
					var requested protocol.ProjectTaskOwnerSelection
					if start := prepared.projectStart; start != nil {
						requested.Team, requested.Role = start.Team, start.Role
					} else {
						requested = prepared.projectCreate.OwnerSelection()
					}
					var speaker *protocol.RoleReference
					if inv.Turn.Roles.SelectedRole != (protocol.RoleID{}) {
						for i := range inv.Turn.Roles.Profiles {
							role := &inv.Turn.Roles.Profiles[i]
							if role.ID == inv.Turn.Roles.SelectedRole {
								speaker = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
								break
							}
						}
					}
					target, err := store.DiscussionTurnTaskOwner(ctx, db, association, speaker, requested)
					if err != nil {
						return err
					}
					if start := prepared.projectStart; start != nil {
						if target.Human {
							return permissionDenied()
						}
						start.Team, start.Role = target.Team, target.Role
					} else {
						prepared.projectCreate.Team, prepared.projectCreate.Role, prepared.projectCreate.Human = target.Team, target.Role, target.Human
					}
					return nil
				})
				if err != nil {
					return err
				}
			}
			if start := prepared.projectStart; start != nil {
				if err := store.ResolveMentionedTaskProject(start, inv.Message.References); err != nil {
					return err
				}
				if start.ExecutionNode != nil && (h.node.headless || prepared.legacyTodo) {
					return permissionDenied()
				}
			}
			if !prepared.matchesTaskBoardProject(inv.Session.Association, inv.Message.References) {
				return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "task project does not match the user's project references"}
			}
		} else {
			command, err := operations.ScopedCommand(op, args, source)
			if err != nil {
				return err
			}
			if save, saving := command.Data.(*protocol.CommandPutRolePayload); saving {
				if err := store.ValidateRole(save.Role); err != nil {
					return err
				}
			}
			prepared.request = protocol.NewRequest(h.node.ID(), command)
			prepared.request.Plugin = &scope
		}
		mu.Lock()
		calls[call.ID] = prepared
		mu.Unlock()
		return nil
	}
	tool.ConfigureApproval = func(ctx context.Context, db *sql.Conn, call canonical.ToolRequest, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
		mu.Lock()
		prepared := calls[call.ID]
		mu.Unlock()
		if prepared.projectStart != nil {
			if err := store.PrepareProjectTaskApproval(ctx, db, value, *prepared.projectStart); err != nil {
				return value, err
			}
			if _, err := h.checkProjectTaskBoardStart(ctx, db, source, parent, board, *prepared.projectStart); err != nil {
				return value, err
			}
			if !projectPolicy || prepared.projectStart.ExecutionNode != nil {
				return value, nil
			}
		}
		if projectPolicy {
			project, selection := prepared.projectPolicyTarget()
			if _, err := store.AuthorizeProjectTaskBoard(ctx, db, source, parent, project, &selection, assign); err != nil {
				return value, err
			}
			if !association.IsDirectoryDiscussion() && !slices.ContainsFunc(inv.Message.References, func(ref protocol.ConversationReference) bool {
				id, ok := dispatchPayload[protocol.ProjectID](ref.Target.Data)
				return ref.Target.Kind == "project_ref" && ok && id == project && (ref.Node == nil || *ref.Node == h.node.ID())
			}) {
				return value, nil
			}
			direct, err := cfg.ProjectTaskAutonomy(project)
			if err != nil || !direct {
				return value, err
			}
			prepared.policyApproved = true
			return store.ApproveProjectTaskPolicy(ctx, db, value)
		}
		return store.ConfigureWorkspaceApproval(ctx, db, parent, value, op, prepared.request.Command, nil)
	}
	tool.Approved = func(call canonical.ToolRequest, approval protocol.ApprovalID, request protocol.RequestID) {
		mu.Lock()
		defer mu.Unlock()
		calls[call.ID].approval, calls[call.ID].request.ID = approval, request
	}
	cancelledMsg, unavailableMsg := "tool was cancelled", "tool response is unavailable"
	if owner.Name != "" {
		cancelledMsg, unavailableMsg = "plugin tool was cancelled", "plugin tool response is unavailable"
	}
	tool.Execute = func(ctx context.Context, call canonical.ToolRequest) engine.ToolResult {
		mu.Lock()
		prepared := calls[call.ID]
		delete(calls, call.ID)
		mu.Unlock()
		if prepared == nil {
			return workspaceToolFault(errors.New("native tool was not prepared"))
		}
		if projectTask {
			if prepared.policyApproved {
				project, _ := prepared.projectPolicyTarget()
				if direct, err := cfg.ProjectTaskAutonomy(project); err != nil {
					return workspaceToolFault(err)
				} else if !direct {
					return workspaceToolFault(permissionDenied())
				}
			}
			if prepared.projectStart != nil && cfg.ExecutorModel != nil {
				ctx = store.WithProjectExecutorModel(ctx, cfg.ExecutorModel(prepared.projectStart.Project))
			}
			if prepared.projectStart != nil && cfg.ExecutorPermission != nil {
				ctx = store.WithProjectExecutorPermission(ctx, cfg.ExecutorPermission(prepared.projectStart.Project))
			}
			return h.executeProjectTask(ctx, inv, board, prepared)
		}
		output, err := h.node.connectionDispatch(ctx, prepared.request, connectionFault(protocol.ErrorCodeCancelled, cancelledMsg),
			connectionFault(protocol.ErrorCodeOutcomeUnknown, unavailableMsg))
		if err != nil {
			return workspaceToolFault(err)
		}
		value, err := operations.ScopedOutput(op, output)
		if err != nil {
			return workspaceToolFault(err)
		}
		return engine.ToolResult{Value: value}
	}
	return tool, nil
}

func (h nodeModuleHost) ConnectionTool(inv *store.AgentInvocation, cfg moduleapi.ConnectionToolConfig) (engine.Tool, error) {
	return h.buildConnectionTool(inv, protocol.PluginReference{}, cfg)
}

func (h nodeModuleHost) buildConnectionTool(inv *store.AgentInvocation, owner protocol.PluginReference, cfg moduleapi.ConnectionToolConfig) (engine.Tool, error) {
	spec := cfg.Spec
	var schema map[string]any
	if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
		return engine.Tool{}, err
	}
	op := spec.Operation
	readOnly, concurrent := operations.Policy(op)
	scope := protocol.PluginContext{Turn: &inv.Run.Turn, Package: owner, Worktree: &inv.Run.Worktree, Session: &inv.Session.ID, Surface: protocol.PluginDesktopSurface{Kind: "workspace"}}
	var mu sync.Mutex
	calls := map[string]*connectionToolCall{}
	preparedArgs := map[string]json.RawMessage{}
	tool := engine.Tool{
		Definition:      fantasy.FunctionTool{Name: spec.Name, Description: spec.Description, InputSchema: schema},
		SchemaJSON:      spec.Parameters,
		ReadOnly:        readOnly,
		Concurrent:      concurrent,
		Deferred:        !spec.Initial,
		Approval:        !readOnly,
		Binding:         &store.ApprovalBinding{Owner: owner, Module: h.moduleID, Tool: spec.Name, Operation: &op},
		LegacyPackage:   spec.LegacyPackage,
		LegacyName:      spec.LegacyName,
		Instruction:     strings.TrimSpace(cfg.Instruction),
		TurnInstruction: cfg.TurnInstruction,
		SearchLabels:    spec.SearchLabels(),
	}
	tool.ReleasePrepared = func(call canonical.ToolRequest) {
		mu.Lock()
		delete(calls, call.ID)
		delete(preparedArgs, call.ID)
		mu.Unlock()
	}
	decl := operations.Declaration{Spec: operations.Spec{Operation: op}, Owner: owner, Name: spec.Name}
	tool.Prepare = func(ctx context.Context, call canonical.ToolRequest) error {
		args := call.Arguments
		if cfg.PrepareArgs != nil {
			var err error
			args, err = cfg.PrepareArgs(ctx, args)
			if err != nil {
				return err
			}
		}
		command, err := h.node.connectionCommand(ctx, inv, decl, args, cfg.Captured)
		if err != nil {
			return err
		}
		current := &connectionToolCall{request: protocol.NewRequest(h.node.ID(), command)}
		current.request.Plugin = &scope
		if current.trust, err = h.node.connectionPreflight(ctx, inv, owner, scope, command, cfg.Captured); err != nil {
			return err
		}
		mu.Lock()
		calls[call.ID] = current
		preparedArgs[call.ID] = args
		mu.Unlock()
		return nil
	}
	tool.ConfigureApproval = func(ctx context.Context, db *sql.Conn, call canonical.ToolRequest, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
		mu.Lock()
		current := calls[call.ID]
		mu.Unlock()
		if current.trust != nil {
			if err := store.ValidateConnectionTrust(ctx, db, inv.Run.Turn, tool.Binding, *current.trust); err != nil {
				return value, err
			}
			value.Ssh = current.trust
			value.State, value.Source = protocol.ConversationApprovalStatePending, protocol.ConversationApprovalSourceUser
			value.Choice, value.Prefix, value.CanRemember = nil, nil, false
		}
		return store.ConfigureWorkspaceApproval(ctx, db, inv.Run.Turn, value, op, current.request.Command, nil)
	}
	tool.Approved = func(call canonical.ToolRequest, _ protocol.ApprovalID, request protocol.RequestID) {
		mu.Lock()
		defer mu.Unlock()
		calls[call.ID].request.ID = request
	}
	tool.Execute = func(ctx context.Context, call canonical.ToolRequest) engine.ToolResult {
		mu.Lock()
		current := calls[call.ID]
		args := preparedArgs[call.ID]
		delete(calls, call.ID)
		delete(preparedArgs, call.ID)
		mu.Unlock()
		if current == nil {
			return workspaceToolFault(errors.New("native tool was not prepared"))
		}
		if current.trust != nil {
			revision, err := h.node.connectionTrust(ctx, scope, *current.trust)
			if err != nil {
				return workspaceToolFault(err)
			}
			switch input := current.request.Command.Data.(type) {
			case *protocol.CommandRunSshPayload:
				input.ExpectedRevision = revision
			case *protocol.CommandTransferSshPayload:
				input.ExpectedRevision = revision
			}
		}
		stoppedMsg := "connection tool was cancelled"
		if owner.Name != "" {
			stoppedMsg = "plugin tool was cancelled"
		}
		stopped := connectionFault(protocol.ErrorCodeCancelled, stoppedMsg)
		if connectionCancel(current.request.Command.Kind) != "" {
			stopped = connectionFault(protocol.ErrorCodeOutcomeUnknown, "connection operation was cancelled; inspect its outcome before retrying")
		}
		output, err := h.node.connectionDispatch(ctx, current.request, stopped, connectionFault(protocol.ErrorCodeOutcomeUnknown, "connection operation outcome is unavailable"))
		if err != nil {
			return workspaceToolFault(err)
		}
		value, err := h.node.connectionResult(ctx, inv, owner, output, cfg.Captured)
		if err != nil {
			return workspaceToolFault(err)
		}
		result := engine.ToolResult{Value: value}
		if cfg.FormatResult != nil {
			result = cfg.FormatResult(ctx, args, result)
		}
		return result
	}
	return tool, nil
}

func (h nodeModuleHost) BrowserTool(inv *store.AgentInvocation, cfg moduleapi.BrowserToolConfig) (engine.Tool, error) {
	return h.buildBrowserTool(inv, protocol.PluginReference{}, cfg, func(ctx context.Context) error {
		return h.pluginGateEnabled(ctx, cfg.PluginGate)
	})
}

func (h nodeModuleHost) buildBrowserTool(inv *store.AgentInvocation, owner protocol.PluginReference, cfg moduleapi.BrowserToolConfig, check func(context.Context) error) (engine.Tool, error) {
	spec := cfg.Spec
	var schema map[string]any
	if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
		return engine.Tool{}, err
	}
	op := spec.Operation
	readOnly := op == browserReadOperation
	var mu sync.Mutex
	calls := map[string]*protocol.Request{}
	tool := engine.Tool{
		Definition:    fantasy.FunctionTool{Name: spec.Name, Description: spec.Description, InputSchema: schema},
		SchemaJSON:    spec.Parameters,
		ReadOnly:      readOnly,
		Deferred:      !spec.Initial,
		Approval:      !readOnly,
		Binding:       &store.ApprovalBinding{Owner: owner, Module: h.moduleID, Tool: spec.Name, Operation: &op},
		LegacyPackage: spec.LegacyPackage,
		LegacyName:    spec.LegacyName,
		Instruction:   strings.TrimSpace(cfg.Instruction),
		SearchLabels:  spec.SearchLabels(),
	}
	tool.Confirm = func(call canonical.ToolRequest) bool {
		mu.Lock()
		defer mu.Unlock()
		current := calls[call.ID]
		return current != nil && browserRequiresApproval(current.Command.Data.(*protocol.CommandUseBrowserPayload).Action)
	}
	tool.ReleasePrepared = releasePrepared(&mu, calls)
	tool.Prepare = func(ctx context.Context, call canonical.ToolRequest) error {
		args := call.Arguments
		if cfg.PrepareArgs != nil {
			var err error
			args, err = cfg.PrepareArgs(ctx, args)
			if err != nil {
				return err
			}
		}
		var input struct {
			Action    string                     `json:"action"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(args, &input) != nil || input.Arguments == nil {
			return browserFault(protocol.ErrorCodeInvalidRequest, "invalid browser tool arguments")
		}
		input.Arguments["action"], _ = json.Marshal(input.Action)
		encoded, err := json.Marshal(input.Arguments)
		if err != nil {
			return browserFault(protocol.ErrorCodeInvalidRequest, "invalid browser tool arguments")
		}
		var action protocol.BrowserAction
		if json.Unmarshal(encoded, &action) != nil {
			return browserFault(protocol.ErrorCodeInvalidRequest, "invalid browser tool arguments")
		}
		if action.Kind != "screenshot" && browserRequiresApproval(action) == readOnly {
			return browserFault(protocol.ErrorCodePermissionDenied, "browser action does not match the declared operation")
		}
		if err := validateBrowserAction(action); err != nil {
			return err
		}
		if readOnly && browserRequiresApproval(action) && inv.Turn.Config.Mode == protocol.WorkModePlan {
			return browserFault(protocol.ErrorCodePermissionDenied, "planning turns cannot save browser captures")
		}
		request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "use_browser", Data: &protocol.CommandUseBrowserPayload{Session: inv.Session.ID, Worktree: inv.Run.Worktree, Action: action}})
		mu.Lock()
		calls[call.ID] = &request
		mu.Unlock()
		return nil
	}
	tool.ConfigureApproval = func(ctx context.Context, db *sql.Conn, call canonical.ToolRequest, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
		mu.Lock()
		current := calls[call.ID]
		mu.Unlock()
		if current == nil {
			return value, errors.New("native tool was not prepared")
		}
		return store.ConfigureWorkspaceApproval(ctx, db, inv.Run.Turn, value, op, current.Command, nil)
	}
	tool.Approved = func(call canonical.ToolRequest, _ protocol.ApprovalID, request protocol.RequestID) {
		mu.Lock()
		defer mu.Unlock()
		if current := calls[call.ID]; current != nil {
			current.ID = request
		}
	}
	tool.Execute = func(ctx context.Context, call canonical.ToolRequest) engine.ToolResult {
		mu.Lock()
		current := calls[call.ID]
		delete(calls, call.ID)
		mu.Unlock()
		if current == nil {
			return workspaceToolFault(errors.New("native tool was not prepared"))
		}
		if check != nil {
			if err := check(ctx); err != nil {
				return workspaceToolFault(err)
			}
		}
		output, err := h.node.useBrowser(ctx, inv.Caller, current.ID, *current.Command.Data.(*protocol.CommandUseBrowserPayload))
		if err != nil {
			return workspaceToolFault(err)
		}
		if h.browserBg != nil {
			h.browserBg.record(current.Command.Data.(*protocol.CommandUseBrowserPayload).Action, output.Data)
		}
		res := engine.ToolResult{Value: map[string]any{"kind": output.Kind, "data": output.Data}}
		if cfg.FormatResult != nil {
			res = cfg.FormatResult(ctx, res)
		}
		return res
	}
	if h.browserBg != nil {
		tracker := h.browserBg
		tool.Close = func() error {
			tracker.cleanup(h.node.ctx, &h.node.browsers, inv.Caller, inv.Session.ID)
			return nil
		}
	}
	return tool, nil
}

func (h nodeModuleHost) ExternalBrowserTool(inv *store.AgentInvocation, cfg moduleapi.ExternalBrowserToolConfig) (engine.Tool, error) {
	return h.buildExternalBrowserTool(inv, protocol.PluginReference{}, cfg, h.checkExternalBrowserEnabled)
}

func (h nodeModuleHost) buildExternalBrowserTool(inv *store.AgentInvocation, owner protocol.PluginReference, cfg moduleapi.ExternalBrowserToolConfig, check func(context.Context) error) (engine.Tool, error) {
	spec := cfg.Spec
	var schema map[string]any
	if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
		return engine.Tool{}, err
	}
	op := spec.Operation
	readOnly := op == protocol.ToolOperationReadExternalBrowser
	var mu sync.Mutex
	calls := map[string]*protocol.Request{}
	tool := engine.Tool{
		Definition:    fantasy.FunctionTool{Name: spec.Name, Description: spec.Description, InputSchema: schema},
		SchemaJSON:    spec.Parameters,
		ReadOnly:      readOnly,
		Deferred:      !spec.Initial,
		Approval:      !readOnly,
		Binding:       &store.ApprovalBinding{Owner: owner, Module: h.moduleID, Tool: spec.Name, Operation: &op},
		LegacyPackage: spec.LegacyPackage,
		LegacyName:    spec.LegacyName,
		Instruction:   strings.TrimSpace(cfg.Instruction),
		SearchLabels:  spec.SearchLabels(),
		Close:         cfg.Close,
	}
	tool.ReleasePrepared = releasePrepared(&mu, calls)
	tool.Prepare = func(ctx context.Context, call canonical.ToolRequest) error {
		args := call.Arguments
		if cfg.PrepareArgs != nil {
			var err error
			args, err = cfg.PrepareArgs(ctx, args)
			if err != nil {
				return err
			}
		}
		var input struct {
			Action    protocol.ExternalBrowserAction `json:"action"`
			Arguments json.RawMessage                `json:"arguments"`
		}
		decoder := json.NewDecoder(bytes.NewReader(args))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || input.Arguments == nil {
			return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid browser tool arguments"}
		}
		if input.Action.ReadOnly() != readOnly {
			return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "browser action does not match the declared operation"}
		}
		if _, err := externalbrowser.Validate(input.Action, input.Arguments); err != nil {
			return err
		}
		request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "use_external_browser", Data: &protocol.CommandUseExternalBrowserPayload{
			Session: inv.Session.ID, Worktree: inv.Run.Worktree, Action: input.Action, Arguments: input.Arguments}})
		mu.Lock()
		calls[call.ID] = &request
		mu.Unlock()
		return nil
	}
	if !readOnly {
		tool.ConfigureApproval = func(ctx context.Context, db *sql.Conn, call canonical.ToolRequest, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
			mu.Lock()
			current := calls[call.ID]
			mu.Unlock()
			if current == nil {
				return value, errors.New("native tool was not prepared")
			}
			return store.ConfigureWorkspaceApproval(ctx, db, inv.Run.Turn, value, op, current.Command, nil)
		}
		tool.Approved = func(call canonical.ToolRequest, _ protocol.ApprovalID, request protocol.RequestID) {
			mu.Lock()
			defer mu.Unlock()
			if current := calls[call.ID]; current != nil {
				current.ID = request
			}
		}
	}
	tool.Execute = func(ctx context.Context, call canonical.ToolRequest) engine.ToolResult {
		mu.Lock()
		current := calls[call.ID]
		delete(calls, call.ID)
		mu.Unlock()
		if current == nil {
			return workspaceToolFault(errors.New("native tool was not prepared"))
		}
		input := current.Command.Data.(*protocol.CommandUseExternalBrowserPayload)
		output, err := h.node.externalBrowser.Execute(ctx, externalbrowser.Call{
			Request: current.ID, Session: input.Session, Root: inv.Worktree.Path, Action: input.Action, Arguments: input.Arguments,
			Check: check,
		})
		if err != nil {
			return workspaceToolFault(err)
		}
		res := engine.ToolResult{Value: map[string]any{"kind": output.Kind, "data": output.Data}}
		if cfg.FormatResult != nil {
			res = cfg.FormatResult(ctx, res)
		}
		return res
	}
	return tool, nil
}

func (h nodeModuleHost) storageScope(ctx context.Context, inv *store.AgentInvocation, namespace string) (context.Context, protocol.PluginContext, error) {
	ctx = store.WithCapturedUser(store.WithUser(ctx, inv.User), inv.StorageUser)
	ref, captured := h.PluginCaptured(inv, namespace)
	current, err := h.legacyStorageReference(ctx, namespace)
	if err != nil {
		return ctx, protocol.PluginContext{}, err
	}
	if !captured {
		ref = current
	}
	scope := protocol.PluginContext{
		Package:  ref,
		Worktree: &inv.Run.Worktree,
		Session:  &inv.Session.ID,
		Surface:  protocol.PluginDesktopSurface{Kind: "workspace"},
	}
	if captured {
		scope.Turn = &inv.Run.Turn
	}
	return ctx, scope, nil
}

func (h nodeModuleHost) controllerStorageScope(ctx context.Context, namespace string) (protocol.PluginContext, error) {
	ref, err := h.legacyStorageReference(ctx, namespace)
	if err != nil {
		return protocol.PluginContext{}, err
	}
	if ref.Name == "" {
		return protocol.PluginContext{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: namespace + " storage package is not installed"}
	}
	return protocol.PluginContext{
		Package: ref,
		Surface: protocol.PluginDesktopSurface{Kind: "workspace"},
	}, nil
}

func (h nodeModuleHost) legacyStorageReference(ctx context.Context, namespace string) (protocol.PluginReference, error) {
	var ref protocol.PluginReference
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		current, err := store.ReadPlugin(ctx, db, namespace)
		if err != nil {
			return err
		}
		if current != nil {
			if !legacyNativeToolPackage(namespace, current.Summary.Digest) {
				return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "native storage is unavailable: its namespace is occupied by another package"}
			}
			ref = plugins.PackageReference(*current)
		}
		return nil
	})
	if err != nil {
		return protocol.PluginReference{}, err
	}
	if ref.Name == "" {
		if nativeRef, ok := store.NativeStorageReference(namespace); ok {
			ref = nativeRef
		}
	}
	return ref, nil
}

func (h nodeModuleHost) LocalNodeID() protocol.NodeID { return h.node.ID() }

func (h nodeModuleHost) Now() time.Time {
	if h.node.dispatch != nil && h.node.dispatch.clock != nil {
		return h.node.dispatch.clock.Now()
	}
	return time.Now()
}

func (h nodeModuleHost) ReadProjectCatalog(ctx context.Context) (protocol.ProjectsCatalog, error) {
	catalog := protocol.DefaultProjectsCatalog()
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		projects, err := store.ReadProjects(ctx, db)
		if err != nil {
			return err
		}
		worktrees, err := store.ReadWorktrees(ctx, db)
		if err != nil {
			return err
		}
		catalog.Projects, catalog.Worktrees = projects, worktrees
		return nil
	})
	return catalog, err
}

func (h nodeModuleHost) CurrentUser(ctx context.Context) (protocol.User, error) {
	var user protocol.User
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		user, err = store.CurrentUser(ctx, db)
		return err
	})
	return user, err
}

func (h nodeModuleHost) CheckProjectAccess(ctx context.Context, project protocol.ProjectID, manage bool) error {
	return h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := store.CheckProjectAccess(ctx, db, project, manage); err != nil {
			return err
		}
		var active bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects p WHERE p.id=?1 AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id))`, project.String()).Scan(&active); err != nil {
			return err
		}
		if !active {
			return &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "project is unavailable"}
		}
		return nil
	})
}

func (h nodeModuleHost) MainWorktreeID(ctx context.Context, project protocol.ProjectID) (protocol.WorktreeID, error) {
	var id protocol.WorktreeID
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		id, err = store.ProjectMainWorktreeID(ctx, db, project)
		return err
	})
	return id, err
}

func (h nodeModuleHost) RunLocalWorkspaceCommand(ctx context.Context, command protocol.Command) (protocol.Output, error) {
	user, err := h.CurrentUser(ctx)
	if err != nil {
		return protocol.Output{}, err
	}
	if !user.Local {
		return protocol.Output{}, permissionDenied()
	}
	request := protocol.NewRequest(h.node.ID(), command)
	body, err := json.Marshal(request)
	if err != nil {
		return protocol.Output{}, err
	}
	admitted, err := h.node.dispatchWorkspace(ctx, h.node.ID(), request, body)
	if err != nil {
		return protocol.Output{}, err
	}
	select {
	case <-ctx.Done():
		return protocol.Output{}, nodeFault(ctx.Err())
	case resp := <-admitted.Completion:
		if resp.Fault != nil {
			return protocol.Output{}, resp.Fault
		}
		return resp.Output, nil
	}
}

func (h nodeModuleHost) CheckSessionAccess(ctx context.Context, session protocol.SessionID) error {
	return h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := store.CheckSessionAccess(ctx, db, session); err != nil {
			return err
		}
		var active bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE id=?1 AND state!='removed')`, session.String()).Scan(&active); err != nil {
			return err
		}
		if !active {
			return &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "session is unavailable"}
		}
		return nil
	})
}

func (h nodeModuleHost) StopSession(ctx context.Context, session protocol.SessionID) error {
	if err := h.CheckSessionAccess(ctx, session); err != nil {
		return err
	}
	var turns []protocol.TurnID
	if err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) (err error) {
		turns, err = store.RunningSessionTurns(ctx, db, session)
		if err != nil {
			return err
		}
		if h.moduleID != "" {
			queued, qErr := store.QueuedModuleTurns(ctx, db, session, h.moduleID)
			if qErr != nil {
				return qErr
			}
			turns = append(turns, queued...)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, turn := range turns {
		request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "stop_turn", Data: &protocol.CommandStopTurnPayload{Turn: turn}})
		if _, err := h.node.connectionDispatch(ctx, request, connectionFault(protocol.ErrorCodeCancelled, "session stop cancelled"), connectionFault(protocol.ErrorCodeOutcomeUnknown, "session stop outcome is unavailable")); err != nil {
			return err
		}
	}
	return nil
}

func (h nodeModuleHost) ReadSession(ctx context.Context, session protocol.SessionID) (protocol.Session, error) {
	if h.node == nil {
		return protocol.Session{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	var value protocol.Session
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := store.CheckSessionAccess(ctx, db, session); err != nil {
			return err
		}
		var active bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE id=?1 AND state!='removed')`, session.String()).Scan(&active); err != nil {
			return err
		}
		if !active {
			return &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "session is unavailable"}
		}
		var err error
		value, err = store.ReadSession(ctx, db, session)
		return err
	})
	if err != nil {
		return protocol.Session{}, err
	}
	return value, nil
}

func transcriptLimit(limit int) int {
	if limit <= 0 {
		return 8
	}
	return min(limit, 20)
}

func (h nodeModuleHost) ReadSessionTranscript(ctx context.Context, session protocol.SessionID, limit int) ([]moduleapi.SessionTranscriptEntry, error) {
	if h.node == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	limit = transcriptLimit(limit)
	var history protocol.ConversationHistory
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := store.CheckSessionAccess(ctx, db, session); err != nil {
			return err
		}
		var err error
		history, err = store.ReadConversation(ctx, db, session, nil, uint16(limit))
		return err
	})
	if err != nil {
		return nil, err
	}
	return sessionTranscriptEntries(history, limit), nil
}

func (h nodeModuleHost) ListSessionArtifacts(ctx context.Context, session protocol.SessionID) ([]protocol.ArtifactSummary, error) {
	if h.node == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	var page protocol.ArtifactPage
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := store.CheckSessionAccess(ctx, db, session); err != nil {
			return err
		}
		var err error
		page, err = store.ListArtifacts(ctx, db, session, nil, 64)
		return err
	})
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

func (h nodeModuleHost) ReadProjectTaskTranscript(ctx context.Context, task protocol.RequestID, session protocol.SessionID, limit int) ([]moduleapi.SessionTranscriptEntry, error) {
	if h.node == nil || h.moduleID == "" {
		return nil, permissionDenied()
	}
	if err := requireLocalModuleController(ctx); err != nil {
		return nil, err
	}
	var executor protocol.NodeID
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		executor, err = store.RoutedTaskSession(ctx, db, h.node.ID(), task, session)
		return err
	})
	if err != nil {
		return nil, err
	}
	limit = transcriptLimit(limit)
	out, err := h.ForwardModuleCommand(ctx, executor, protocol.Command{Kind: "read_conversation",
		Data: &protocol.CommandReadConversationPayload{Session: session, Limit: uint16(limit)},
	})
	if err != nil {
		return nil, err
	}
	history, ok := dispatchPayload[protocol.ConversationHistory](out.Data)
	if !ok || out.Kind != "conversation" || history.Page.Session != session {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "executor returned an invalid conversation"}
	}
	return sessionTranscriptEntries(history, limit), nil
}

func sessionTranscriptEntries(history protocol.ConversationHistory, limit int) []moduleapi.SessionTranscriptEntry {
	out := make([]moduleapi.SessionTranscriptEntry, 0, len(history.Page.Entries))
	for _, entry := range history.Page.Entries {
		var textParts []string
		var tools []string
		for _, part := range entry.Parts {
			switch part.Kind {
			case "text":
				if s, ok := dispatchPayload[string](part.Data); ok {
					if trimmed := strings.TrimSpace(s); trimmed != "" {
						textParts = append(textParts, trimmed)
					}
				}
			case "tool_call":
				if p, ok := dispatchPayload[protocol.ConversationPartToolCallPayload](part.Data); ok && p.Name != "" {
					label := p.Name
					if p.Summary != nil {
						if p.Summary.Title != nil && strings.TrimSpace(*p.Summary.Title) != "" {
							label += ": " + strings.TrimSpace(*p.Summary.Title)
						} else if p.Summary.Path != nil && strings.TrimSpace(*p.Summary.Path) != "" {
							label += ": " + strings.TrimSpace(*p.Summary.Path)
						}
					}
					tools = append(tools, label)
				}
			case "tool_result":
				if p, ok := dispatchPayload[protocol.ConversationPartToolResultPayload](part.Data); ok && p.Summary != nil && p.Summary.Error != nil && strings.TrimSpace(*p.Summary.Error) != "" {
					name := p.Name
					if name == "" {
						name = "tool"
					}
					tools = append(tools, name+" error: "+strings.TrimSpace(*p.Summary.Error))
				}
			}
		}
		text := strings.Join(textParts, "\n")
		if len(text) > 2000 {
			cut := 2000
			for cut > 0 && !utf8.RuneStart(text[cut]) {
				cut--
			}
			text = text[:cut]
		}
		if text == "" && len(tools) == 0 {
			continue
		}
		out = append(out, moduleapi.SessionTranscriptEntry{
			Sequence: entry.Sequence,
			Author:   string(entry.Author),
			Text:     text,
			Tools:    tools,
		})
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (h nodeModuleHost) SessionCreationWatermark(ctx context.Context) (uint64, error) {
	if h.node == nil {
		return 0, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	var watermark uint64
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		return db.QueryRowContext(ctx, `SELECT COALESCE(MAX(rowid), 0) FROM sessions`).Scan(&watermark)
	})
	if err != nil {
		return 0, err
	}
	return watermark, nil
}

func (h nodeModuleHost) ListTeams(ctx context.Context) ([]protocol.TeamProfile, error) {
	var teams []protocol.TeamProfile
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		teams, err = store.ReadTeams(ctx, db)
		return err
	})
	return teams, err
}

func (h nodeModuleHost) ListRoles(ctx context.Context) ([]protocol.RoleProfile, error) {
	var roles []protocol.RoleProfile
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		roles, err = store.ReadRoles(ctx, db)
		return err
	})
	return roles, err
}

func (h nodeModuleHost) PutRole(ctx context.Context, role protocol.RoleProfile, expectedRevision uint64) (protocol.RoleProfile, error) {
	var saved protocol.RoleProfile
	err := h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		out, events, err := store.ExecuteTeamCommand(ctx, db, protocol.Command{
			Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role, ExpectedRevision: expectedRevision},
		})
		if err == nil {
			saved = out.Data.(protocol.RoleProfile)
		}
		return events, err
	})
	if err != nil {
		return protocol.RoleProfile{}, err
	}
	return saved, nil
}

func (h nodeModuleHost) PutTeam(ctx context.Context, team protocol.TeamProfile, expectedRevision uint64) (protocol.TeamProfile, error) {
	var saved protocol.TeamProfile
	err := h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		out, events, err := store.ExecuteTeamCommand(ctx, db, protocol.Command{
			Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team, ExpectedRevision: expectedRevision},
		})
		if err == nil {
			saved = out.Data.(protocol.TeamProfile)
		}
		return events, err
	})
	if err != nil {
		return protocol.TeamProfile{}, err
	}
	return saved, nil
}

func (h nodeModuleHost) LatestDirectorySession(ctx context.Context, namespace, kind, identity string) (protocol.SessionID, error) {
	return h.directorySession(ctx, namespace, kind, identity, store.LatestDirectorySession)
}
func (h nodeModuleHost) DefaultDirectorySession(ctx context.Context, namespace, kind, identity string) (protocol.SessionID, error) {
	return h.directorySession(ctx, namespace, kind, identity, store.DefaultDirectorySession)
}
func (h nodeModuleHost) directorySession(ctx context.Context, namespace, kind, identity string, lookup func(context.Context, *sql.Conn, string, string, string) (protocol.SessionID, error)) (protocol.SessionID, error) {
	if h.node == nil || h.moduleID == "" {
		return protocol.SessionID{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return protocol.SessionID{}, err
	}
	var id protocol.SessionID
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		id, err = lookup(ctx, db, namespace, kind, identity)
		return err
	})
	return id, err
}

func (h nodeModuleHost) PostTaskDelivery(ctx context.Context, post moduleapi.TaskDeliveryPost) (bool, error) {
	if h.node == nil || h.moduleID == "" {
		return false, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return false, err
	}
	ctx = h.node.pluginContext(ctx)
	publication := h.node.agent.LockPublication()
	var inserted bool
	var run protocol.ConversationRun
	var entry protocol.ConversationEntry
	var changes []protocol.Event
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		if post.ExternalSender != nil {
			session, err := store.ReadSession(localCtx, db, post.Session)
			if err != nil {
				return err
			}
			rule, ok := h.node.directoryDiscussions.Lookup(session.Association)
			if !ok || rule.Module != h.moduleID || session.Archived {
				return permissionDenied()
			}
			if err := store.CheckSessionAccess(localCtx, db, post.Session); err != nil {
				return err
			}
		}
		inserted, run, entry, changes, err = store.PostTaskDelivery(localCtx, db, h.node.ID(), post, h.Now())
		if err != nil || len(changes) == 0 {
			return err
		}
		_, err = store.RecordEvents(localCtx, db, h.node.ID(), changes)
		return err
	})
	if err == nil && inserted {
		h.node.feed.Publish(post.Session, protocol.ConversationChange{Kind: "run", Data: run})
		h.node.feed.Publish(post.Session, protocol.ConversationChange{Kind: "entry", Data: entry})
		if len(changes) != 0 {
			h.node.conversationEvents(changes)
		}
	}
	publication()
	if err != nil {
		return false, err
	}
	if inserted && len(changes) != 0 {
		h.node.publish()
	}
	return inserted, nil
}

func (h nodeModuleHost) PublishNotification(ctx context.Context, draft protocol.NotificationDraft) (protocol.NotificationNotice, error) {
	var notice protocol.NotificationNotice
	err := h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		var event protocol.Event
		var err error
		notice, event, err = store.PublishModuleNotification(ctx, db, h.moduleID, draft, h.Now())
		if err != nil {
			return nil, err
		}
		return []protocol.Event{event}, nil
	})
	return notice, err
}

func requireLocalOrInternalCaller(ctx context.Context) error {
	if caller, ok := store.UserFromContext(ctx); ok && !caller.Local {
		return permissionDenied()
	}
	return nil
}

func (h nodeModuleHost) ResolveNotification(ctx context.Context, key string) error {
	if h.node == nil || h.moduleID == "" {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return err
	}
	return h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return nil, err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		return store.ResolveModuleNotification(localCtx, db, h.moduleID, key)
	})
}

func (h nodeModuleHost) ResolveModel(ctx context.Context, model string, effort *protocol.Effort, config *protocol.SessionConfig) (protocol.SessionConfig, error) {
	var resolved protocol.SessionConfig
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		_, resolved, err = store.ResolvePluginModel(ctx, db, model, effort, config)
		return err
	})
	return resolved, err
}

func (h nodeModuleHost) ReadProviderAccountHTTP(ctx context.Context, provider protocol.ProviderID, expectedRevision uint64, namespace string, resolve func(protocol.Authentication) (protocol.PluginModelAuthEndpoint, bool)) (protocol.Authentication, protocol.PluginHttpResponse, error) {
	return h.node.nativeProviderHTTP(ctx, provider, expectedRevision, namespace, resolve)
}

func (h nodeModuleHost) ForwardModuleCommand(ctx context.Context, target protocol.NodeID, command protocol.Command) (protocol.Output, error) {
	// Standing approvals are strictly local UI-only user grants and can never
	// be listed, created, or revoked via module command forwarding. Modules use
	// read-only, module-scoped Host.ListStandingApprovals instead.
	if command.Kind == "list_standing_approvals" || command.Kind == "create_standing_approval" || command.Kind == "revoke_standing_approval" {
		return protocol.Output{}, permissionDenied()
	}
	return h.runModuleRequest(ctx, protocol.NewRequest(target, command), true)
}

func (h nodeModuleHost) validateWorkspaceRequest(request protocol.Request) error {
	if request.Plugin != nil || request.Version != protocol.VERSION || request.ID == (protocol.RequestID{}) ||
		request.Target == (protocol.NodeID{}) || !request.Command.Durable() {
		return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "a captured durable workspace request is required"}
	}
	if !h.node.handlesWorkspaceCommand(request.Command.Kind) {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "workspace command is unavailable"}
	}
	return nil
}

func (h nodeModuleHost) RunWorkspaceRequest(ctx context.Context, request protocol.Request) (protocol.Output, error) {
	if err := h.validateWorkspaceRequest(request); err != nil {
		return protocol.Output{}, err
	}
	return h.runModuleRequest(ctx, request, false)
}

func (h nodeModuleHost) InspectWorkspaceRequest(ctx context.Context, request protocol.Request) (protocol.RequestOutcome, error) {
	if err := h.validateWorkspaceRequest(request); err != nil {
		return protocol.RequestOutcome{}, err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return protocol.RequestOutcome{}, err
	}
	query := protocol.NewRequest(request.Target, protocol.Command{Kind: "inspect_request", Data: &protocol.CommandInspectRequestPayload{
		ID: request.ID, Digest: admission.Digest(body),
	}})
	output, err := h.runModuleRequest(ctx, query, false)
	if err != nil {
		return protocol.RequestOutcome{}, err
	}
	value, ok := dispatchPayload[protocol.OutputRequestOutcomePayload](output.Data)
	if !ok || output.Kind != "request_outcome" || value.ID != request.ID {
		return protocol.RequestOutcome{}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "workspace request outcome could not be verified"}
	}
	return value.Outcome, nil
}

func requireLocalModuleController(ctx context.Context) error {
	user, verified := store.UserFromContext(ctx)
	storage, captured := store.CapturedUserFromContext(ctx)
	if !verified || !user.Local || captured && storage != user.ID {
		return permissionDenied()
	}
	return nil
}

func (h nodeModuleHost) runModuleRequest(ctx context.Context, request protocol.Request, remoteOnly bool) (protocol.Output, error) {
	// Peers authenticate the outbound connection as this Node's controller.
	if input, ok := dispatchPayload[protocol.StartProjectTaskInput](request.Command.Data); ok && input.HasSourceSettings() {
		return protocol.Output{}, permissionDenied()
	}
	if err := requireLocalModuleController(ctx); err != nil {
		return protocol.Output{}, err
	}
	target := request.Target
	var accepted link.Admission
	var err error
	if target == h.node.ID() {
		if remoteOnly {
			return protocol.Output{}, permissionDenied()
		}
		accepted, err = h.node.Dispatch(ctx, h.node.ID(), request)
	} else if remote := h.node.controllerClients()[target]; remote != nil {
		if !remote.Connected() {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "target Node is unavailable"}
		}
		accepted, err = remote.Dispatch(ctx, request)
	} else if h.node.network != nil {
		relations, relErr := h.node.network.Relationships(ctx)
		if relErr != nil {
			return protocol.Output{}, nodeFault(relErr)
		}
		if !slices.ContainsFunc(relations, func(peer link.PeerRelationship) bool {
			return peer.ID == target && peer.Direct && !peer.Removed && peer.DirectDirection.AllowsOutbound()
		}) {
			return protocol.Output{}, permissionDenied()
		}
		peers, peerErr := h.node.network.Peers(ctx)
		if peerErr != nil {
			return protocol.Output{}, nodeFault(peerErr)
		}
		found := false
		for _, address := range peers {
			if address.ID == target {
				found = true
				accepted, err = h.node.network.Remote(address).Dispatch(ctx, request)
				break
			}
		}
		if !found {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "target Node is unavailable"}
		}
	} else {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "target Node is unavailable"}
	}
	if err != nil {
		return protocol.Output{}, nodeFault(err)
	}
	select {
	case res, ok := <-accepted.Completion:
		if !ok {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "remote command outcome is unavailable"}
		}
		if res.Fault != nil {
			return protocol.Output{}, res.Fault
		}
		return res.Output, nil
	case <-ctx.Done():
		if request.Command.Durable() {
			return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "remote command outcome is unavailable"}
		}
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "remote command cancelled"}
	}
}

func (h nodeModuleHost) ProjectExists(ctx context.Context, id string) (bool, error) {
	exists := false
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		projects, err := store.ReadProjects(ctx, db)
		if err != nil {
			return err
		}
		for _, p := range projects {
			if strings.EqualFold(p.ID.String(), id) {
				exists = true
				break
			}
		}
		return nil
	})
	return exists, err
}

func (h nodeModuleHost) storageGet(ctx context.Context, scope protocol.PluginContext, key string) (protocol.PluginStorageEntry, error) {
	request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "read_plugin_value", Data: &protocol.CommandReadPluginValuePayload{Key: key, Scope: protocol.PluginStorageScopeNode}})
	request.Plugin = &scope
	output, err := h.node.connectionDispatch(ctx, request, connectionFault(protocol.ErrorCodeCancelled, "storage read cancelled"), connectionFault(protocol.ErrorCodeOutcomeUnknown, "storage read unavailable"))
	if err != nil {
		return protocol.PluginStorageEntry{}, err
	}
	entry, ok := dispatchPayload[protocol.PluginStorageEntry](output.Data)
	if !ok {
		return protocol.PluginStorageEntry{}, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "unexpected storage read result"}
	}
	return entry, nil
}

func (h nodeModuleHost) storageSearch(ctx context.Context, scope protocol.PluginContext, query protocol.PluginStorageSearch) (protocol.PluginStorageSearchPage, error) {
	if query.Scope == "" {
		query.Scope = protocol.PluginStorageScopeNode
	}
	request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "search_plugin_values", Data: &query})
	request.Plugin = &scope
	output, err := h.node.connectionDispatch(ctx, request, connectionFault(protocol.ErrorCodeCancelled, "storage search cancelled"), connectionFault(protocol.ErrorCodeOutcomeUnknown, "storage search unavailable"))
	if err != nil {
		return protocol.PluginStorageSearchPage{}, err
	}
	page, ok := dispatchPayload[protocol.PluginStorageSearchPage](output.Data)
	if !ok {
		return protocol.PluginStorageSearchPage{}, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "unexpected storage search result"}
	}
	return page, nil
}

func (h nodeModuleHost) storageTransaction(ctx context.Context, scope protocol.PluginContext, ops []protocol.PluginTransactionOperation) ([]protocol.Output, error) {
	request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "plugin_transaction", Data: &protocol.CommandPluginTransactionPayload{Operations: ops}})
	request.Plugin = &scope
	output, err := h.node.connectionDispatch(ctx, request, connectionFault(protocol.ErrorCodeCancelled, "storage transaction cancelled"), connectionFault(protocol.ErrorCodeOutcomeUnknown, "storage transaction outcome is unavailable"))
	if err != nil {
		return nil, err
	}
	results, ok := dispatchPayload[[]protocol.Output](output.Data)
	if !ok {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "unexpected storage transaction result"}
	}
	return results, nil
}

func (h nodeModuleHost) storageListKeys(ctx context.Context, scope protocol.PluginContext, prefix string, after *string, limit uint16) (protocol.PluginStoragePage, error) {
	request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "list_plugin_keys", Data: &protocol.CommandListPluginKeysPayload{
		Prefix: prefix, After: after, Limit: limit, Scope: protocol.PluginStorageScopeNode,
	}})
	request.Plugin = &scope
	output, err := h.node.connectionDispatch(ctx, request, connectionFault(protocol.ErrorCodeCancelled, "storage list cancelled"), connectionFault(protocol.ErrorCodeOutcomeUnknown, "storage list unavailable"))
	if err != nil {
		return protocol.PluginStoragePage{}, err
	}
	page, ok := dispatchPayload[protocol.PluginStoragePage](output.Data)
	if !ok {
		return protocol.PluginStoragePage{}, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "unexpected storage key page result"}
	}
	return page, nil
}

func (h nodeModuleHost) storageDispatch(ctx context.Context, scope protocol.PluginContext, action protocol.DispatchCommand) (protocol.DispatchOutput, error) {
	request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "dispatch", Data: &protocol.CommandDispatchPayload{
		Package: scope.Package, Action: action,
	}})
	request.Plugin = &scope
	output, err := h.node.connectionDispatch(ctx, request, connectionFault(protocol.ErrorCodeCancelled, "dispatch command cancelled"), connectionFault(protocol.ErrorCodeOutcomeUnknown, "dispatch command outcome is unavailable"))
	if err != nil {
		return protocol.DispatchOutput{}, err
	}
	result, ok := dispatchPayload[protocol.DispatchOutput](output.Data)
	if !ok {
		return protocol.DispatchOutput{}, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "unexpected dispatch command result"}
	}
	return result, nil
}

func (h nodeModuleHost) StorageGet(ctx context.Context, namespace, key string) (protocol.PluginStorageEntry, error) {
	scope, err := h.controllerStorageScope(ctx, namespace)
	if err != nil {
		return protocol.PluginStorageEntry{}, err
	}
	return h.storageGet(ctx, scope, key)
}

func (h nodeModuleHost) StorageListKeys(ctx context.Context, namespace, prefix string, after *string, limit uint16) (protocol.PluginStoragePage, error) {
	scope, err := h.controllerStorageScope(ctx, namespace)
	if err != nil {
		return protocol.PluginStoragePage{}, err
	}
	return h.storageListKeys(ctx, scope, prefix, after, limit)
}

func (h nodeModuleHost) StorageSearch(ctx context.Context, namespace string, query protocol.PluginStorageSearch) (protocol.PluginStorageSearchPage, error) {
	scope, err := h.controllerStorageScope(ctx, namespace)
	if err != nil {
		return protocol.PluginStorageSearchPage{}, err
	}
	return h.storageSearch(ctx, scope, query)
}

func (h nodeModuleHost) StorageTransaction(ctx context.Context, namespace string, ops []protocol.PluginTransactionOperation) ([]protocol.Output, error) {
	scope, err := h.controllerStorageScope(ctx, namespace)
	if err != nil {
		return nil, err
	}
	return h.storageTransaction(ctx, scope, ops)
}

func (h nodeModuleHost) StorageDispatch(ctx context.Context, namespace string, action protocol.DispatchCommand) (protocol.DispatchOutput, error) {
	scope, err := h.controllerStorageScope(ctx, namespace)
	if err != nil {
		return protocol.DispatchOutput{}, err
	}
	return h.storageDispatch(ctx, scope, action)
}

func (h nodeModuleHost) StopDispatchTurn(ctx context.Context, namespace string, job protocol.JobID) error {
	scope, err := h.controllerStorageScope(ctx, namespace)
	if err != nil {
		return err
	}
	request := protocol.NewRequest(h.node.ID(), protocol.Command{Kind: "stop_dispatch_turn", Data: &protocol.CommandStopDispatchTurnPayload{
		Package: scope.Package, Job: job,
	}})
	request.Plugin = &scope
	_, err = h.node.connectionDispatch(ctx, request, connectionFault(protocol.ErrorCodeCancelled, "dispatch stop cancelled"), connectionFault(protocol.ErrorCodeOutcomeUnknown, "dispatch stop outcome is unavailable"))
	return err
}

func (h nodeModuleHost) requireWakeNamespace() (string, error) {
	if h.node == nil || h.wakeNamespace == "" {
		return "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module does not declare a wake namespace"}
	}
	return h.wakeNamespace, nil
}

func (h nodeModuleHost) SetWakeSchedule(ctx context.Context, s moduleapi.WakeSchedule) (moduleapi.WakeSchedule, error) {
	namespace, err := h.requireWakeNamespace()
	if err != nil {
		return moduleapi.WakeSchedule{}, err
	}
	ctx = h.node.pluginContext(ctx)
	var saved moduleapi.WakeSchedule
	err = h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		var events []protocol.Event
		var err error
		saved, events, err = store.SetNativeWakeSchedule(ctx, db, namespace, s, h.Now().UnixMilli())
		return events, err
	})
	if err == nil {
		h.node.wakeDispatch()
	}
	return saved, err
}

func (h nodeModuleHost) RemoveWakeSchedule(ctx context.Context, key string, expectedRevision uint64) error {
	namespace, err := h.requireWakeNamespace()
	if err != nil {
		return err
	}
	ctx = h.node.pluginContext(ctx)
	err = h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		return store.RemoveNativeWakeSchedule(ctx, db, namespace, key, expectedRevision)
	})
	if err == nil {
		h.node.wakeDispatch()
	}
	return err
}

func (h nodeModuleHost) ListWakeSchedules(ctx context.Context, prefix string) ([]moduleapi.WakeSchedule, error) {
	namespace, err := h.requireWakeNamespace()
	if err != nil {
		return nil, err
	}
	ctx = h.node.pluginContext(ctx)
	var schedules []moduleapi.WakeSchedule
	err = h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		schedules, err = store.ListNativeWakeSchedules(ctx, db, namespace, prefix)
		return err
	})
	return schedules, err
}

func (h nodeModuleHost) PublishWake(ctx context.Context, topic string, payload json.RawMessage, dedupeKey string) (protocol.EventID, error) {
	namespace, err := h.requireWakeNamespace()
	if err != nil {
		return protocol.EventID{}, err
	}
	ctx = h.node.pluginContext(ctx)
	var id protocol.EventID
	var wake bool
	err = h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		var events []protocol.Event
		var err error
		id, events, err = store.PublishNativeWake(ctx, db, namespace, topic, payload, dedupeKey, h.Now().UnixMilli())
		wake = err == nil && len(events) > 0
		return events, err
	})
	if wake {
		h.node.wakeDispatch()
	}
	return id, err
}

func (h nodeModuleHost) StartModuleSession(ctx context.Context, req moduleapi.ModuleSessionStart) (protocol.SessionID, error) {
	if h.node == nil || h.moduleID == "" {
		return protocol.SessionID{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return protocol.SessionID{}, err
	}
	ctx = h.node.pluginContext(ctx)
	publication := h.node.agent.LockPublication()
	var sessionID protocol.SessionID
	var changes []protocol.Event
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		if len(req.ReuseActiveAssociations) > 0 {
			sessionID, err = store.ActiveModuleDiscussion(localCtx, db, req.Start, req.ReuseActiveAssociations)
			if err != nil || sessionID != (protocol.SessionID{}) {
				return err
			}
		}
		if h.projectWorkPolicy {
			localCtx = store.WithProjectWorkModule(localCtx, h.moduleID)
		}
		sessionID, changes, err = store.StartModuleSession(localCtx, db, h.node.ID(), h.node.profile.Ownership.Path, h.moduleID, req.Start, req.IdempotencyKey, h.Now())
		if err != nil || len(changes) == 0 {
			return err
		}
		_, err = store.RecordEvents(localCtx, db, h.node.ID(), changes)
		return err
	})
	if err == nil && len(changes) != 0 {
		h.node.conversationEvents(changes)
	}
	publication()
	if err != nil {
		return protocol.SessionID{}, err
	}
	if len(changes) != 0 {
		h.node.publish()
		h.node.agent.Committed()
	}
	return sessionID, nil
}

func (h nodeModuleHost) QueueModuleTurn(ctx context.Context, req moduleapi.ModuleTurn) (protocol.TurnID, error) {
	return h.queueModuleTurn(ctx, req, nil)
}

func (h nodeModuleHost) queueModuleTurn(ctx context.Context, req moduleapi.ModuleTurn, taskPermission *protocol.Permission) (protocol.TurnID, error) {
	if h.node == nil || h.moduleID == "" {
		return protocol.TurnID{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return protocol.TurnID{}, err
	}
	if h.turnSession != (protocol.SessionID{}) && h.turnSession == req.Session {
		return protocol.TurnID{}, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "re-entrant QueueModuleTurn is not allowed from inside the same session's active turn"}
	}
	if active, ok := engine.ActiveTurnSession(ctx); ok && active == req.Session {
		return protocol.TurnID{}, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "re-entrant QueueModuleTurn is not allowed from inside the same session's active turn"}
	}
	// Always derive caller module identity from h.moduleID; callers cannot spoof.
	origin := req.Origin
	origin.Module = h.moduleID
	ctx = h.node.pluginContext(ctx)
	publication := h.node.agent.LockPublication()
	var turnID protocol.TurnID
	var changes []protocol.Event
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		if h.projectWorkPolicy {
			localCtx = store.WithProjectWorkModule(localCtx, h.moduleID)
		}
		if taskPermission != nil {
			turnID, changes, err = store.QueueTaskModuleTurn(localCtx, db, h.node.ID(), h.moduleID, req.Session, req.Message, origin, req.IdempotencyKey, req.AutoStart, *taskPermission, h.Now())
		} else {
			turnID, changes, err = store.QueueModuleTurnWithPermission(localCtx, db, h.node.ID(), h.moduleID, req.Session, req.Message, origin, req.IdempotencyKey, req.AutoStart, req.Permission, h.Now())
		}
		if err != nil || len(changes) == 0 {
			return err
		}
		_, err = store.RecordEvents(localCtx, db, h.node.ID(), changes)
		return err
	})
	if err == nil && len(changes) != 0 {
		h.node.conversationEvents(changes)
	}
	publication()
	if err != nil {
		return protocol.TurnID{}, err
	}
	if len(changes) != 0 {
		h.node.publish()
		h.node.agent.Committed()
	}
	return turnID, nil
}

func (h nodeModuleHost) ConnectorHTTP(ctx context.Context, account protocol.ConnectorAccountID, req moduleapi.HTTPRequest) (moduleapi.HTTPResponse, error) {
	if h.node == nil {
		return moduleapi.HTTPResponse{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	return h.node.connectorHTTP(ctx, account, req)
}

func (h nodeModuleHost) ListConnectorAccounts(ctx context.Context) ([]moduleapi.ConnectorAccountSummary, error) {
	if h.node == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	return h.node.listConnectorAccounts(ctx)
}

func (h nodeModuleHost) ListProjectSessions(ctx context.Context, project protocol.ProjectID, limit int) ([]moduleapi.ProjectSession, error) {
	if h.node == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	if limit < 1 || limit > moduleapi.MaxProjectSessions {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "project session limit is out of range"}
	}
	var out []moduleapi.ProjectSession
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		summaries, err := store.ListProjectSessions(ctx, db, project, limit)
		if err != nil {
			return err
		}
		out = make([]moduleapi.ProjectSession, 0, len(summaries))
		for _, summary := range summaries {
			out = append(out, moduleapi.ProjectSession{Session: summary.Session, Reply: summary.Reply})
		}
		return nil
	})
	return out, err
}

func (h nodeModuleHost) AllowStandingApproval(tool engine.Tool, operation protocol.ToolOperation, project protocol.ProjectID) (engine.Tool, error) {
	if h.moduleID == "" || operation == "" || project == (protocol.ProjectID{}) {
		return engine.Tool{}, permissionDenied()
	}
	binding := tool.Binding
	if !tool.Approval || tool.ReadOnly || binding == nil || !binding.DiscussionAllowed ||
		binding.Owner != (protocol.PluginReference{}) || binding.Operation != nil || binding.Module != "" {
		return engine.Tool{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "standing approval requires a custom write tool with one-time approval"}
	}
	copied := *binding
	copied.Module = h.moduleID
	copied.AllowStandingApproval = true
	copied.StandingOperation = &operation
	copied.StandingProject = &project
	tool.Binding = &copied
	return tool, nil
}

func (h nodeModuleHost) ListStandingApprovals(ctx context.Context, project *protocol.ProjectID) ([]protocol.StandingApproval, error) {
	if h.node == nil || h.moduleID == "" {
		return nil, permissionDenied()
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return nil, err
	}
	var grants []protocol.StandingApproval
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithUser(ctx, local)
		grants, err = store.ListStandingApprovals(localCtx, db, protocol.CommandListStandingApprovalsPayload{
			Module:         h.moduleID,
			Project:        project,
			IncludeHistory: false,
		}, h.Now())
		return err
	})
	return grants, err
}

func (node *Node) readNativeSkillDocument(source protocol.PluginSkillsDocumentSource) (protocol.PluginSkillsDocument, bool, error) {
	if source.Kind != "bundled" {
		return protocol.PluginSkillsDocument{}, false, nil
	}
	var input protocol.PluginSkillsDocumentSourceBundledPayload
	raw, err := json.Marshal(source.Data)
	if err != nil || json.Unmarshal(raw, &input) != nil {
		return protocol.PluginSkillsDocument{}, false, nil
	}
	for _, pkg := range node.modules.NativeSkillPackages() {
		if pkg.Package != input.Package || pkg.Tree == nil {
			continue
		}
		for _, meta := range pkg.Skills {
			if meta.Name != input.Skill {
				continue
			}
			path := meta.Path
			if path == "" {
				path = "skills/" + meta.Name + "/SKILL.md"
			}
			data, readErr := fs.ReadFile(pkg.Tree, path)
			if readErr != nil {
				return protocol.PluginSkillsDocument{}, true, readErr
			}
			skill, parseErr := plugins.ParseSkill(data, meta.Name)
			if parseErr != nil {
				return protocol.PluginSkillsDocument{}, true, parseErr
			}
			return protocol.PluginSkillsDocument{Skill: skill, Content: string(data)}, true, nil
		}
	}
	return protocol.PluginSkillsDocument{}, false, nil
}

func (node *Node) dispatchModuleCommand(ctx context.Context, caller protocol.NodeID, request protocol.Request, body []byte, owner moduleapi.Module, handler moduleapi.CommandHandler) (link.Admission, error) {
	if err := node.begin(); err != nil {
		return link.Admission{}, err
	}
	durable := request.Command.Durable()
	completion := make(chan link.Response, 1)
	accepted := link.Admission{Receipt: protocol.Receipt{ID: request.ID, Durable: durable}, Completion: completion}
	if durable {
		var previous *link.Response
		err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			var err error
			previous, err = admission.Admit(ctx, db, caller, request, body)
			return err
		})
		if err != nil {
			node.work.Done()
			return link.Admission{}, nodeFault(err)
		}
		if previous != nil {
			node.work.Done()
			completion <- *previous
			close(completion)
			return accepted, nil
		}
	}
	execCtx := ctx
	if durable {
		// Admitted durable mutations run on the Node lifetime so an observer
		// disconnect cannot abort them mid-flight after admission.
		execCtx = node.commandContext(commandJob{user: userFromContext(ctx), scope: ctx, caller: caller, request: request})
	}
	host := node.moduleHostFor(owner)
	go func() {
		defer node.work.Done()
		defer close(completion)
		output, events, opErr := handler.ExecuteCommand(execCtx, host, caller, request)
		res := response(output, opErr)
		if !durable && opErr == nil && len(events) > 0 {
			res = response(protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "read-only module call cannot emit events"})
		}
		if durable {
			recordCtx := context.WithoutCancel(execCtx)
			published := false
			var recordErr error
			release := node.agent.LockPublication()
			err := node.profile.Store.Node.Write(recordCtx, func(db *sql.Conn) error {
				if opErr == nil && len(events) > 0 {
					if _, err := store.RecordEvents(recordCtx, db, node.ID(), events); err != nil {
						recordErr = err
						return err
					}
					published = true
				}
				return admission.Complete(recordCtx, db, caller, request.ID, res)
			})
			release()
			if err != nil {
				if published {
					node.publish()
				}
				if fault, ok := errors.AsType[*protocol.Fault](nodeFault(err)); ok && fault.Code == protocol.ErrorCodeOutcomeUnknown {
					res = link.Response{Fault: fault}
				} else if opErr == nil && len(events) > 0 {
					unknown := response(protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "operation events could not be recorded; inspect the request before retrying"})
					if recordErr != nil {
						res = unknown
					} else {
						res = node.settle(caller, request.ID, unknown)
					}
				} else {
					res = node.settle(caller, request.ID, res)
				}
			} else if published {
				node.publish()
			}
		}
		completion <- res
	}()
	return accepted, nil
}

func (h nodeModuleHost) PluginStorageGet(ctx context.Context, inv *store.AgentInvocation, namespace, key string) (protocol.PluginStorageEntry, error) {
	ctx, scope, err := h.storageScope(ctx, inv, namespace)
	if err != nil {
		return protocol.PluginStorageEntry{}, err
	}
	if scope.Package.Name == "" {
		return protocol.PluginStorageEntry{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: namespace + " storage package is not installed"}
	}
	return h.storageGet(ctx, scope, key)
}

func (h nodeModuleHost) PluginStorageSearch(ctx context.Context, inv *store.AgentInvocation, namespace string, query protocol.PluginStorageSearch) (protocol.PluginStorageSearchPage, error) {
	ctx, scope, err := h.storageScope(ctx, inv, namespace)
	if err != nil {
		return protocol.PluginStorageSearchPage{}, err
	}
	if scope.Package.Name == "" {
		return protocol.PluginStorageSearchPage{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: namespace + " storage package is not installed"}
	}
	return h.storageSearch(ctx, scope, query)
}

func (h nodeModuleHost) PluginStorageListKeys(ctx context.Context, inv *store.AgentInvocation, namespace, prefix string, after *string, limit uint16) (protocol.PluginStoragePage, error) {
	ctx, scope, err := h.storageScope(ctx, inv, namespace)
	if err != nil {
		return protocol.PluginStoragePage{}, err
	}
	if scope.Package.Name == "" {
		return protocol.PluginStoragePage{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: namespace + " storage package is not installed"}
	}
	return h.storageListKeys(ctx, scope, prefix, after, limit)
}

func (h nodeModuleHost) PluginStorageDispatch(ctx context.Context, inv *store.AgentInvocation, namespace string, action protocol.DispatchCommand) (protocol.DispatchOutput, error) {
	ctx, scope, err := h.storageScope(ctx, inv, namespace)
	if err != nil {
		return protocol.DispatchOutput{}, err
	}
	if scope.Package.Name == "" {
		return protocol.DispatchOutput{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: namespace + " storage package is not installed"}
	}
	return h.storageDispatch(ctx, scope, action)
}

func (h nodeModuleHost) PluginStorageTransaction(ctx context.Context, inv *store.AgentInvocation, namespace string, ops []protocol.PluginTransactionOperation) ([]protocol.Output, error) {
	if inv.Turn.Config.Mode == protocol.WorkModePlan {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "planning mode permits read-only tools"}
	}
	ctx, scope, err := h.storageScope(ctx, inv, namespace)
	if err != nil {
		return nil, err
	}
	if scope.Package.Name == "" {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: namespace + " storage package is not installed"}
	}
	return h.storageTransaction(ctx, scope, ops)
}

func (h nodeModuleHost) ConfigureStorageApproval(ctx context.Context, db *sql.Conn, turn protocol.TurnID, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
	return store.ConfigureWorkspaceApproval(ctx, db, turn, value, protocol.ToolOperationStorageTransaction, protocol.Command{}, nil)
}

func (node *Node) moduleToolPresentation(name string) (protocol.ToolPresentation, protocol.ToolGrouping, *protocol.ToolDisplay, bool) {
	meta, ok := node.modules.LookupTool(name)
	if !ok {
		return "", "", nil, false
	}
	return meta.Presentation, meta.Grouping, meta.Display, true
}

func (node *Node) moduleTools(ctx context.Context, inv *store.AgentInvocation) ([]engine.Tool, error) {
	var tools []engine.Tool
	if len(node.modules.Modules) == 0 {
		return tools, nil
	}
	claimed := map[string]bool{}
	for _, reference := range inv.Turn.Plugins {
		if !legacyNativeToolPackage(reference.Name, reference.Digest) {
			claimed[reference.Name] = true
		}
	}
	owner, hasOwner := node.directoryDiscussions.Lookup(inv.Session.Association)
	for _, module := range node.modules.Modules {
		if !node.moduleActive(module) {
			continue
		}
		modHost := node.moduleHostFor(module)
		modHost.turnSession = inv.Session.ID
		if inv.FullConversationTools && hasOwner && module.ID() == owner.Module {
			modHost.discussionProject = true
		}
		built, err := module.ToolsForTurn(ctx, modHost, inv)
		if err != nil {
			for _, tool := range tools {
				if tool.Close != nil {
					_ = tool.Close()
				}
			}
			return nil, err
		}
		for index := range built {
			if claimed[built[index].LegacyPackage] {
				// A captured package keeps its aliases even when a particular tool
				// is not available in this context. The native name stays available.
				built[index].LegacyPackage, built[index].LegacyServer, built[index].LegacyName = "", "", ""
			}
		}
		tools = append(tools, built...)
	}
	return tools, nil
}

func (node *Node) hasReplacedPlugin(name, digest string) bool {
	for _, module := range node.modules.Modules {
		if node.moduleActive(module) && slices.Contains(module.ReplacesPlugins(), name) {
			return legacyNativeToolPackage(name, digest)
		}
	}
	return false
}

// suppressReplacedInstructions removes legacy plugin manifest instructions for
// packages superseded by assembled native modules so instructions are not duplicated.
func (node *Node) suppressReplacedInstructions(inv *store.AgentInvocation) {
	if len(node.modules.Modules) == 0 || len(inv.Instructions) == 0 {
		return
	}
	owners := map[string]bool{}
	for _, reference := range inv.Turn.Plugins {
		prefix := operations.Alias(reference.Name, "")
		replaced := node.hasReplacedPlugin(reference.Name, reference.Digest)
		if previous, exists := owners[prefix]; exists {
			replaced = replaced && previous
		}
		owners[prefix] = replaced
	}
	inv.Instructions = slices.DeleteFunc(slices.Clone(inv.Instructions), func(item store.AgentInstruction) bool {
		if len(item.AnyTools) == 0 {
			return false
		}
		for _, alias := range item.AnyTools {
			meta, ok := node.modules.LookupTool(alias)
			if !ok || meta.LegacyPackage == "" {
				continue
			}
			prefix := operations.Alias(meta.LegacyPackage, "")
			if owners[prefix] && !slices.ContainsFunc(item.AnyTools, func(tool string) bool { return !strings.HasPrefix(tool, prefix) }) {
				return true
			}
		}
		return false
	})
}

func (h nodeModuleHost) ListProjectTaskProposals(ctx context.Context, project protocol.ProjectID) ([]protocol.ProjectTaskProposal, error) {
	var results []protocol.ProjectTaskProposal
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		results, err = store.ListProjectTaskProposals(ctx, db, h.moduleID, project)
		return err
	})
	return results, err
}

func (h nodeModuleHost) ListPendingSessionApprovals(ctx context.Context, session protocol.SessionID) ([]moduleapi.PendingSessionApproval, error) {
	if h.node == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return nil, err
	}
	var out []moduleapi.PendingSessionApproval
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		rows, err := store.ListPendingSessionApprovals(ctx, db, session)
		if err != nil {
			return err
		}
		out = make([]moduleapi.PendingSessionApproval, 0, len(rows))
		for _, row := range rows {
			out = append(out, moduleapi.PendingSessionApproval{
				Approval:  row.Approval,
				Tool:      row.Tool,
				Arguments: row.Arguments,
			})
		}
		return nil
	})
	return out, err
}

func (h nodeModuleHost) ListConversationModes(ctx context.Context) ([]moduleapi.ConversationModeInfo, error) {
	if h.node == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node is unavailable"}
	}
	var out []moduleapi.ConversationModeInfo
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		infos, err := store.ReadPluginInfos(ctx, db)
		if err != nil {
			return err
		}
		for _, info := range infos {
			if !info.Summary.Enabled || info.Extension == nil || info.Extension.Scope != protocol.PluginScopeHost {
				continue
			}
			for _, decl := range info.Extension.ConversationModes {
				if decl.ID == "" {
					continue
				}
				label := decl.Display.Label
				if label == "" {
					label = decl.ID
				}
				out = append(out, moduleapi.ConversationModeInfo{
					Key:         info.Summary.Name + "/" + decl.ID,
					Label:       label,
					Description: decl.Instructions,
					ReadOnly:    !decl.Permissions.Write,
				})
			}
		}
		return nil
	})
	return out, err
}

func (h nodeModuleHost) ResolveSessionApproval(ctx context.Context, session protocol.SessionID, approval protocol.ApprovalID, decision protocol.ConversationDecision) (protocol.ConversationApproval, error) {
	if h.node == nil || h.moduleID == "" {
		return protocol.ConversationApproval{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return protocol.ConversationApproval{}, err
	}
	if h.turnSession != (protocol.SessionID{}) && h.turnSession == session {
		return protocol.ConversationApproval{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "cannot resolve approvals for the same active session"}
	}
	switch decision.Kind {
	case "approve", "deny", "deny_with_reason":
	default:
		return protocol.ConversationApproval{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "only one-time approve or deny decisions are allowed"}
	}
	unlockDecision := h.node.agent.LockDecision(protocol.Command{Kind: "resolve_approval"})
	defer unlockDecision()
	publication := h.node.agent.LockPublication()
	var resolved protocol.ConversationApproval
	var changes []protocol.Event
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.CheckSessionAccess(ctx, db, session); err != nil {
			return err
		}
		var err error
		resolved, changes, err = store.ResolveApproval(ctx, db, protocol.CommandResolveApprovalPayload{
			Session:  session,
			Approval: approval,
			Decision: decision,
		})
		if err != nil {
			return err
		}
		_, err = store.RecordEvents(ctx, db, h.node.ID(), changes)
		return err
	})
	if err == nil {
		h.node.conversationEvents(changes)
	}
	publication()
	if err != nil {
		return protocol.ConversationApproval{}, err
	}
	if len(changes) != 0 {
		h.node.publish()
		h.node.agent.Committed()
	}
	return resolved, nil
}

func (h nodeModuleHost) ReadSessionContextStats(ctx context.Context, session protocol.SessionID) (moduleapi.SessionContextStats, error) {
	if h.node == nil || h.moduleID == "" {
		return moduleapi.SessionContextStats{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return moduleapi.SessionContextStats{}, err
	}
	ctx = h.node.pluginContext(ctx)
	var stats moduleapi.SessionContextStats
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		stats, err = store.ReadSessionContextStats(localCtx, db, session)
		return err
	})
	return stats, err
}

func (h nodeModuleHost) ReadRoleContextWindow(ctx context.Context, role protocol.RoleReference) (uint32, error) {
	return h.ReadRoleContextWindowInTeam(ctx, role, nil)
}

func (h nodeModuleHost) ReadRoleContextWindowInTeam(ctx context.Context, role protocol.RoleReference, team *protocol.TeamID) (uint32, error) {
	if h.node == nil || h.moduleID == "" {
		return 0, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return 0, err
	}
	ctx = h.node.pluginContext(ctx)
	var limit uint32
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		limit, err = store.ReadRoleContextWindowInTeam(localCtx, db, role, team)
		return err
	})
	return limit, err
}

func (h nodeModuleHost) RebindProjectTaskWorkSession(ctx context.Context, previousSession, nextSession protocol.SessionID, role *protocol.RoleReference, worktree protocol.WorktreeID) error {
	if h.node == nil || h.moduleID == "" {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return err
	}
	ctx = h.node.pluginContext(ctx)
	return h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		return store.RebindProjectTaskWorkSession(localCtx, db, h.moduleID, previousSession, nextSession, role, worktree)
	})
}

func (h nodeModuleHost) SwitchModuleSessionBot(ctx context.Context, req moduleapi.SessionBotSwitch) (protocol.Session, error) {
	if h.node == nil || h.moduleID == "" {
		return protocol.Session{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return protocol.Session{}, err
	}
	if h.turnSession != (protocol.SessionID{}) && h.turnSession == req.Session {
		return protocol.Session{}, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "cannot switch Bot on the currently executing session"}
	}
	if active, ok := engine.ActiveTurnSession(ctx); ok && active == req.Session {
		return protocol.Session{}, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "cannot switch Bot on the currently executing session"}
	}
	ctx = h.node.pluginContext(ctx)
	publication := h.node.agent.LockPublication()
	var session protocol.Session
	var changes []protocol.Event
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localCtx := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		session, changes, err = store.SwitchModuleSessionBot(localCtx, db, h.node.ID(), h.moduleID, req)
		if err != nil || len(changes) == 0 {
			return err
		}
		_, err = store.RecordEvents(localCtx, db, h.node.ID(), changes)
		return err
	})
	if err == nil && len(changes) != 0 {
		h.node.conversationEvents(changes)
	}
	publication()
	if err != nil {
		return protocol.Session{}, err
	}
	if len(changes) != 0 {
		h.node.publish()
		h.node.agent.Committed()
	}
	return session, nil
}

func (node *Node) moduleModelContext(ctx context.Context, inv *store.AgentInvocation) ([]string, error) {
	var parts []string
	owner := ""
	if origin := inv.Run.TurnOrigin; origin != nil && origin.TaskPermission != "" {
		if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error { return store.CheckTaskTurnPermission(ctx, db, inv) }); err != nil {
			return nil, err
		}
		owner = origin.Module
	}
	for _, module := range node.modules.Modules {
		provider, ok := module.(moduleapi.ModelContextProvider)
		if !ok || !node.moduleActive(module) {
			continue
		}
		host := node.moduleHostFor(module)
		host.turnSession = inv.Session.ID
		contextParts, err := provider.ModelContextForTurn(ctx, host, inv)
		if err != nil {
			return nil, err
		}
		parts = append(parts, contextParts...)
		if host.projectWorkPolicy && module.ID() == owner {
			owner = ""
		}
	}
	if owner != "" {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "task policy provider unavailable before execution"}
	}
	return parts, nil
}
