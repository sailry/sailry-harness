package settings

import (
	"context"
	"net/http"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// SkillLegacySource maps a unified market source ID to the legacy skill catalog
// enum expected by older Node commands.
func SkillLegacySource(sourceID string) protocol.PluginSkillcatalogSource {
	switch sourceID {
	case "skillhub":
		return protocol.PluginSkillcatalogSourceSkillhub
	case "skills_sh":
		return protocol.PluginSkillcatalogSourceSkillsSh
	default:
		return protocol.PluginSkillcatalogSourceOfficial
	}
}

// IsPluginOwnedMarketSkill reports whether an external skill catalog entry
// belongs to a plugin package or the official plugin repository.
func IsPluginOwnedMarketSkill(entry protocol.PluginSkillcatalogEntry, officialRepo string) bool {
	repository := strings.TrimPrefix(officialRepo, "https://github.com/")
	return entry.Package != nil || entry.Bundled || (repository != "" && strings.EqualFold(entry.Origin, repository))
}

// PackageCatalogService exposes shared package operations to the optional page.
// Node returns a stable scope for the selected package target, or nil.
type PackageCatalogService struct {
	Node         func() *PackageCatalogNode
	ThemeCatalog func(sourceID string, refresh bool) (rows []viewmodel.MarketTheme, loading, loaded bool)
	ThemeSources func() []protocol.MarketSourceDescriptor
	ThemeHeaders func(sourceID, targetURL string, ctx context.Context) (http.Header, error)
	InstallTheme func(sourceID, id string)
	Locale       func() string
	Context      context.Context
	Run          func(func()) bool
	Enqueue      func(func(*ui.Context))
}

type PackageCatalogNode struct {
	Context           context.Context
	Run               func(func()) bool
	ListMarketSources func(context.Context) (protocol.MarketSources, error)
	SearchPlugins     func(context.Context, protocol.CommandSearchPluginCatalogPayload) (protocol.PluginCatalogPage, error)
	SearchSkills      func(context.Context, protocol.CommandSearchSkillCatalogPayload) (protocol.PluginSkillcatalogPage, error)
	ReadBots          func(context.Context, bool) (protocol.BotCatalogListing, error)
	ReadBotsBySource  func(context.Context, string, bool) (protocol.BotCatalogListing, error)
	RememberPlugins   func(protocol.PluginCatalogSource, string, []protocol.PluginCatalogEntry)
	RememberSkills    func([]protocol.PluginSkillcatalogEntry)
	RememberBots      func([]protocol.BotCatalogEntry)
	ProjectPlugins    func([]viewmodel.Package)
	ProjectSkills     func([]viewmodel.Skill)
	ProjectBots       func([]viewmodel.MarketBot)
	Revision          func() uint64
	Locale            func() string
	Roles             func() []viewmodel.Role
	InstallPlugin     func(string)
	InstallSkill      func(string)
	InstallSkillToBot func(skillID, roleID string)
	InstallBot        func(id string, duplicate bool)
}

// MarketCatalog is the search and result state shared with the scoped package service.
type MarketCatalog struct {
	MarketKind  int // 0 plugins, 1 skills, 2 themes, 3 bots
	MarketQuery string
	// LinkedPlugin is a one-shot request to review an exact official match
	// on the local Node. It expires on navigation or a scope change.
	LinkedPlugin         string
	MarketSources        map[protocol.MarketKind][]protocol.MarketSourceDescriptor
	SelectedMarketSource map[protocol.MarketKind]string
	UserPickedSource     map[protocol.MarketKind]bool
	MarketPlugins        []viewmodel.Package
	MarketSkills         []viewmodel.Skill
	MarketBots           []viewmodel.MarketBot
	// The catalog shows a skeleton until its first page is ready. A failed
	// continuation leaves the existing cards in place until a retry.
	MarketLoad         preview.Fetch
	MarketMore         bool
	MarketPaging       bool
	MarketPagingFailed bool
	MarketFailed       bool
}

// DefaultMarketSourcesForKind returns built-in default descriptors for kind.
func DefaultMarketSourcesForKind(kind protocol.MarketKind) []protocol.MarketSourceDescriptor {
	switch kind {
	case protocol.MarketKindPlugins:
		return []protocol.MarketSourceDescriptor{{
			ID: "official", Kind: protocol.MarketKindPlugins, Label: "Official",
			LabelLocales: map[string]string{"zh-CN": "官方", "zh-TW": "官方"}, DefaultLocales: []string{"*"}, Priority: 10, BuiltIn: true, Origin: "official",
		}}
	case protocol.MarketKindSkills:
		return []protocol.MarketSourceDescriptor{
			{ID: "skillhub", Kind: protocol.MarketKindSkills, Label: "SkillHub", DefaultLocales: []string{"zh"}, Priority: 10, BuiltIn: true, Origin: "official"},
			{ID: "skills_sh", Kind: protocol.MarketKindSkills, Label: "skills.sh", DefaultLocales: []string{"*"}, Priority: 20, BuiltIn: true, Origin: "official"},
		}
	case protocol.MarketKindThemes:
		return []protocol.MarketSourceDescriptor{{
			ID: "official", Kind: protocol.MarketKindThemes, Label: "Official",
			LabelLocales: map[string]string{"zh-CN": "官方", "zh-TW": "官方"}, DefaultLocales: []string{"*"}, Priority: 10, BuiltIn: true, Origin: "official",
		}}
	case protocol.MarketKindBots:
		return []protocol.MarketSourceDescriptor{{
			ID: "official", Kind: protocol.MarketKindBots, Label: "Official",
			LabelLocales: map[string]string{"zh-CN": "官方", "zh-TW": "官方"}, DefaultLocales: []string{"*"}, Priority: 10, BuiltIn: true, Origin: "official",
		}}
	default:
		return nil
	}
}

// SourcesForKind returns configured sources for kind, falling back to built-in defaults.
func (c *MarketCatalog) SourcesForKind(kind protocol.MarketKind) []protocol.MarketSourceDescriptor {
	if c != nil && c.MarketSources != nil {
		if list, ok := c.MarketSources[kind]; ok && len(list) > 0 {
			return list
		}
	}
	return DefaultMarketSourcesForKind(kind)
}

// ActiveSourceID returns the selected source ID for kind, using locale defaults
// when the user has not explicitly picked a source.
func (c *MarketCatalog) ActiveSourceID(kind protocol.MarketKind, locale string) string {
	sources := c.SourcesForKind(kind)
	if len(sources) == 0 {
		return ""
	}
	if c != nil && c.UserPickedSource != nil && c.UserPickedSource[kind] {
		if chosen := c.SelectedMarketSource[kind]; chosen != "" {
			for _, src := range sources {
				if src.ID == chosen {
					return chosen
				}
			}
		}
	}
	return protocol.DefaultMarketSourceID(sources, locale)
}

// SelectSource records a user-initiated source switch for kind.
func (c *MarketCatalog) SelectSource(kind protocol.MarketKind, id string) {
	if c == nil {
		return
	}
	if c.SelectedMarketSource == nil {
		c.SelectedMarketSource = make(map[protocol.MarketKind]string)
	}
	if c.UserPickedSource == nil {
		c.UserPickedSource = make(map[protocol.MarketKind]bool)
	}
	c.SelectedMarketSource[kind] = id
	c.UserPickedSource[kind] = true
}

// MarketScope binds the catalog and package operations to the selected Node.
// Themes use the local Desktop profile.
type MarketScope struct {
	*MarketCatalog
	Live     bool
	Node     string
	Offline  bool
	Packages []viewmodel.Package
	Skills   []viewmodel.Skill
	Themes   []viewmodel.MarketTheme
	Roles    []viewmodel.Role

	ShowDetails       func(DetailKind, string)
	CloseDetails      func()
	Busy              func(string) bool
	Retry             func()
	More              func()
	Plugin            func(string)
	Skill             func(string)
	InstallSkillToBot func(skillID, roleID string)
	Theme             func(string)
	Bot               func(id string, duplicate bool)
	Image             func(string) *ui.Bitmap
	CachedImage       func(string) *ui.Bitmap
	ThemeImage        func(string, string) *ui.Bitmap
}

// MarketScope projects the same selected Node and package services used by settings.
func (s *State) MarketScope() MarketScope {
	scope := MarketScope{
		MarketCatalog: &s.MarketCatalog,
		Live:          s.Live,
		Node:          s.managedNodeID(),
		Offline:       s.packageTargetOffline(),
		Packages:      s.Packages,
		Skills:        s.SkillList,
		Themes:        s.Themes,
		Roles:         s.Roles,
		ShowDetails:   s.ShowDetails,
		CloseDetails:  s.CloseDetails,
		Busy:          func(key string) bool { return s.Busy[key] },
	}
	if a := s.PackageActions; a != nil {
		scope.Retry, scope.More = a.RetryMarket, a.MoreMarket
		scope.Plugin, scope.Skill, scope.InstallSkillToBot, scope.Theme, scope.Bot = a.MarketPlugin, a.MarketSkill, a.InstallSkillToBot, a.Theme, a.MarketBot
		scope.Image, scope.CachedImage, scope.ThemeImage = a.Image, a.CachedImage, a.ThemeImage
		if len(scope.Roles) == 0 && a.Catalog != nil {
			if node := a.Catalog.Node(); node != nil && node.Roles != nil {
				scope.Roles = node.Roles()
			}
		}
	}
	return scope
}
