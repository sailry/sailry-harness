package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
)

func (node *Node) discussionTools(ctx context.Context, inv *store.AgentInvocation) ([]engine.Tool, error) {
	if inv.Session.Archived {
		return nil, nil
	}
	if !inv.Session.IsSailryBotDiscussion() {
		return node.moduleTools(ctx, inv)
	}
	// Module capture itself can start services (e.g. MCP). Only call the
	// compile-time Code assistant and the dedicated document provider.
	var project []engine.Tool
	for _, module := range node.registeredModules {
		provider, ok := module.Module.(moduleapi.DiscussionToolProvider)
		if !ok || !provider.ProvidesDiscussionTools() || !module.RuntimeAvailable(node.runningModuleServices()) {
			continue
		}
		modHost := node.moduleHostFor(module.Module)
		modHost.discussionProject = true
		modHost.turnSession = inv.Session.ID
		var err error
		project, err = module.ToolsForTurn(ctx, modHost, inv)
		if err != nil {
			return nil, err
		}
		break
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
