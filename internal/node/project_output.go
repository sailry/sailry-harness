package node

import (
	"context"
	"io/fs"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Only publish new tool outputs, never replayed history, user attachments or
// workspace edits. A project-relative path cannot identify another checkout.
func (node *Node) notifyProjectOutput(ctx context.Context, inv *store.AgentInvocation, paths []string) {
	if node == nil || inv == nil || len(paths) == 0 || ctx.Err() != nil || !inv.Worktree.Main ||
		inv.Worktree.Project == nil || inv.Session.Project == nil || *inv.Session.Project != *inv.Worktree.Project ||
		inv.Session.Worktree != inv.Worktree.ID || inv.Session.ID == (protocol.SessionID{}) || inv.Session.Archived ||
		inv.Session.Delegation != nil || inv.Turn.Config.Resource != nil || inv.Turn.Config.Assistant != nil || store.DiscussionOnly(inv.Session) ||
		inv.AuthorizationFailure != nil || inv.Turn.Config.Mode == protocol.WorkModePlan || inv.Turn.Roles.GroupObserver || inv.ChildRole != nil {
		return
	}
	for _, path := range paths {
		if !fs.ValidPath(path) || path == "." || strings.ContainsAny(path, "\\:\x00") {
			return
		}
	}
	var startedMs int64
	if inv.Run.StartedMs != nil {
		startedMs = *inv.Run.StartedMs
	}
	for _, module := range node.modules.Modules {
		if observer, ok := module.(moduleapi.ProjectOutputObserver); ok {
			userCtx := store.WithCapturedUser(store.WithUser(ctx, inv.User), inv.StorageUser)
			observer.OnProjectOutput(userCtx, node.moduleHostFor(module), moduleapi.ProjectOutputEvent{
				Project: *inv.Worktree.Project, Session: inv.Session.ID, Paths: slices.Clone(paths),
				StartedMs: startedMs,
				Route:     outputRoute(inv.Message.OutputRoute, module.ID(), *inv.Worktree.Project),
				Entities:  outputEntities(inv.Message.References, *inv.Worktree.Project),
			})
		}
	}
}

func outputRoute(route *protocol.ProjectOutputRoute, module string, project protocol.ProjectID) *protocol.ProjectOutputRoute {
	if route == nil || route.Module != module || route.Project != project.String() || route.Revision == 0 || route.ID == "" || len(route.ID) > 128 {
		return nil
	}
	copy := *route
	return &copy
}

func outputEntities(refs []protocol.ConversationReference, project protocol.ProjectID) []protocol.ConversationReferenceTargetEntityPayload {
	var entities []protocol.ConversationReferenceTargetEntityPayload
	for _, ref := range refs {
		if ref.Target.Kind != "entity" || ref.Node != nil {
			continue
		}
		entity, ok := protocol.DataAs[protocol.ConversationReferenceTargetEntityPayload](ref.Target.Data)
		if ok && entity.Project == project.String() {
			entity.Summary = ""
			entities = append(entities, entity)
		}
	}
	return entities
}
