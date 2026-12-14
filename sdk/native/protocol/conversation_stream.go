package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	CommandReadSessionPayload         = protocol.CommandReadSessionPayload
	CommandSubmitTurnPayload          = protocol.CommandSubmitTurnPayload
	QueuedTurn                        = protocol.QueuedTurn
	ConversationSnapshot              = protocol.ConversationSnapshot
	ConversationFrame                 = protocol.ConversationFrame
	ConversationChange                = protocol.ConversationChange
	ConversationDraft                 = protocol.ConversationDraft
	ConversationPartToolCallPayload   = protocol.ConversationPartToolCallPayload
	ConversationPartToolResultPayload = protocol.ConversationPartToolResultPayload
	ConversationQuestion              = protocol.ConversationQuestion
)
