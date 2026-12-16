// Package bot exposes Harness's native Node Bot & Group module and extension
// hooks for product assemblies such as Sailry Work and Sailry Code.
package bot

import (
	"context"

	botnode "github.com/sailry/sailry-harness/modules/bot/node"
	botservice "github.com/sailry/sailry-harness/modules/bot/service"
	native "github.com/sailry/sailry-harness/sdk/native/node/api"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
)

const (
	// ModuleID is the stable native Node module ID ("bot").
	ModuleID = botnode.ModuleID

	// DefaultAssociationNamespace is the default native discussion namespace ("sailry-bot").
	DefaultAssociationNamespace = botservice.DefaultAssociationNamespace

	// BotDeskAssociation identifies a 1-on-1 Bot contact conversation ("bot_desk").
	BotDeskAssociation = botservice.BotDeskAssociation

	// SquadDeskAssociation identifies a multi-Bot Group conversation ("squad_desk").
	SquadDeskAssociation = botservice.SquadDeskAssociation

	// DefaultBotID identifies the built-in default Bot ("default").
	DefaultBotID = botservice.DefaultBotID
)

// Channel kinds and external member roles.
const (
	ChannelKindBuiltin   = botservice.ChannelKindBuiltin
	ChannelKindPlugin    = botservice.ChannelKindPlugin
	ExternalMemberOwner  = botservice.ExternalMemberOwner
	ExternalMemberMember = botservice.ExternalMemberMember
)

// Service & extension types re-exported for product modules.
type (
	ContactInfo            = botnode.ContactInfo
	PromptContributor      = botnode.PromptContributor
	ToolContributor        = botnode.ToolContributor
	MentionCandidate       = botnode.MentionCandidate
	MentionProvider        = botnode.MentionProvider
	PermissionProvider     = botnode.PermissionProvider
	IMReplyFormatter       = botnode.IMReplyFormatter
	IMCommandHandler       = botnode.IMCommandHandler
	TurnOriginMatcher      = botnode.TurnOriginMatcher
	TurnCompletionObserver = botnode.TurnCompletionObserver
	Option                 = botnode.Option
	StateSnapshot          = botnode.StateSnapshot
	IMChannelStatus        = botnode.IMChannelStatus

	ChannelKind        = botservice.ChannelKind
	ChannelDriver      = botservice.ChannelDriver
	ChannelConfig      = botservice.ChannelConfig
	ChannelReceipt     = botservice.ChannelReceipt
	ChannelEffect      = botservice.ChannelEffect
	ExternalMemberRole = botservice.ExternalMemberRole
	ExternalMember     = botservice.ExternalMember
)

// ChannelDrivers lists all built-in external IM channel drivers.
var ChannelDrivers = botservice.ChannelDrivers

// BuiltinChannelDriver looks up a built-in IM driver by ID.
func BuiltinChannelDriver(id string) (ChannelDriver, bool) {
	return botservice.BuiltinChannelDriver(id)
}

// ChannelSecretField reports whether config key holds a secret credential.
func ChannelSecretField(key string) bool {
	return botservice.ChannelSecretField(key)
}

// NormalizeContactKey canonicalizes a contact key ("role:<uuid>", "team:<uuid>", "bot:<id>").
func NormalizeContactKey(raw string) string {
	return botservice.NormalizeContactKey(raw)
}

// Module returns the Harness Bot Node module configured with opts.
func Module(opts ...Option) native.Module {
	return botnode.Module(opts...)
}

// Option constructors.
var (
	WithAssociationNamespace   = botnode.WithAssociationNamespace
	WithPromptContributor      = botnode.WithPromptContributor
	WithToolContributor        = botnode.WithToolContributor
	WithMentionProvider        = botnode.WithMentionProvider
	WithPermissionProvider     = botnode.WithPermissionProvider
	WithTaskOwnerResolver      = botnode.WithTaskOwnerResolver
	WithChannelAdapter         = botnode.WithChannelAdapter
	WithIMReplyFormatter       = botnode.WithIMReplyFormatter
	WithIMCommandHandler       = botnode.WithIMCommandHandler
	WithTurnOriginMatcher      = botnode.WithTurnOriginMatcher
	WithTurnCompletionObserver = botnode.WithTurnCompletionObserver
)

// IsExternalChannelTurn reports whether inv was initiated by an external IM
// channel managed by Harness modules/bot.
func IsExternalChannelTurn(inv *native.AgentInvocation) bool {
	return botnode.IsExternalChannelTurn(inv)
}

// ContactExecutionPermission returns the configured execution permission
// (ask/smart/full) for a Bot or Group contact on host.
func ContactExecutionPermission(host native.Host, target string) protocol.Permission {
	return botnode.ContactExecutionPermission(host, target)
}

// ResolveLiveContact checks the current directory and captured speaker for a product operation.
func ResolveLiveContact(ctx context.Context, host native.Host, inv *native.AgentInvocation, namespace string, allow TurnOriginMatcher) (ContactInfo, bool, error) {
	return botnode.ResolveLiveContact(ctx, host, inv, namespace, allow)
}

// DefaultDirectorySession looks up the earliest active contact discussion
// without creating one.
func DefaultDirectorySession(ctx context.Context, host native.Host, namespace, kind, identity string) (protocol.SessionID, error) {
	return botnode.DefaultDirectorySession(ctx, host, namespace, kind, identity)
}

// EnsureContactSession returns the default Bot or Group desk session for target
// ("role:<uuid>" or "team:<uuid>"), creating one via the registered "bot"
// module host if none exists yet.
func EnsureContactSession(ctx context.Context, host native.Host, target string) (protocol.SessionID, error) {
	return botnode.EnsureContactSession(ctx, host, target)
}

// PostExternalMessage posts an external-sender delivery into a Bot/Group
// contact session using the registered "bot" module host.
func PostExternalMessage(ctx context.Context, host native.Host, post native.TaskDeliveryPost) (bool, error) {
	return botnode.PostExternalMessage(ctx, host, post)
}

// QueueContactTurn queues a turn into a Bot/Group contact session using the
// registered "bot" module host.
func QueueContactTurn(ctx context.Context, host native.Host, req native.ModuleTurn) (protocol.TurnID, error) {
	return botnode.QueueContactTurn(ctx, host, req)
}

// FormatIMPlainText converts Desktop-oriented Markdown into clean IM plain text.
func FormatIMPlainText(text string) string {
	return botnode.FormatIMPlainText(text)
}

// HasContactDispatchApproval reports whether automatic dispatch via a Bot or
// Group currently has a matching grant. This check does not consume the grant.
func HasContactDispatchApproval(ctx context.Context, host native.Host, project protocol.ProjectID) (bool, error) {
	return botnode.HasContactDispatchApproval(ctx, host, project)
}
