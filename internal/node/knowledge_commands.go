package node

import "github.com/sailry/sailry-harness/internal/protocol"

func knowledgeCommand(kind string) bool {
	return protocol.KnowledgeCommand(kind)
}

// knowledgeOperation reports a knowledge tool. The Node binds these to the
// ordinary knowledge commands with the ownership captured for the turn.
func knowledgeOperation(operation protocol.ToolOperation) bool {
	switch operation {
	case protocol.ToolOperationKnowledgeQuery, protocol.ToolOperationKnowledgeRead, protocol.ToolOperationKnowledgeCollections,
		protocol.ToolOperationKnowledgeCreate, protocol.ToolOperationKnowledgeRebuild, protocol.ToolOperationKnowledgeRemove:
		return true
	}
	return false
}
