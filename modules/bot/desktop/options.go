// Package botdesktop provides Harness's native Desktop Bot & Group workspace
// page and its UI extension slots for product modules.
package botdesktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// MemberView describes one member Bot inside a Group contact.
type MemberView struct {
	Key         string
	ID          string
	Name        string
	Icon        string
	Description string
}

// ContactView describes one Bot or Group entry in the sidebar and active view.
type ContactView struct {
	Key              string // "role:<uuid>" or "team:<uuid>"
	ID               string // bare role or team UUID
	Kind             string // "bot" or "group"
	Name             string
	ModelName        string
	Icon             string
	Description      string
	MemberAvatars    []string
	Members          []MemberView
	Node             protocol.NodeID
	SessionID        protocol.SessionID
	SessionTitle     string
	SessionFP        string
	Sessions         []viewapi.Session
	ArchivedSessions []viewapi.Session
	CreationOrder    uint64
	LastActivity     int64
	Unread           bool
	Replying         bool
	Builtin          bool // true for built-in non-removable entries such as the default group
	Pinned           bool
	PinnedAt         int64
}

// SlotContext gives UI slot contributors read access to the active contact and
// safe navigation callbacks on the UI thread.
type SlotContext struct {
	Node              protocol.NodeID
	CanWrite          bool
	Services          viewapi.Services
	Contact           ContactView
	SelectContact     func(node protocol.NodeID, contactKey string)
	OpenProfile       func(contactKey string)
	Mention           func(kind, id string)
	FillContactPrompt func(node protocol.NodeID, contactKey, text string) bool
	SendContactPrompt func(node protocol.NodeID, contactKey, text string) bool
	OpenMemory        func(node protocol.NodeID, filter viewapi.MemoryFilter) bool
	Invalidate        func()
	// ObserveInspector subscribes a retained inspector binding to host
	// projections, including snapshots read through Services.
	ObserveInspector func()
}

// SidebarBadge lets a product module decorate a Bot or Group row in the sidebar.
type SidebarBadge struct {
	WaitingCount int
	Running      bool
	Failed       bool
	Trailing     func(*ui.Context)
}

// SidebarItemDecorator returns optional status badges for a sidebar contact row.
type SidebarItemDecorator func(c *ui.Context, contact ContactView) SidebarBadge

// CreateMenuItem describes one item contributed to the sidebar "+" menu.
type CreateMenuItem struct {
	Label   string
	Icon    *ui.SVG
	OnClick func(SlotContext)
}

// CreateMenuContributor appends items to the sidebar "+" menu.
type CreateMenuContributor func(c *ui.Context, ctx SlotContext) []CreateMenuItem

// HeaderActionContributor renders additional actions in the conversation header.
type HeaderActionContributor func(c *ui.Context, ctx SlotContext)

// AboveChatContributor renders content directly above the embedded conversation.
type AboveChatContributor func(c *ui.Context, ctx SlotContext)

type aboveChatSlot struct {
	key    func(SlotContext) string
	render AboveChatContributor
}

// InspectorSection contributes a disclosure to the contact overview.
// Tab is retained for compatibility. The overview no longer segments sections.
type InspectorSection struct {
	ID        string
	Title     string
	Tab       bool
	Order     int
	Empty     bool
	GroupOnly bool
	Badge     int
	Count     int
	// Equal nonempty keys retain the corresponding slot across updates.
	// Include all captured content and behavior. Empty keys refresh the
	// individual slot on every delivery. Reactive reads remain live.
	BodyKey, ActionsKey string
	Actions             func(c *ui.Context, closePopover func())
	Render              func(c *ui.Context, closePopover func())
}

// InspectorSectionContributor returns extra sections/tabs for the overview card.
type InspectorSectionContributor func(c *ui.Context, ctx SlotContext) []InspectorSection

// OverviewMeta lets a product module customize the overview trigger button
// (icon, active spinner, badge, attention tint) and empty-card copy.
type OverviewMeta struct {
	Icon       *ui.SVG
	Active     bool
	Badge      int
	Attention  bool
	EmptyLabel string
}

// OverviewMetaContributor returns optional overview trigger metadata for the active contact.
type OverviewMetaContributor func(c *ui.Context, ctx SlotContext) *OverviewMeta

// ProfileStat contributes one numeric figure to the Contact Profile dialog.
type ProfileStat struct {
	Key       string
	Label     string
	Value     string
	Attention bool
}

// ProfileStatContributor returns extra stats for the Contact Profile dialog.
type ProfileStatContributor func(c *ui.Context, ctx SlotContext) []ProfileStat

// PromptStarterContributor supplies starter prompt capsules for an empty chat.
type PromptStarterContributor func(c *ui.Context, contact ContactView) []viewapi.ConversationPrompt

// DeepLinkHandler handles additional custom deep links routed to the Bot page.
type DeepLinkHandler func(ctx SlotContext, rawURL string) bool

// Option configures the Harness Bot Desktop module.
type Option func(*config)

type config struct {
	namespace             string
	projectMentions       bool
	inspectorChannels     bool
	openInspectorOnSelect bool
	sidebarEmbed          bool
	sidebarSection        bool
	welcomeTargets        *bool
	sidebarLimit          int
	sidebarDecorators     []SidebarItemDecorator
	createMenuItems       []CreateMenuContributor
	headerActions         []HeaderActionContributor
	aboveChatSlots        []aboveChatSlot
	inspectorSections     []InspectorSectionContributor
	overviewMeta          []OverviewMetaContributor
	profileStats          []ProfileStatContributor
	promptStarters        []PromptStarterContributor
	deepLinkHandlers      []DeepLinkHandler
}

func defaultConfig() config {
	return config{
		namespace: bot.DefaultAssociationNamespace,
	}
}

// WithAssociationNamespace overrides the native discussion namespace matched by
// the Bot workspace (default: "sailry-bot").
func WithAssociationNamespace(ns string) Option {
	return func(c *config) {
		if trimmed := strings.TrimSpace(ns); trimmed != "" {
			c.namespace = trimmed
		}
	}
}

// WithProjectMentions enables @project mentions in Bot and Group composers
// (disabled by default so Sailry Work has zero Projects UI).
func WithProjectMentions(enabled bool) Option {
	return func(c *config) {
		c.projectMentions = enabled
	}
}

// WithSidebarEmbed embeds the Bots & Groups list into the shared conversation
// sidebar and enables welcome targets by default. The standalone page
// remains accessible in windows without the shared sidebar.
func WithSidebarEmbed(limit int) Option {
	return func(c *config) {
		c.sidebarEmbed = true
		WithSidebarSection(limit)(c)
	}
}

// WithWelcomeTargets independently controls whether contacts appear in the
// new-session destination picker. It overrides the default of WithSidebarEmbed.
func WithWelcomeTargets(enabled bool) Option {
	return func(c *config) { c.welcomeTargets = &enabled }
}

// WithSidebarSection contributes a collapsible contact list without hiding
// the standalone page or enabling welcome targets. Zero shows all contacts,
// and a negative limit uses the default of five.
func WithSidebarSection(limit int) Option {
	return func(c *config) {
		c.sidebarSection = true
		if limit < 0 {
			limit = 5
		}
		c.sidebarLimit = limit
	}
}

// WithSidebarItemDecorator registers a decorator for Bot/Group sidebar rows.
func WithSidebarItemDecorator(fn SidebarItemDecorator) Option {
	return func(c *config) {
		if fn != nil {
			c.sidebarDecorators = append(c.sidebarDecorators, fn)
		}
	}
}

// WithCreateMenuItems registers additional items in the sidebar "+" menu.
func WithCreateMenuItems(fn CreateMenuContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.createMenuItems = append(c.createMenuItems, fn)
		}
	}
}

// WithHeaderActions registers additional header actions beside the active chat.
func WithHeaderActions(fn HeaderActionContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.headerActions = append(c.headerActions, fn)
		}
	}
}

// WithAboveChatSlot registers a slot rendered above the embedded conversation.
func WithAboveChatSlot(fn AboveChatContributor) Option {
	return WithAboveChatSlotOn(nil, fn)
}

// WithAboveChatSlotOn keeps a slot mounted across equal nonempty keys.
// The key must cover every captured value and action owner. Reactive reads
// in the contributor remain live. A nil key or empty result always refreshes.
func WithAboveChatSlotOn(key func(SlotContext) string, fn AboveChatContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.aboveChatSlots = append(c.aboveChatSlots, aboveChatSlot{key: key, render: fn})
		}
	}
}

// WithInspectorChannels includes external channel management in the contact inspector.
func WithInspectorChannels(enabled bool) Option {
	return func(cfg *config) { cfg.inspectorChannels = enabled }
}

// WithOpenInspectorOnSelect reveals the contact overview on explicit sidebar selection.
func WithOpenInspectorOnSelect(enabled bool) Option {
	return func(cfg *config) { cfg.openInspectorOnSelect = enabled }
}

// WithInspectorSections registers additional sections in the contact inspector.
func WithInspectorSections(fn InspectorSectionContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.inspectorSections = append(c.inspectorSections, fn)
		}
	}
}

// WithOverviewMeta registers a contributor for the overview button metadata
// (icon, active state, badge count, attention tone, and empty-card copy).
func WithOverviewMeta(fn OverviewMetaContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.overviewMeta = append(c.overviewMeta, fn)
		}
	}
}

// WithProfileStats registers extra stat cards in the Contact Profile modal.
func WithProfileStats(fn ProfileStatContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.profileStats = append(c.profileStats, fn)
		}
	}
}

// WithPromptStarters registers a starter-prompt contributor for empty chats.
func WithPromptStarters(fn PromptStarterContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.promptStarters = append(c.promptStarters, fn)
		}
	}
}

// WithDeepLinkHandler registers a deep-link handler invoked when custom links
// target the Bot workspace.
func WithDeepLinkHandler(fn DeepLinkHandler) Option {
	return func(c *config) {
		if fn != nil {
			c.deepLinkHandlers = append(c.deepLinkHandlers, fn)
		}
	}
}
