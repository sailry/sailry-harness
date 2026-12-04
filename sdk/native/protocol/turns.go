package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	ConversationStart          = protocol.ConversationStart
	ConversationInput          = protocol.ConversationInput
	ConversationExternalSender = protocol.ConversationExternalSender
	SessionConfig              = protocol.SessionConfig
	WorkMode                   = protocol.WorkMode
	Permission                 = protocol.Permission
)

const (
	WorkModeCode      = protocol.WorkModeCode
	WorkModePlan      = protocol.WorkModePlan
	WorkModeFlagship  = protocol.WorkModeFlagship
	PermissionAsk     = protocol.PermissionAsk
	PermissionSmart   = protocol.PermissionSmart
	PermissionProject = protocol.PermissionProject
	PermissionFull    = protocol.PermissionFull
)

func DefaultConversationStart() ConversationStart { return protocol.DefaultConversationStart() }
func DefaultConversationInput() ConversationInput { return protocol.DefaultConversationInput() }
