package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	CommandPutRolePayload   = protocol.CommandPutRolePayload
	CommandPutTeamPayload   = protocol.CommandPutTeamPayload
	CommandSaveSshPayload   = protocol.CommandSaveSshPayload
	ConnectionSharing       = protocol.ConnectionSharing
	ConversationAssociation = protocol.ConversationAssociation
	ConversationExecution   = protocol.ConversationExecution
	GroupChatMembers        = protocol.GroupChatMembers
	RoleID                  = protocol.RoleID
	TeamProfile             = protocol.TeamProfile
)

const (
	BotAssociationKind            = protocol.BotAssociationKind
	ConversationExecutionModel    = protocol.ConversationExecutionModel
	ConversationExecutionTeam     = protocol.ConversationExecutionTeam
	GroupChatAssociationKind      = protocol.GroupChatAssociationKind
	NamedGroupChatAssociationKind = protocol.NamedGroupChatAssociationKind
	ProjectLeadAssociationKind    = protocol.ProjectLeadAssociationKind
)

func DefaultRoleProfile() RoleProfile { return protocol.DefaultRoleProfile() }

func DefaultTeamProfile() TeamProfile { return protocol.DefaultTeamProfile() }

func NewRoleID() RoleID { return protocol.NewRoleID() }

func NewTeamID() TeamID { return protocol.NewTeamID() }
