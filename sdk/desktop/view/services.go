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
	FileImport              = viewapi.FileImport
	SourceFile              = viewapi.SourceFile
	Destination             = viewapi.Destination
	Terminal                = viewapi.Terminal
	ConversationSpec        = viewapi.ConversationSpec
	ConversationOverview    = viewapi.ConversationOverview
	ConversationSource      = viewapi.ConversationSource
	ConversationDraft       = viewapi.ConversationDraft
	ConversationAssociation = viewapi.ConversationAssociation
	GroupChatMembers        = protocol.GroupChatMembers
	ConversationIdentity    = viewapi.ConversationIdentity
	ConversationPrompt      = viewapi.ConversationPrompt
	PanelTabSpec            = viewapi.PanelTabSpec
	DocumentTabSpec         = viewapi.DocumentTabSpec
	MessageReference        = viewapi.MessageReference
	SendMessageRequest      = viewapi.SendMessageRequest
	ComposerProfile         = viewapi.ComposerProfile
	ComposerModel           = viewapi.ComposerModel
	ComposerNotice          = viewapi.ComposerNotice
	Conversation            = viewapi.Conversation
	ProviderAccount         = viewapi.ProviderAccount
	NotificationTarget      = protocol.NotificationTarget
	UsageSource             = viewapi.UsageSource
	UsageNodeView           = viewapi.UsageNodeView
	UsageNodeSource         = viewapi.UsageNodeSource
	UsageScopedGroup        = viewapi.UsageScopedGroup
	UsageScopedRequest      = viewapi.UsageScopedRequest
	UsageScopedPage         = viewapi.UsageScopedPage
	UsageSummary            = viewapi.UsageSummary
	UsageOverview           = viewapi.UsageOverview
	UsageWatch              = viewapi.UsageWatch
	UsageInventory          = viewapi.UsageInventory
	UsageSample             = viewapi.UsageSample
	UsageServices           = viewapi.UsageServices
	MemoryFilter            = viewapi.MemoryFilter
	MemorySummary           = protocol.MemorySummary
	NodeAvailability        = viewapi.NodeAvailability
	Services                = viewapi.Services
	ProjectActions          = viewapi.ProjectActions
	NodeInfo                = viewapi.NodeInfo // one entry of Services.Nodes
	FileTypes               = viewapi.FileTypes
	DirectoryOptions        = viewapi.DirectoryOptions
)

// GroupChatAssociationKind identifies a group chat in a ConversationAssociation.
const GroupChatAssociationKind = protocol.GroupChatAssociationKind
const NamedGroupChatAssociationKind = protocol.NamedGroupChatAssociationKind
const ProjectLeadAssociationKind = protocol.ProjectLeadAssociationKind
const BotAssociationKind = protocol.BotAssociationKind

// RichDocumentLimit is the maximum size loaded for rich document previews (64 MiB).
const RichDocumentLimit = viewapi.RichDocumentLimit

// IsRichDocument reports whether name is a rich document format handled by
// the embedded offline document previewer.
func IsRichDocument(name string) bool {
	return viewapi.IsRichDocument(name)
}

func WithServices(ctx context.Context, services Services) context.Context {
	return viewapi.WithServices(ctx, services)
}

func WindowServices(ctx context.Context) (Services, bool) {
	return viewapi.WindowServices(ctx)
}
