package live

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func packageReleaseNotes(notes *protocol.PluginCatalogReleaseNotes, locale string) string {
	if notes == nil {
		return ""
	}
	if translated := notes.Locales[i18n.Match(locale)]; translated != "" {
		return translated
	}
	return notes.Text
}

func applyPackageCatalog(row *viewmodel.Package, entry protocol.PluginCatalogEntry, locale string) {
	row.MarketVersion = stringValue(entry.Version)
	if len(entry.Versions) != 0 {
		setPackageVersions(row, packageVersions(entry.Versions, locale))
	}
	includeInstalledPackageVersion(row)
}

func setPackageVersions(row *viewmodel.Package, versions []viewmodel.PackageVersion) {
	current := slices.IndexFunc(row.Versions, func(version viewmodel.PackageVersion) bool { return version.Version == row.Version })
	if row.Installed && current >= 0 && !slices.ContainsFunc(versions, func(version viewmodel.PackageVersion) bool { return version.Version == row.Version }) {
		versions = append(versions, row.Versions[current])
	}
	row.Versions = versions
}

func packageCompatibility(value protocol.PluginCompatibility) (required, unsupported string) {
	switch value.Kind {
	case "requires_newer":
		if requirement, valid := detail[protocol.PluginCompatibilityRequiresNewerPayload](value.Data); valid {
			required = requirement.Required
		}
	case "unsupported":
		if failure, valid := detail[protocol.PluginCompatibilityUnsupportedPayload](value.Data); valid {
			unsupported = failure.Reason
		}
	}
	return required, unsupported
}

func packageVersions(versions []protocol.PluginCatalogVersion, locale string) []viewmodel.PackageVersion {
	var rows []viewmodel.PackageVersion
	for _, version := range versions {
		required, unsupported := packageCompatibility(version.Compatibility)
		rows = append(rows, viewmodel.PackageVersion{Version: version.Version, Notes: packageReleaseNotes(version.ReleaseNotes, locale),
			Compatible: version.Compatibility.Kind == "compatible", Requires: required, Unsupported: unsupported, Withdrawn: version.Withdrawn})
	}
	return rows
}

func includeInstalledPackageVersion(row *viewmodel.Package) {
	if row.Installed && row.Version != "" && !slices.ContainsFunc(row.Versions, func(version viewmodel.PackageVersion) bool { return version.Version == row.Version }) {
		row.Versions = append(row.Versions, viewmodel.PackageVersion{Version: row.Version, Notes: row.Notes, Requires: row.Requires, Unsupported: row.Unsupported, Compatible: row.Installable})
	}
}

func packageUpdateAvailable(report protocol.PluginUpdatesReport) bool {
	return report.Available != nil && report.Available.Kind == "package" && report.Blocked == nil && !report.Current.Pinned
}

func applyPackageUpdate(row *viewmodel.Package, info protocol.PluginInfo, report protocol.PluginUpdatesReport, locale string) {
	if info.Summary.Pinned || !samePackageVersion(info.Summary, report.Current) || !packageUpdateAvailable(report) {
		return
	}
	switch report.Available.Kind {
	case "package":
		if candidate, valid := detail[protocol.PluginInfo](report.Available.Data); valid {
			row.Latest = stringValue(candidate.Summary.Version)
			row.Notes = packageReleaseNotes(candidate.ReleaseNotes, locale)
			row.UpdateAvailable = true
			if candidate.Extension != nil {
				row.AddedPermissions = addedPermissions(info.Extension, candidate.Extension.Actions)
			}
			if len(candidate.Versions) != 0 {
				setPackageVersions(row, packageVersions(candidate.Versions, locale))
			}
			if row.Latest != "" && !slices.ContainsFunc(row.Versions, func(version viewmodel.PackageVersion) bool { return version.Version == row.Latest }) {
				required, unsupported := packageCompatibility(candidate.Summary.Compatibility)
				row.Versions = append([]viewmodel.PackageVersion{{Version: row.Latest, Notes: row.Notes, Compatible: candidate.Summary.Compatibility.Kind == "compatible", Requires: required, Unsupported: unsupported}}, row.Versions...)
			}
		}
	}
	includeInstalledPackageVersion(row)
}

func isCustomPluginSourceID(sourceID string) bool {
	id := strings.TrimSpace(sourceID)
	return id != "" && id != string(protocol.PluginCatalogSourceOfficial) && id != string(protocol.PluginCatalogSourceThirdParty)
}

func (r *Runtime) projectCatalogPluginRows(rows []viewmodel.Package) {
	for index := range rows {
		row := &rows[index]
		entry, known := r.packages.catalog[row.ID]
		if !known {
			continue
		}
		id, name := row.ID, row.ID
		source := r.packages.catalogSources[id]
		customSource := isCustomPluginSourceID(r.packages.catalogSourceIDs[id])
		*row = catalogPackageViewForSource(entry, r.packageLocale(), source, customSource)
		sourceLabel := row.Source
		info, inspected := r.packages.catalogInfos[id]
		if inspected && source == protocol.PluginCatalogSourceOfficial && !customSource {
			selection, err := officialPackageSelection(info)
			candidate := entry.CompatibleVersion
			if err != nil || candidate == nil || stringValue(info.Summary.Version) != candidate.Version || selection.Source.Commit != candidate.Commit {
				delete(r.packages.catalogInfos, id)
				inspected = false
			}
		}
		if inspected {
			name = info.Summary.Name
			*row = packageView(info, r.packageLocale())
		}
		if current, installed := r.packages.infos[name]; installed {
			*row = packageView(current, r.packageLocale())
		} else {
			row.Installed = false
		}
		row.ID, row.InstallName, row.Source = id, name, sourceLabel
		row.Host = r.packageHostLabel()
		applyPackageCatalog(row, entry, r.packageLocale())
		if current, installed := r.packages.infos[name]; installed {
			applyPackageUpdate(row, current, r.packages.updates[name], r.packageLocale())
		}
		if r.parent != nil && (desktopPlugin(info) || desktopPlugin(r.packages.infos[name])) {
			row.Host = localHostNameKey
			row.Installed, row.Installable, row.UpdateAvailable = false, false, false
			row.Versions = nil
		}
	}
}

func (r *Runtime) readInstalledCatalogCandidates(entries []protocol.PluginCatalogEntry) {
	for _, entry := range entries {
		if entry.Repository == nil || r.packages.catalogSources[entry.ID] != protocol.PluginCatalogSourceThirdParty {
			continue
		}
		selected, err := plugins.ParseRepositorySource(protocol.PluginSkillsSource{Repository: *entry.Repository})
		if err != nil {
			continue
		}
		for _, info := range r.packages.infos {
			if info.Origin == nil || info.Origin.Kind != "online" {
				continue
			}
			origin, valid := detail[protocol.PluginOriginOnlinePayload](info.Origin.Data)
			if valid && origin.Source.Repository == selected.Repository {
				r.readCatalogInformation(entry, nil)
				break
			}
		}
	}
}

func (r *Runtime) readCatalogInformation(entry protocol.PluginCatalogEntry, done func()) {
	generation := r.packages.catalogRevisions[entry.ID]
	source := r.packages.catalogSources[entry.ID]
	sourceID := r.packages.catalogSourceIDs[entry.ID]
	customSource := isCustomPluginSourceID(sourceID)
	if !customSource && source == protocol.PluginCatalogSourceOfficial && entry.CompatibleVersion == nil {
		if done != nil {
			done()
		}
		return
	}
	key := "catalog/" + string(source) + "/" + sourceID + "/" + entry.ID + "/" + strconv.FormatUint(generation, 10)
	if r.packages.reads[key] {
		if done != nil {
			r.packages.catalogWaiters[key] = append(r.packages.catalogWaiters[key], done)
		}
		return
	}
	if r.packages.failures[key] != "" {
		if done != nil {
			done()
		}
		return
	}
	if _, known := r.packages.catalogInfos[entry.ID]; known {
		if done != nil {
			done()
		}
		return
	}
	r.packages.reads[key] = true
	if done != nil {
		r.packages.catalogWaiters[key] = append(r.packages.catalogWaiters[key], done)
	}
	payload := protocol.CommandReadCatalogPluginInfoPayload{
		Source:  source,
		ID:      entry.ID,
		Bundled: entry.Bundled && entry.Commit == nil,
	}
	if customSource {
		payload.SourceID = strings.TrimSpace(sourceID)
		if entry.Version != nil && strings.TrimSpace(*entry.Version) != "" {
			payload.Version = entry.Version
		}
	}
	r.async(func() {
		out, err := r.controller.Do(r.ctx, protocol.Command{Kind: "read_catalog_plugin_info", Data: payload})
		value, valid := detail[protocol.PluginCatalogDetails](out.Data)
		info, validInfo := detail[protocol.PluginInfo](value.Data)
		if err == nil && (!valid || out.Kind != "catalog_details" || value.Kind != "plugin" || !validInfo) {
			err = errors.New("unexpected catalog details response")
		}
		r.enqueue(func(c *ui.Context) {
			delete(r.packages.reads, key)
			waiters := r.packages.catalogWaiters[key]
			delete(r.packages.catalogWaiters, key)
			if r.packages.catalogRevisions[entry.ID] == generation {
				if err == nil {
					r.packages.catalogInfos[entry.ID] = info
					delete(r.packages.failures, key)
					r.projectPackages()
				} else {
					r.packages.failures[key] = strconv.FormatUint(generation, 10)
				}
				r.packageReport(c, err)
			}
			for _, waiter := range waiters {
				waiter()
			}
		})
	})
}

func (r *Runtime) readInstalledPackageDetails(info protocol.PluginInfo, done func()) {
	reference := packageReference(info.Summary)
	version := packageVersion(info.Summary)
	source, catalog := r.packages.catalogSources[info.Summary.Name]
	if info.UpdateSource != nil && info.UpdateSource.Kind == "official" || info.Origin != nil && info.Origin.Kind == "bundled" {
		source, catalog = protocol.PluginCatalogSourceOfficial, true
	}
	r.async(func() {
		out, err := r.controller.Do(r.ctx, protocol.Command{Kind: "read_plugin_version", Data: protocol.CommandReadPluginVersionPayload{Package: reference}})
		captured, valid := detail[protocol.PluginInfo](out.Data)
		if err == nil && (!valid || out.Kind != "plugin" || captured.Summary.Digest != reference.Digest) {
			err = errors.New("unexpected immutable plugin response")
		}
		var entry *protocol.PluginCatalogEntry
		var catalogErr error
		if err == nil && catalog {
			out, catalogErr = r.controller.Do(r.ctx, protocol.Command{Kind: "search_plugin_catalog", Data: protocol.CommandSearchPluginCatalogPayload{Source: source, Query: info.Summary.Name, Page: 1}})
			page, valid := detail[protocol.PluginCatalogPage](out.Data)
			if catalogErr == nil && (!valid || out.Kind != "plugin_catalog") {
				catalogErr = errors.New("unexpected plugin catalog response")
			}
			if catalogErr == nil {
				for _, candidate := range page.Entries {
					if candidate.ID == info.Summary.Name {
						entry = &candidate
						break
					}
				}
			}
		}
		r.enqueue(func(c *ui.Context) {
			if err == nil && packageVersion(r.packages.infos[info.Summary.Name].Summary) == version {
				captured.Summary, captured.Origin, captured.UpdateSource, captured.Skill = info.Summary, info.Origin, info.UpdateSource, info.Skill
				// Immutable package files do not carry the installed catalog metadata.
				if captured.ReleaseNotes == nil {
					captured.ReleaseNotes = info.ReleaseNotes
				}
				if len(captured.Versions) == 0 {
					captured.Versions = info.Versions
				}
				r.packages.infos[info.Summary.Name] = captured
				if entry != nil {
					r.packages.catalog[entry.ID], r.packages.catalogSources[entry.ID] = *entry, source
					if source == protocol.PluginCatalogSourceOfficial || source == protocol.PluginCatalogSourceThirdParty {
						delete(r.packages.catalogSourceIDs, entry.ID)
					}
				}
				r.projectPackages()
			}
			r.packageReport(c, errors.Join(err, catalogErr))
			done()
		})
	})
}

func (r *Runtime) installedCatalogSkill(entry protocol.PluginSkillcatalogEntry) (string, protocol.PluginInfo, bool) {
	for name, info := range r.packages.infos {
		if !slices.ContainsFunc(info.Skills, func(skill protocol.PluginSkill) bool { return skill.Name == entry.Name }) {
			continue
		}
		if entry.Package != nil && *entry.Package == name {
			return name, info, true
		}
		if info.Skill == nil || info.Origin == nil || entry.Source == nil {
			continue
		}
		if entry.Source.Kind == "registry" && info.Origin.Kind == "registry" {
			wanted, valid := detail[protocol.PluginSkillsRegistrySource](entry.Source.Data)
			origin, installed := detail[protocol.PluginOriginRegistryPayload](info.Origin.Data)
			if valid && installed && wanted.Namespace != nil && *wanted.Namespace == origin.Source.Namespace && wanted.Slug == origin.Source.Slug {
				return name, info, true
			}
		}
		if entry.Source.Kind == "git" && info.Origin.Kind == "online" {
			wanted, valid := detail[protocol.PluginSkillsSource](entry.Source.Data)
			origin, installed := detail[protocol.PluginOriginOnlinePayload](info.Origin.Data)
			if !valid || !installed {
				continue
			}
			selectedSkill := ""
			if address, err := url.Parse(wanted.Repository); err == nil && address.Hostname() == "skills.sh" {
				parts := strings.Split(strings.Trim(address.Path, "/"), "/")
				if len(parts) == 3 {
					wanted.Repository, selectedSkill = "https://github.com/"+parts[0]+"/"+parts[1], parts[2]
				}
			}
			selected, err := plugins.ParseRepositorySource(wanted)
			if err == nil && selected.Repository == origin.Source.Repository && (selected.Path == origin.Path || selectedSkill == entry.Name) {
				return name, info, true
			}
		}
	}
	return "", protocol.PluginInfo{}, false
}

// Only retry a temporary failure on a later read. A fresh check identity
// prevents late replies from overwriting a newer manual check.
type packageUpdateCheck struct {
	version string
	retryAt time.Time
}

func (r *Runtime) readPackageUpdates(names []string) {
	var requests []protocol.PluginUpdatesRequest
	checks := map[string]*packageUpdateCheck{}
	for _, name := range names {
		info, installed := r.packages.infos[name]
		if !installed {
			continue
		}
		version := packageVersion(info.Summary)
		if check := r.packages.updateChecks[name]; check != nil && check.version == version && (check.retryAt.IsZero() || time.Now().Before(check.retryAt)) {
			continue
		}
		check := &packageUpdateCheck{version: version}
		checks[name], r.packages.updateChecks[name] = check, check
		requests = append(requests, protocol.PluginUpdatesRequest{Name: name, ExpectedRevision: info.Summary.Revision})
	}
	if len(requests) == 0 {
		return
	}
	cache := r.packageUpdateCache()
	r.async(func() {
		out, err := r.controller.Do(r.ctx, protocol.Command{Kind: "check_plugin_updates", Data: protocol.CommandCheckPluginUpdatesPayload{Packages: requests}})
		batch, valid := detail[protocol.PluginUpdatesBatch](out.Data)
		if err == nil && (!valid || out.Kind != "plugin_updates") {
			err = errors.New("unexpected plugin updates response")
		}
		var catalogs map[string]protocol.PluginCatalogEntry
		if err == nil {
			catalogs = r.resolvePackageUpdates(&batch, cache)
		}
		r.enqueue(func(c *ui.Context) {
			r.finishPackageUpdateRead(c, checks, batch, catalogs, err)
		})
	})
}

func (r *Runtime) finishPackageUpdateRead(c *ui.Context, checks map[string]*packageUpdateCheck, batch protocol.PluginUpdatesBatch, catalogs map[string]protocol.PluginCatalogEntry, err error) {
	for name, check := range checks {
		info, installed := r.packages.infos[name]
		if !installed || r.packages.updateChecks[name] != check || packageVersion(info.Summary) != check.version {
			delete(checks, name)
		}
	}
	if len(checks) == 0 {
		return
	}
	retryAt := time.Now().Add(time.Minute)
	if err != nil {
		if !temporaryPluginUpdateError(err) {
			r.packageReport(c, err)
			return
		}
		for _, check := range checks {
			check.retryAt = retryAt
		}
		kit.RecordWarning("desktop", "check_plugin_updates", err)
		return
	}
	var temporary, failure error
	for i := range batch.Failures {
		item := &batch.Failures[i]
		check := checks[item.Name]
		if check == nil {
			continue
		}
		if temporaryPluginUpdateError(&item.Error) {
			check.retryAt = retryAt
			temporary = &item.Error
		} else if failure == nil {
			failure = &item.Error
		}
	}
	changed := false
	for _, report := range batch.Reports {
		name := report.Current.Name
		if checks[name] == nil || !samePackageVersion(report.Current, r.packages.infos[name].Summary) {
			continue
		}
		if entry, ok := catalogs[name]; ok {
			r.packages.catalog[name], r.packages.catalogSources[name] = entry, protocol.PluginCatalogSourceOfficial
			delete(r.packages.catalogSourceIDs, name)
			changed = true
		}
		if r.recordPackageUpdate(report, batch.Failures) {
			changed = true
		}
	}
	if changed {
		r.projectPackages()
	}
	if temporary != nil {
		kit.RecordWarning("desktop", "check_plugin_updates", temporary)
	}
	r.packageReport(c, failure)
}
