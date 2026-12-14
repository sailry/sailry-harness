//go:build !sailry_no_browser

package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/externalbrowser"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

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

func (h nodeModuleHost) ExternalBrowserCloseOnCancel(ctx context.Context, session protocol.SessionID) func() error {
	var closing sync.Once
	return func() error {
		if ctx.Err() != nil {
			closing.Do(func() { h.node.externalBrowser.Close(session) })
		}
		return nil
	}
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
