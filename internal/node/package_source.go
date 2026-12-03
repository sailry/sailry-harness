package node

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A package callback may exchange items only for the project captured by the
// Node. A source binding conveys no access to another project or package.
func packageSourceProject(ctx context.Context, db *sql.Conn, scope *protocol.PluginContext) (protocol.ProjectID, error) {
	if scope == nil || scope.Invocation == nil || scope.Package.Name == "" {
		return protocol.ProjectID{}, permissionDenied()
	}
	var project protocol.ProjectID
	if scope.Session != nil {
		if err := store.CheckSessionAccess(ctx, db, *scope.Session); err != nil {
			return project, err
		}
		session, err := store.ReadSession(ctx, db, *scope.Session)
		if err != nil {
			return project, err
		}
		if session.Project == nil || scope.Worktree != nil && *scope.Worktree != session.Worktree {
			return project, permissionDenied()
		}
		project = *session.Project
	} else if scope.Worktree != nil {
		trees, err := store.ReadWorktrees(ctx, db)
		if err != nil {
			return project, err
		}
		for _, tree := range trees {
			if tree.ID == *scope.Worktree && tree.Project != nil {
				project = *tree.Project
				break
			}
		}
	}
	if project == (protocol.ProjectID{}) {
		if scope.Session == nil && scope.Worktree == nil {
			return protocol.ProjectID{}, nil
		}
		return project, permissionDenied()
	}
	_, err := moduleProjectPath(ctx, db, project)
	return project, err
}

type packageSourceHandler struct{ node *Node }

var packageSourceCommands = map[string]moduleapi.CommandPolicy{
	protocol.CallPackageSource: {},
}

func (packageSourceHandler) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return packageSourceCommands
}

func (h packageSourceHandler) ExecuteCommand(ctx context.Context, _ moduleapi.Host, _ protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	var project protocol.ProjectID
	if err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		project, err = packageSourceProject(ctx, db, request.Plugin)
		return err
	}); err != nil {
		return protocol.Output{}, nil, err
	}
	var provider moduleapi.PackageSourceProvider
	var owner moduleapi.Module
	for _, m := range h.node.registeredModules {
		if source, ok := m.Module.(moduleapi.PackageSourceProvider); ok {
			if provider != nil {
				return protocol.Output{}, nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "multiple package source providers"}
			}
			provider, owner = source, m.Module
		}
	}
	if provider == nil {
		return protocol.Output{}, nil, moduleUnavailable("package sources")
	}
	call := request.Command.Data.(*protocol.PackageSourceCall)
	data, err := provider.CallPackageSource(ctx, h.node.moduleHostFor(owner), request.Plugin.Package.Name, project, call.Operation, call.Input)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	result := protocol.NativeModuleResult{Output: data}
	if err := result.Validate(); err != nil {
		return protocol.Output{}, nil, err
	}
	var events []protocol.Event
	if call.Operation == "report" || call.Operation == "report_owner_message" {
		events = []protocol.Event{{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{}}}
	}
	return protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &result}, events, nil
}
