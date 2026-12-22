// Package bot exposes Harness's native Desktop Bot & Group workspace page
// and its UI extension slots for product assemblies such as Sailry Work and
// Sailry Code.
package bot

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	botdesktop "github.com/sailry/sailry-harness/modules/bot/desktop"
)

// PageID is the stable navigation ID for the Harness Bot & Group workspace ("page:bot").
const PageID shell.Page = botdesktop.PageID

// Public UI slot and view types re-exported for product modules.
type (
	MemberView                  = botdesktop.MemberView
	ContactView                 = botdesktop.ContactView
	SlotContext                 = botdesktop.SlotContext
	SidebarBadge                = botdesktop.SidebarBadge
	SidebarItemDecorator        = botdesktop.SidebarItemDecorator
	CreateMenuItem              = botdesktop.CreateMenuItem
	CreateMenuContributor       = botdesktop.CreateMenuContributor
	HeaderActionContributor     = botdesktop.HeaderActionContributor
	AboveChatContributor        = botdesktop.AboveChatContributor
	InspectorSection            = botdesktop.InspectorSection
	InspectorSectionContributor = botdesktop.InspectorSectionContributor
	OverviewMeta                = botdesktop.OverviewMeta
	OverviewMetaContributor     = botdesktop.OverviewMetaContributor
	ProfileStat                 = botdesktop.ProfileStat
	ProfileStatContributor      = botdesktop.ProfileStatContributor
	PromptStarterContributor    = botdesktop.PromptStarterContributor
	DeepLinkHandler             = botdesktop.DeepLinkHandler
	Option                      = botdesktop.Option
)

// Register returns a desktop.Module that installs the native Bot & Group
// workspace page, its embedded locales, and the sailry-bot:// deep-link scheme.
func Register(opts ...Option) shell.Module {
	return botdesktop.Register(opts...)
}

// Option constructors.
var (
	WithAssociationNamespace  = botdesktop.WithAssociationNamespace
	WithProjectMentions       = botdesktop.WithProjectMentions
	WithSidebarEmbed          = botdesktop.WithSidebarEmbed
	WithSidebarSection        = botdesktop.WithSidebarSection
	WithWelcomeTargets        = botdesktop.WithWelcomeTargets
	WithSidebarItemDecorator  = botdesktop.WithSidebarItemDecorator
	WithCreateMenuItems       = botdesktop.WithCreateMenuItems
	WithHeaderActions         = botdesktop.WithHeaderActions
	WithAboveChatSlot         = botdesktop.WithAboveChatSlot
	WithAboveChatSlotOn       = botdesktop.WithAboveChatSlotOn
	WithInspectorSections     = botdesktop.WithInspectorSections
	WithInspectorChannels     = botdesktop.WithInspectorChannels
	WithOpenInspectorOnSelect = botdesktop.WithOpenInspectorOnSelect
	WithOverviewMeta          = botdesktop.WithOverviewMeta
	WithProfileStats          = botdesktop.WithProfileStats
	WithPromptStarters        = botdesktop.WithPromptStarters
	WithDeepLinkHandler       = botdesktop.WithDeepLinkHandler
)
