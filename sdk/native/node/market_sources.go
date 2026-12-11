package node

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type (
	MarketKind                = protocol.MarketKind
	MarketSourceDescriptor    = protocol.MarketSourceDescriptor
	MarketSourceSpec          = moduleapi.MarketSourceSpec
	MarketSourceRegistry      = moduleapi.MarketSourceRegistry
	MarketSourceHost          = moduleapi.MarketSourceHost
	BotCatalogListing         = protocol.BotCatalogListing
	BotCatalogEntry           = protocol.BotCatalogEntry
	BotCatalogLocale          = protocol.BotCatalogLocale
	RoleSkill                 = protocol.RoleSkill
	RoleSkillLocale           = protocol.RoleSkillLocale
	PluginCatalogPage         = protocol.PluginCatalogPage
	PluginCatalogEntry        = protocol.PluginCatalogEntry
	PluginCatalogVersion      = protocol.PluginCatalogVersion
	PluginCatalogReleaseNotes = protocol.PluginCatalogReleaseNotes
	PluginDesktopNavigation   = protocol.PluginDesktopNavigation
	PluginCompatibility       = protocol.PluginCompatibility
	PluginAction              = protocol.PluginAction
	PluginCategory            = protocol.PluginCategory
	PluginTint                = protocol.PluginTint
)

// DefaultPluginCatalogEntry returns an initialized PluginCatalogEntry with
// protocol-valid defaults.
func DefaultPluginCatalogEntry() PluginCatalogEntry {
	return protocol.DefaultPluginCatalogEntry()
}

const (
	MarketKindPlugins = protocol.MarketKindPlugins
	MarketKindSkills  = protocol.MarketKindSkills
	MarketKindThemes  = protocol.MarketKindThemes
	MarketKindBots    = protocol.MarketKindBots
)
