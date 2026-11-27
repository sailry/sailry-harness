// Package view binds product-owned templates to the shared Desktop renderer.
package view

import (
	"context"

	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type (
	Session                 = viewapi.Session
	SessionConfig           = viewapi.SessionConfig
	TerminalInfo            = viewapi.TerminalInfo
	Change                  = viewapi.Change
	Receipt                 = viewapi.Receipt
	SourceFile              = viewapi.SourceFile
	Destination             = viewapi.Destination
	Terminal                = viewapi.Terminal
	ConversationSpec        = viewapi.ConversationSpec
	ConversationDraft       = viewapi.ConversationDraft
	ConversationAssociation = viewapi.ConversationAssociation
	GroupChatMembers        = protocol.GroupChatMembers
	ConversationIdentity    = viewapi.ConversationIdentity
	ComposerProfile         = viewapi.ComposerProfile
	ComposerModel           = viewapi.ComposerModel
	Conversation            = viewapi.Conversation
	ProviderAccount         = viewapi.ProviderAccount
	Services                = viewapi.Services
)

// GroupChatAssociationKind identifies a group chat in a ConversationAssociation.
const GroupChatAssociationKind = protocol.GroupChatAssociationKind
const NamedGroupChatAssociationKind = protocol.NamedGroupChatAssociationKind

func WithServices(ctx context.Context, services Services) context.Context {
	return viewapi.WithServices(ctx, services)
}

func WindowServices(ctx context.Context) (Services, bool) {
	return viewapi.WindowServices(ctx)
}
