package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) discussionTools(ctx context.Context, inv *store.AgentInvocation) ([]engine.Tool, error) {
	if inv.Session.Archived {
		return nil, nil
	}
	if !inv.Session.IsSailryBotDiscussion() {
		return node.moduleTools(ctx, inv)
	}
	// Module capture can start services. A directory discussion belongs to
	// its declaring module, which supplies its complete tool set.
	var project []engine.Tool
	directory := inv.Session.Association.IsDirectoryDiscussion()
	owner, registered := node.directoryDiscussions.Lookup(inv.Session.Association)
	for _, module := range node.modules.Modules {
		if directory && (!registered || module.ID() != owner.Module) {
			continue
		}
		provider, ok := module.(moduleapi.DiscussionToolProvider)
		if !ok || !provider.ProvidesDiscussionTools() || !node.moduleActive(module) {
			continue
		}
		modHost := node.moduleHostFor(module)
		modHost.discussionProject = true
		modHost.turnSession = inv.Session.ID
		var err error
		project, err = module.ToolsForTurn(ctx, modHost, inv)
		if err != nil {
			return nil, err
		}
		for i := range project {
			project[i].TraceModule = module.ID()
		}
		if directory {
			return project, nil
		}
		break
	}
	if directory {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "the native discussion provider is unavailable"}
	}
	documents, err := node.discussionDocumentTools(ctx, inv)
	if err != nil {
		for _, tool := range project {
			if tool.Close != nil {
				_ = tool.Close()
			}
		}
		return nil, err
	}
	return append(project, documents...), nil
}
