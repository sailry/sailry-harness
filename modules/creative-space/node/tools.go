package creativenode

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"sync"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

//go:embed tools.json
var canvasCatalogJSON []byte

var canvasCatalog = sync.OnceValues(func() (moduleapi.CatalogSpec, error) {
	return moduleapi.LoadCatalog(canvasCatalogJSON)
})

func (*module) Catalog() []moduleapi.ToolMeta {
	catalog, err := canvasCatalog()
	if err != nil {
		return nil
	}
	meta := make([]moduleapi.ToolMeta, 0, len(catalog.Tools))
	for _, spec := range catalog.Tools {
		meta = append(meta, spec.Meta())
	}
	return meta
}

// Never widen a projectless, connection-only or restricted discussion turn to
// a project based on a tool argument, mention or an earlier destination.
func canvasTurn(inv *contract.AgentInvocation) bool {
	return inv != nil && inv.AuthorizationFailure == nil && !inv.Session.Archived &&
		inv.Session.ID != (protocol.SessionID{}) && inv.Session.Project != nil &&
		*inv.Session.Project != (protocol.ProjectID{}) && inv.Worktree.Project != nil &&
		*inv.Worktree.Project == *inv.Session.Project && inv.Turn.Config.Resource == nil &&
		!contract.DiscussionOnly(inv.Session)
}

func canvasWritable(inv *contract.AgentInvocation) bool {
	return inv.Turn.Config.Mode != protocol.WorkModePlan && !inv.Turn.Roles.GroupObserver &&
		(inv.ChildRole == nil || !inv.ChildRole.ReadOnly)
}

type canvasCall func(context.Context, model.Request) (model.Result, error)

func (*module) ToolsForTurn(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation) ([]toolapi.Tool, error) {
	if host == nil || !canvasTurn(inv) {
		return nil, nil
	}
	if err := host.CheckProjectAccess(ctx, *inv.Session.Project, false); err != nil {
		return nil, nil
	}
	catalog, err := canvasCatalog()
	if err != nil {
		return nil, err
	}
	project, session := *inv.Session.Project, inv.Session.ID
	call := func(ctx context.Context, req model.Request) (model.Result, error) {
		if !canvasTurn(inv) || *inv.Session.Project != project || inv.Session.ID != session || !req.ReadOnly() && !canvasWritable(inv) {
			return model.Result{}, denied()
		}
		return invoke(ctx, host, inv, req)
	}
	var tools []toolapi.Tool
	for _, spec := range catalog.Tools {
		if !spec.Available(inv) || !spec.ReadOnly && !canvasWritable(inv) {
			continue
		}
		tool, err := moduleapi.BuildCustomTool(spec, catalog.Instructions, func(ctx context.Context, request canonical.ToolRequest) toolapi.ToolResult {
			var value any
			var err error
			if spec.Name == "preview_canvas" {
				value, err = previewCanvas(ctx, call, host, inv, request.Arguments)
			} else {
				value, err = runCanvasTool(ctx, call, spec.Name, request.Arguments)
			}
			if err != nil {
				var fault *protocol.Fault
				if errors.As(err, &fault) {
					return toolapi.ToolResult{Failure: fault}
				}
				return toolapi.ToolResult{Failure: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: err.Error()}}
			}
			return toolapi.ToolResult{Value: value}
		})
		if err != nil {
			return nil, err
		}
		// Use the native approval path. A canvas is shared project state, not
		// private plugin storage eligible for automatic storage approval.
		tool.Binding = &contract.ApprovalBinding{Tool: spec.Name, Module: ModuleID}
		tools = append(tools, tool)
	}
	return tools, nil
}

func decodeCanvasArgs(raw json.RawMessage, dst any) error {
	if len(raw) > 128<<10 || !json.Valid(raw) || bytes.TrimSpace(raw)[0] != '{' {
		return errors.New("expected a canvas argument object up to 128 KiB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func runCanvasTool(ctx context.Context, call canvasCall, name string, raw json.RawMessage) (any, error) {
	switch name {
	case "list_canvases":
		var args canvasPage
		if err := decodeCanvasArgs(raw, &args); err != nil {
			return nil, err
		}
		return args.list(ctx, call)
	case "read_canvas":
		var args canvasRead
		if err := decodeCanvasArgs(raw, &args); err != nil {
			return nil, err
		}
		return args.read(ctx, call)
	case "create_canvas":
		var args struct {
			Name string `json:"name"`
		}
		if err := decodeCanvasArgs(raw, &args); err != nil {
			return nil, err
		}
		return createCanvas(ctx, call, args.Name)
	case "update_canvas":
		var args canvasUpdate
		if err := decodeCanvasArgs(raw, &args); err != nil {
			return nil, err
		}
		return args.update(ctx, call)
	default:
		return nil, errors.New("unknown canvas tool")
	}
}
