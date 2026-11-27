package node

import "context"

// AttachmentHost reads a published attachment from the agent invocation supplied
// by ToolsForTurn. The caller's byte limit is enforced before loading its data.
type AttachmentHost interface {
	ReadTurnAttachment(ctx context.Context, invocation *AgentInvocation, id string, maxBytes uint64) (displayName string, data []byte, err error)
}
