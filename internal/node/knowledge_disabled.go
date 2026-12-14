//go:build sailry_no_knowledge

package node

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const knowledgeAvailable = false

type knowledgeOptions struct{}
type knowledgeService struct{}

func (*knowledgeService) Invalidate() {}
func (*knowledgeService) Refresh()    {}
func (*knowledgeService) Close()      {}
func (*knowledgeService) SearchStorage(context.Context, protocol.Request) (protocol.PluginStorageSearchPage, error) {
	return protocol.PluginStorageSearchPage{}, moduleUnavailable("knowledge")
}
func (*Node) initKnowledge(context.Context) error { return nil }
func (*Node) followKnowledgeStorage(_ context.Context, _ *sql.Conn, _ protocol.Request, changes []protocol.Event) ([]protocol.Event, error) {
	return changes, nil
}
func (*Node) refreshKnowledgeStorage(protocol.Command, []protocol.Event) {}
func (*Node) reactKnowledge(localmodels.Update, localmodels.Update)      {}
func (*Node) dispatchKnowledge(context.Context, protocol.NodeID, protocol.Request, []byte) (link.Admission, error) {
	return link.Admission{}, moduleUnavailable("knowledge")
}
func (*Node) readKnowledge(_ context.Context, r protocol.Request) (protocol.Output, error) {
	// A resource catalog can still list files and worktrees.
	if r.Command.Kind == "list_knowledge_collections" {
		return protocol.Output{Kind: "knowledge_collections", Data: []protocol.KnowledgeCollection{}}, nil
	}
	return protocol.Output{}, moduleUnavailable("knowledge")
}
func (*Node) knowledgeTools(*store.AgentInvocation, *operations.Catalog) ([]engine.Tool, error) {
	return nil, nil
}
