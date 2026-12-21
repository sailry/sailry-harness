package desktop

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	pluginCatalog = iota
	skillCatalog
	themeCatalog
	botCatalog
)

func bindCatalog(app *shell.App, visible func() bool) func() {
	var catalog *catalogController
	return func() {
		if catalog == nil {
			model := app.Settings.Model
			if actions := model.PackageActions; actions != nil && actions.Catalog != nil {
				catalog = &catalogController{model: model, visible: visible, service: actions.Catalog}
				catalog.bind(actions)
			} else {
				return
			}
		}
		if catalog.images != nil {
			catalog.images.beginFrame()
		}
		catalog.sync(false)
	}
}

type catalogQuery struct {
	kind     int
	sourceID string
	text     string
}

type catalogController struct {
	model   *settings.Model
	visible func() bool
	service *settings.PackageCatalogService
	owner   *settings.PackageCatalogNode

	query            catalogQuery
	searched         bool
	sourcesLoaded    bool
	sourcesLoading   bool
	sourcesAttempted bool
	sourcesForce     bool
	cancel           context.CancelFunc
	pluginNext       uint32
	skillPage        protocol.PluginSkillcatalogPage
	projection       uint64
	locale           string
	images           *marketImages
}

func (c *catalogController) bind(actions *settings.PackageActions) {
	actions.Image = c.image
	actions.CachedImage = c.cachedImage
	actions.ThemeImage = c.themeImage
	actions.RetryMarket = func() {
		if c.visible() {
			c.sync(true)
		}
	}
	actions.MoreMarket = c.more
	actions.MarketPlugin = func(id string) {
		if c.visible() && c.owner != nil && c.owner == c.service.Node() {
			c.owner.InstallPlugin(id)
		}
	}
	actions.MarketSkill = func(id string) {
		if c.visible() && c.owner != nil && c.owner == c.service.Node() {
			c.owner.InstallSkill(id)
		}
	}
	actions.InstallSkillToBot = func(skillID, roleID string) {
		if c.visible() && c.owner != nil && c.owner == c.service.Node() && c.owner.InstallSkillToBot != nil {
			c.owner.InstallSkillToBot(skillID, roleID)
		}
	}
	actions.Theme = func(id string) {
		if c.visible() {
			sourceID := c.model.ActiveSourceID(protocol.MarketKindThemes, c.activeLocale())
			c.service.InstallTheme(sourceID, id)
		}
	}
	actions.MarketBot = func(id string, duplicate bool) {
		if c.visible() && c.owner != nil && c.owner == c.service.Node() && c.owner.InstallBot != nil {
			c.owner.InstallBot(id, duplicate)
		}
	}
}

func marketKindForTab(tab int) protocol.MarketKind {
	switch tab {
	case skillCatalog:
		return protocol.MarketKindSkills
	case themeCatalog:
		return protocol.MarketKindThemes
	case botCatalog:
		return protocol.MarketKindBots
	default:
		return protocol.MarketKindPlugins
	}
}

func (c *catalogController) activeLocale() string {
	if c.owner != nil && c.owner.Locale != nil {
		if locale := c.owner.Locale(); locale != "" {
			return locale
		}
	}
	if c.service != nil && c.service.Locale != nil {
		return c.service.Locale()
	}
	return ""
}

func (c *catalogController) currentQuery() catalogQuery {
	m := c.model
	kind := marketKindForTab(m.MarketKind)
	sourceID := m.ActiveSourceID(kind, c.activeLocale())
	text := m.MarketQuery
	if m.MarketKind == botCatalog {
		text = ""
	}
	return catalogQuery{kind: m.MarketKind, sourceID: sourceID, text: text}
}

func (c *catalogController) syncThemeSources() {
	if c.service == nil || c.service.ThemeSources == nil {
		return
	}
	themeSources := c.service.ThemeSources()
	if c.model.MarketSources == nil {
		c.model.MarketSources = map[protocol.MarketKind][]protocol.MarketSourceDescriptor{}
	}
	c.model.MarketSources[protocol.MarketKindThemes] = themeSources
}

func (c *catalogController) loadSources() {
	c.syncThemeSources()
	if c.sourcesLoaded || c.sourcesLoading || c.sourcesAttempted || c.owner == nil || c.owner.ListMarketSources == nil {
		return
	}
	c.sourcesLoading = true
	owner := c.owner
	if !owner.Run(func() {
		listed, err := owner.ListMarketSources(owner.Context)
		c.service.Enqueue(func(*ui.Context) {
			if c.owner != owner {
				return
			}
			c.sourcesLoading = false
			if err != nil {
				c.sourcesAttempted = true
			} else {
				c.sourcesLoaded = true
				grouped := make(map[protocol.MarketKind][]protocol.MarketSourceDescriptor, 4)
				for _, src := range listed.Sources {
					grouped[src.Kind] = append(grouped[src.Kind], src)
				}
				if c.service.ThemeSources != nil {
					grouped[protocol.MarketKindThemes] = c.service.ThemeSources()
				}
				c.model.MarketSources = grouped
			}
			force := c.sourcesForce
			c.sourcesForce = false
			if c.visible() {
				c.syncWith(force, false)
			}
		})
	}) {
		c.sourcesLoading = false
	}
}

func (c *catalogController) stop() {
	if c.cancel == nil {
		return
	}
	c.cancel()
	c.cancel = nil
	c.model.MarketPaging = false
	c.model.SetBusy(settings.BusyMarket, false)
}

func (c *catalogController) sync(force bool) {
	c.syncWith(force, true)
}

func (c *catalogController) syncWith(force, retrySources bool) {
	m := c.model
	if owner := c.service.Node(); c.owner != owner {
		c.stop()
		c.owner, c.searched = owner, false
		c.sourcesLoaded, c.sourcesLoading, c.sourcesAttempted, c.sourcesForce = false, false, false, false
		m.MarketSources = nil
		m.MarketPlugins, m.MarketSkills, m.MarketBots = nil, nil, nil
		m.MarketPagingFailed = false
		c.pruneImages(nil)
	}
	if retrySources && force && !c.sourcesLoaded {
		c.sourcesAttempted = false
	}
	if c.visible() {
		c.syncThemeSources()
		if c.owner != nil && !c.sourcesLoaded && !c.sourcesAttempted {
			c.loadSources()
		}
	}
	if !c.visible() {
		m.LinkedPlugin = ""
		if c.cancel != nil && !m.MarketPaging {
			c.searched, m.MarketLoad.Loading = false, false
		}
		c.stop()
		if c.images != nil && len(c.images.entries) > 0 {
			c.pruneImages(nil)
			c.images.closeIdle()
		}
		return
	}
	query := c.currentQuery()
	if m.LinkedPlugin != "" && (m.ManagedNode != "" || query.kind != pluginCatalog || query.text != m.LinkedPlugin || query.sourceID != string(protocol.PluginCatalogSourceOfficial)) {
		m.LinkedPlugin = ""
	}
	if query.kind == themeCatalog {
		c.stop()
		c.searched = false
		m.MarketMore, m.MarketFailed, m.MarketPagingFailed = false, false, false
		m.Themes, m.MarketLoad.Loading, m.MarketLoad.Loaded = c.service.ThemeCatalog(query.sourceID, force)
		keep := make(map[marketImageKey]bool, len(m.Themes)*2)
		for _, t := range m.Themes {
			src := t.SourceID
			if src == "" {
				src = query.sourceID
			}
			if t.LightPreviewURL != "" {
				keep[marketImageKey{address: t.LightPreviewURL, sourceID: src, isTheme: true}] = true
			}
			if t.DarkPreviewURL != "" {
				keep[marketImageKey{address: t.DarkPreviewURL, sourceID: src, isTheme: true}] = true
			}
		}
		if force && c.images != nil {
			c.images.clearFailed()
		}
		c.pruneImages(keep)
		return
	}
	if c.owner == nil {
		m.MarketLoad.Loading, m.MarketLoad.Loaded = false, true
		m.MarketMore, m.MarketFailed = false, false
		return
	}
	if !c.sourcesLoaded && !c.sourcesAttempted && c.owner.ListMarketSources != nil {
		c.loadSources()
		if c.sourcesLoading {
			c.sourcesForce = c.sourcesForce || force
			m.MarketLoad.Loading = true
			return
		}
	}
	sameQuery := c.searched && query == c.query
	if sameQuery && !force {
		m.MarketLoad.Loading = false
		locale, revision := c.owner.Locale(), c.owner.Revision()
		if query.kind == skillCatalog && locale != c.locale {
			c.publishSkills()
		} else if locale != c.locale || revision != c.projection {
			c.projectRows()
		}
		return
	}
	c.stop()
	if !sameQuery {
		c.skillPage = protocol.PluginSkillcatalogPage{}
		c.pluginNext = 0
		m.MarketPlugins, m.MarketSkills, m.MarketBots = nil, nil, nil
		c.pruneImages(nil)
	}
	c.query, c.searched = query, true
	m.MarketLoad.Loading, m.MarketLoad.Loaded = true, false
	m.MarketMore, m.MarketFailed, m.MarketPagingFailed = false, false, false
	switch query.kind {
	case skillCatalog:
		c.searchSkills(force)
	case botCatalog:
		c.readBots(force)
	default:
		c.searchPlugins(1, force)
	}
}

func (c *catalogController) more() {
	if !c.visible() || c.owner == nil || c.owner != c.service.Node() || !c.searched || c.cancel != nil || c.currentQuery() != c.query {
		return
	}
	switch c.query.kind {
	case pluginCatalog:
		if c.pluginNext != 0 {
			c.searchPlugins(c.pluginNext, false)
		}
	case skillCatalog:
		if next := c.nextSkillPage(); next != 0 {
			c.readSkillPage(next, true, false)
		}
	}
}

func (c *catalogController) start(paging bool) context.Context {
	ctx, cancel := context.WithCancel(c.owner.Context)
	c.cancel = cancel
	c.model.MarketPaging, c.model.MarketPagingFailed = paging, false
	c.model.SetBusy(settings.BusyMarket, true)
	return ctx
}

func (c *catalogController) current(ctx context.Context, owner *settings.PackageCatalogNode, query catalogQuery) bool {
	return ctx.Err() == nil && c.visible() && c.service.Node() == owner && c.currentQuery() == query
}

func (c *catalogController) projectRows() {
	c.projection, c.locale = c.owner.Revision(), c.owner.Locale()
	switch c.query.kind {
	case skillCatalog:
		c.owner.ProjectSkills(c.model.MarketSkills)
	case botCatalog:
		if c.owner.ProjectBots != nil {
			c.owner.ProjectBots(c.model.MarketBots)
		}
	default:
		c.owner.ProjectPlugins(c.model.MarketPlugins)
	}
}

func (c *catalogController) readBots(force bool) {
	if c.owner.ReadBots == nil {
		c.model.MarketLoad.Loading, c.model.MarketLoad.Loaded = false, true
		return
	}
	ctx := c.start(false)
	query, owner := c.query, c.owner
	if !owner.Run(func() {
		var listing protocol.BotCatalogListing
		var err error
		if owner.ReadBotsBySource != nil && query.sourceID != "" {
			listing, err = owner.ReadBotsBySource(ctx, query.sourceID, force)
		} else {
			listing, err = owner.ReadBots(ctx, force)
		}
		c.service.Enqueue(func(view *ui.Context) {
			if !c.current(ctx, owner, query) {
				return
			}
			c.stop()
			m := c.model
			m.MarketLoad.Loading, m.MarketLoad.Loaded = false, true
			m.MarketMore = false
			m.MarketFailed = err != nil
			if err != nil {
				kit.Error(view, i18n.T(view, "market_bots"), err.Error())
				return
			}
			if len(listing.Categories) > 0 {
				for i := range listing.Bots {
					if len(listing.Bots[i].CategoryLabels) == 0 {
						if labels := listing.Categories[listing.Bots[i].Category]; len(labels) > 0 {
							listing.Bots[i].CategoryLabels = labels
						}
					}
				}
			}
			if owner.RememberBots != nil {
				owner.RememberBots(listing.Bots)
			}
			rows := make([]viewmodel.MarketBot, 0, len(listing.Bots))
			for _, entry := range listing.Bots {
				rows = append(rows, viewmodel.MarketBot{ID: entry.ID})
			}
			m.MarketBots = rows
			c.projectRows()
		})
	}) {
		c.stop()
		c.searched = false
		c.model.MarketLoad.Loading = false
	}
}

func pluginLegacySource(sourceID string) protocol.PluginCatalogSource {
	if sourceID == string(protocol.PluginCatalogSourceThirdParty) {
		return protocol.PluginCatalogSourceThirdParty
	}
	return protocol.PluginCatalogSourceOfficial
}

func (c *catalogController) searchPlugins(number uint32, force bool) {
	paging := number > 1
	ctx := c.start(paging)
	query, owner := c.query, c.owner
	source := pluginLegacySource(query.sourceID)
	if !owner.Run(func() {
		page, err := owner.SearchPlugins(ctx, protocol.CommandSearchPluginCatalogPayload{Source: source, SourceID: query.sourceID, Query: query.text, Page: number, Force: force})
		c.service.Enqueue(func(view *ui.Context) {
			if !c.current(ctx, owner, query) {
				return
			}
			c.stop()
			m := c.model
			failed := err != nil || page.Unavailable
			if paging {
				m.MarketPagingFailed = failed
			} else {
				m.MarketLoad.Loading, m.MarketLoad.Loaded = false, true
				m.MarketFailed = failed
			}
			if err != nil {
				kit.Error(view, i18n.T(view, "market_plugins"), err.Error())
			} else if page.Unavailable {
				kit.Fail(view, kit.Failed, "unavailable", nil)
			}
			if failed && (paging || len(page.Entries) == 0) {
				return
			}
			c.pluginNext = 0
			if !failed && number < page.Pages {
				c.pluginNext = number + 1
			}
			m.MarketMore = c.pluginNext != 0
			if !paging {
				m.MarketPlugins = nil
			}
			seen := make(map[string]bool, len(m.MarketPlugins)+len(page.Entries))
			for _, row := range m.MarketPlugins {
				seen[row.ID] = true
			}
			var entries []protocol.PluginCatalogEntry
			for _, entry := range page.Entries {
				if seen[entry.ID] {
					continue
				}
				seen[entry.ID] = true
				entries = append(entries, entry)
				m.MarketPlugins = append(m.MarketPlugins, viewmodel.Package{ID: entry.ID})
			}
			owner.RememberPlugins(source, query.sourceID, entries)
			c.projectRows()
		})
	}) {
		c.stop()
		c.searched = false
		c.model.MarketLoad.Loading = false
	}
}
