package node

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) discussionDocumentTools(ctx context.Context, inv *store.AgentInvocation) ([]engine.Tool, error) {
	if !inv.Session.IsSailryBotDiscussion() {
		return nil, nil
	}
	for _, module := range node.registeredModules {
		provider, ok := module.Module.(moduleapi.DiscussionDocumentProvider)
		if ok {
			modHost := node.moduleHostFor(module.Module)
			modHost.turnSession = inv.Session.ID
			return provider.DiscussionDocumentTools(ctx, modHost, inv)
		}
	}
	return nil, nil
}

// discussionDocumentIO runs the native artifact commands without workspace roots
// or package dispatch. Tool reads are stricter than controller reads of cards
// from other conversations that were deliberately shared into this history.
func (node *Node) discussionDocumentIO(ctx context.Context, caller protocol.NodeID, request protocol.Request, _ *files.Prepared, effect *workspaceCompletion) (protocol.Output, error) {
	scope := request.Plugin
	if scope == nil || scope.Session == nil || scope.Turn == nil {
		return protocol.Output{}, permissionDenied()
	}
	ctx, err := node.authorizeCommand(ctx, caller, request)
	if err != nil {
		return protocol.Output{}, err
	}
	switch request.Command.Kind {
	case "list_artifacts":
		input := request.Command.Data.(*protocol.CommandListArtifactsPayload)
		if input.Session != *scope.Session {
			return protocol.Output{}, permissionDenied()
		}
		var page protocol.ArtifactPage
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			page, err = store.ListDiscussionDocuments(ctx, db, input.Session, input.After, input.Limit)
			return err
		})
		return protocol.Output{Kind: "artifacts", Data: page}, err
	case "read_artifact":
		return node.readArtifact(ctx, request, store.CaptureDiscussionDocumentRead)
	case "write_artifact":
		return node.writeArtifact(ctx, request, effect, store.CaptureDiscussionDocumentWrite)
	default:
		return protocol.Output{}, permissionDenied()
	}
}
