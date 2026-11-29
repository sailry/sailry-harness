package protocol

import (
	"github.com/sailry/sailry-harness/internal/portraits"
	"github.com/sailry/sailry-harness/internal/protocol"
)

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
	BotDeskAssociation            = protocol.BotDeskAssociation
	SquadDeskAssociation          = protocol.SquadDeskAssociation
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

// ValidBotAvatar reports whether icon names a supported Bot portrait.
func ValidBotAvatar(icon string) bool { return protocol.ValidBotAvatar(icon) }

// BotAvatarFor returns the stable default portrait for an identity.
func BotAvatarFor(seed string) string { return protocol.BotAvatarFor(seed) }

// RegisterLegacyBotAvatar binds a product's saved ID to a gallery portrait.
// Call it when assembling a product; registering the same pair is idempotent.
func RegisterLegacyBotAvatar(alias, preset string) error {
	return portraits.RegisterLegacyAlias(alias, preset)
}
