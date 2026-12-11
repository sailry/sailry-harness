package live

import (
	"context"
	"errors"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) newPackageCatalogService(nodeFn func() *settings.PackageCatalogNode) *settings.PackageCatalogService {
	var themeSources func() []protocol.MarketSourceDescriptor
	if r.App != nil && r.App.ThemeSources != nil {
		themeSources = r.App.ThemeSources.Descriptors
	}
	return &settings.PackageCatalogService{
		Node: nodeFn, ThemeCatalog: r.themeCatalogView, ThemeSources: themeSources, ThemeHeaders: r.themeSourceHeaders, InstallTheme: r.installMarketTheme,
		Locale: r.packageLocale, Context: r.ctx, Run: r.async, Enqueue: r.enqueue,
	}
}

func (r *Runtime) packageCatalogService() *settings.PackageCatalogService {
	return r.newPackageCatalogService(r.selectedPackageCatalog)
}

func (r *Runtime) packageCatalogServiceFor(owner *Runtime) *settings.PackageCatalogService {
	return r.newPackageCatalogService(func() *settings.PackageCatalogNode {
		if owner == nil {
			return nil
		}
		return owner.catalogNodeFor()
	})
}

func (r *Runtime) selectedPackageCatalog() *settings.PackageCatalogNode {
	owner := r.packageOwner()
	if owner == nil {
		return nil
	}
	return owner.catalogNodeFor()
}

func (r *Runtime) catalogNodeFor() *settings.PackageCatalogNode {
	if r == nil || r.packages == nil {
		return nil
	}
	state := r.packages
	if state.catalogNode == nil {
		state.catalogNode = &settings.PackageCatalogNode{
			Context: r.ctx, Run: r.async, Revision: func() uint64 { return state.catalogProjection + r.controller.Revision() },
			Locale: r.packageLocale, Roles: r.marketRoles, ListMarketSources: r.listMarketSources, SearchPlugins: r.searchPluginCatalog, SearchSkills: r.searchSkillCatalog, ReadBots: r.readBotCatalog, ReadBotsBySource: r.readBotCatalogBySource,
			RememberPlugins: r.rememberCatalogPlugins, RememberSkills: r.rememberCatalogSkills, RememberBots: r.rememberCatalogBots,
			ProjectPlugins: r.projectCatalogPlugins, ProjectSkills: r.projectCatalogSkills, ProjectBots: r.projectCatalogBots,
			InstallPlugin: r.installMarketPlugin, InstallSkill: r.installMarketSkill, InstallSkillToBot: r.installMarketSkillToBot, InstallBot: r.installMarketBot,
		}
	}
	return state.catalogNode
}

func (r *Runtime) marketRoles() []viewmodel.Role {
	roles := r.snapshot().Roles
	if len(roles) == 0 {
		return nil
	}
	out := make([]viewmodel.Role, 0, len(roles))
	for _, role := range roles {
		out = append(out, roleView(role))
	}
	return out
}

func (r *Runtime) listMarketSources(ctx context.Context) (protocol.MarketSources, error) {
	out, err := r.controller.Do(ctx, protocol.Command{Kind: "list_market_sources"})
	value, valid := detail[protocol.MarketSources](out.Data)
	if err == nil && (!valid || out.Kind != "market_sources") {
		err = errors.New("unexpected market sources response")
	}
	return value, err
}

func (r *Runtime) readBotCatalogBySource(ctx context.Context, sourceID string, force bool) (protocol.BotCatalogListing, error) {
	out, err := r.controller.Do(ctx, protocol.Command{Kind: "read_bot_catalog", Data: protocol.ReadBotCatalog{SourceID: sourceID, Force: force}})
	listing, valid := detail[protocol.BotCatalogListing](out.Data)
	if err == nil && (!valid || out.Kind != "bot_catalog") {
		err = errors.New("unexpected bot catalog response")
	}
	return listing, err
}

func (r *Runtime) searchPluginCatalog(ctx context.Context, query protocol.CommandSearchPluginCatalogPayload) (protocol.PluginCatalogPage, error) {
	out, err := r.controller.Do(ctx, protocol.Command{Kind: "search_plugin_catalog", Data: query})
	page, valid := detail[protocol.PluginCatalogPage](out.Data)
	if err == nil && (!valid || out.Kind != "plugin_catalog" || page.Page != query.Page) {
		err = errors.New("unexpected plugin catalog response")
	}
	return page, err
}

func (r *Runtime) searchSkillCatalog(ctx context.Context, query protocol.CommandSearchSkillCatalogPayload) (protocol.PluginSkillcatalogPage, error) {
	out, err := r.controller.Do(ctx, protocol.Command{Kind: "search_skill_catalog", Data: query})
	page, valid := detail[protocol.PluginSkillcatalogPage](out.Data)
	if err == nil && (!valid || out.Kind != "skill_catalog" || page.Page != query.Page || page.Next != nil && *page.Next <= query.Page) {
		err = errors.New("unexpected skill catalog response")
	}
	return page, err
}

func (r *Runtime) rememberCatalogPlugins(source protocol.PluginCatalogSource, sourceID string, entries []protocol.PluginCatalogEntry) {
	state := r.packages
	sourceID = strings.TrimSpace(sourceID)
	for _, entry := range entries {
		state.catalogRevisions[entry.ID]++
		if state.catalogSources[entry.ID] != source || state.catalogSourceIDs[entry.ID] != sourceID || stringValue(state.catalog[entry.ID].Version) != stringValue(entry.Version) {
			delete(state.catalogInfos, entry.ID)
		}
		state.catalog[entry.ID], state.catalogSources[entry.ID], state.catalogSourceIDs[entry.ID] = entry, source, sourceID
	}
	if len(entries) > 0 {
		r.projectPackages()
	}
}

func (r *Runtime) rememberCatalogSkills(entries []protocol.PluginSkillcatalogEntry) {
	for _, entry := range entries {
		r.packages.skillCatalog[entry.ID] = entry
	}
}

func (r *Runtime) projectCatalogPlugins(rows []viewmodel.Package) {
	var entries []protocol.PluginCatalogEntry
	for _, row := range rows {
		if entry, known := r.packages.catalog[row.ID]; known {
			entries = append(entries, entry)
		}
	}
	r.readInstalledCatalogCandidates(entries)
	r.projectCatalogPluginRows(rows)
	var names []string
	for _, row := range rows {
		if row.Installed {
			names = append(names, row.InstallName)
		}
	}
	r.readPackageUpdates(names)
}

func (r *Runtime) projectCatalogSkills(rows []viewmodel.Skill) {
	var names []string
	for i := range rows {
		row := &rows[i]
		entry, known := r.packages.skillCatalog[row.ID]
		if !known {
			continue
		}
		name, info, installed := r.installedCatalogSkill(entry)
		row.Installed, row.Update, row.Content = installed, false, r.packages.documents[row.ID]
		if report, exists := r.packages.updates[name]; installed && exists {
			row.Update = !info.Summary.Pinned && samePackageVersion(info.Summary, report.Current) && packageUpdateAvailable(report)
		}
		if installed && info.Skill != nil {
			names = append(names, name)
		}
	}
	r.readPackageUpdates(names)
}
