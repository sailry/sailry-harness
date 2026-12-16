package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	StandingApprovalID                   = protocol.StandingApprovalID
	StandingApprovalScope                = protocol.StandingApprovalScope
	StandingApproval                     = protocol.StandingApproval
	StandingApprovalDraft                = protocol.StandingApprovalDraft
	CommandListStandingApprovalsPayload  = protocol.CommandListStandingApprovalsPayload
	CommandRevokeStandingApprovalPayload = protocol.CommandRevokeStandingApprovalPayload
	EventStandingApprovalsChangedPayload = protocol.EventStandingApprovalsChangedPayload
	ConversationApprovalSource           = protocol.ConversationApprovalSource
	ConversationApprovalState            = protocol.ConversationApprovalState
	ConversationApproval                 = protocol.ConversationApproval
)

const (
	ConversationApprovalSourceTimeout       = protocol.ConversationApprovalSourceTimeout
	ConversationApprovalSourceUser          = protocol.ConversationApprovalSourceUser
	ConversationApprovalSourceStandingGrant = protocol.ConversationApprovalSourceStandingGrant
	ConversationApprovalStatePending        = protocol.ConversationApprovalStatePending
	ConversationApprovalStateApproved       = protocol.ConversationApprovalStateApproved
	ConversationApprovalStateDenied         = protocol.ConversationApprovalStateDenied
	ConversationApprovalStateCancelled      = protocol.ConversationApprovalStateCancelled
)

func NewStandingApprovalID() StandingApprovalID { return protocol.NewStandingApprovalID() }

func ParseStandingApprovalID(value string) (StandingApprovalID, error) {
	return protocol.ParseStandingApprovalID(value)
}

func DefaultStandingApprovalScope() StandingApprovalScope {
	return protocol.DefaultStandingApprovalScope()
}

func DefaultStandingApproval() StandingApproval {
	return protocol.DefaultStandingApproval()
}

func DefaultStandingApprovalDraft() StandingApprovalDraft {
	return protocol.DefaultStandingApprovalDraft()
}

func DefaultCommandListStandingApprovalsPayload() CommandListStandingApprovalsPayload {
	return protocol.DefaultCommandListStandingApprovalsPayload()
}
