package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	sailry "github.com/sailry/sailry-harness"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// maxSkillPages bounds catalog pages; storing another drops the least recently
// used one.
const maxSkillPages = 32

type cachedSkillCatalog struct {
	page protocol.PluginSkillcatalogPage
	at   time.Time
	used uint64
}

func officialSkillEntry(packageName string, skill protocol.PluginSkill, bundled bool, repository, commit string) protocol.PluginSkillcatalogEntry {
	entry := protocol.DefaultPluginSkillcatalogEntry()
	entry.ID, entry.Package, entry.Name = packageName+"/"+skill.Name, &packageName, skill.Name
	entry.DisplayName, entry.DisplayLocales, entry.Description, entry.Origin, entry.Bundled = skill.DisplayName, skill.DisplayLocales, &skill.Description, "sailry/sailry-plugins", bundled
	directory := packageName + "/skills/" + skill.Name
	source := protocol.PluginSkillsSource{Repository: repository, GitRef: &commit, Path: &directory}
	entry.Source = &protocol.PluginSkillcatalogInstallSource{Kind: "git", Data: source}
	return entry
}

func BundledSkillEntries(ctx context.Context) ([]protocol.PluginSkillcatalogEntry, error) {
	if !SkillsEnabled {
		return nil, SkillsUnavailable()
	}
	return bundledSkillEntries(ctx, nil)
}

func bundledSkillEntries(ctx context.Context, files fs.FS) ([]protocol.PluginSkillcatalogEntry, error) {
	packages, err := bundledEntries(ctx, files)
	if err != nil {
		return nil, err
	}
	if files == nil {
		files = sailry.Plugins
	}
	entries := []protocol.PluginSkillcatalogEntry{}
	for _, item := range packages {
		if _, err := currentSkillRelease(item, RuntimeFromContext(ctx)); err != nil {
			continue
		}
		captured, issues, err := captureBundled(ctx, files, item.ID)
		if err != nil {
			return nil, err
		}
		if len(issues) != 0 {
			return nil, packageFault("invalid bundled skill resources")
		}
		files := map[string][]byte{}
		for _, entry := range captured {
			if !entry.directory {
				files[entry.name] = entry.data
			}
		}
		skills, issues := DiscoverSkills(files)
		if len(issues) != 0 {
			return nil, packageFault("invalid bundled skill documents")
		}
		for _, skill := range skills {
			entries = append(entries, officialSkillEntry(item.ID, skill, true, OfficialRepository, "main"))
		}
	}
	return entries, nil
}

// The v1 skill index describes the current package tree, not a skill at every
// historical release. Never pair its frontmatter with an older compatible release.
func currentSkillRelease(entry protocol.PluginCatalogEntry, runtime Runtime) (*protocol.PluginCatalogVersion, error) {
	if entry.Version == nil {
		return nil, EnsureCompatible(entry.Compatibility)
	}
	return officialVersion(entry, entry.Version, runtime)
}

func (manager *Manager) officialSkillPackageEntry(feed officialCatalogFeed, name string, runtime Runtime) (protocol.PluginCatalogEntry, error) {
	var item *officialCatalogPackage
	for index := range feed.Packages {
		if feed.Packages[index].ID != name {
			continue
		}
		if item != nil {
			return protocol.PluginCatalogEntry{}, packageFault("duplicate official skill package")
		}
		item = &feed.Packages[index]
	}
	if item == nil {
		// Some legacy skill feeds have no package index. Their pinned tree
		// is still checked against the captured parent manifest at use time.
		if feed.Packages == nil {
			entry := protocol.DefaultPluginCatalogEntry()
			entry.Commit, entry.Compatibility = &feed.Commit, protocol.PluginCompatibility{Kind: "compatible"}
			return entry, nil
		}
		return protocol.PluginCatalogEntry{}, packageFault("official skill package is missing from the catalog")
	}
	manifest, err := ValidateManifest(item.Manifest)
	if err != nil || manifest.Name != name {
		return protocol.PluginCatalogEntry{}, packageFault("invalid official skill package manifest")
	}
	if manifest.Version == nil && (len(item.Versions) != 0 || item.VersionRequirements != nil) {
		return protocol.PluginCatalogEntry{}, packageFault("official skill package has no current release")
	}
	if manifest.Version != nil && !slices.ContainsFunc(item.Versions, func(version protocol.PluginCatalogVersion) bool { return version.Version == *manifest.Version }) &&
		(len(item.Versions) != 0 || item.VersionRequirements != nil || manifest.Requirements != nil && (manifest.Requirements.Products != nil || manifest.Requirements.RequiresModules != nil)) {
		return protocol.PluginCatalogEntry{}, packageFault("official skill package has no current release")
	}
	return manager.projectOfficialRelease(*item, manifest, feed.Commit, runtime)
}

func (manager *Manager) officialSkillEntries(ctx context.Context) ([]protocol.PluginSkillcatalogEntry, error) {
	feed, err := manager.readOfficialCatalog(ctx)
	if err != nil {
		return nil, err
	}
	var skills []struct {
		Package     string `json:"package"`
		Path        string `json:"path"`
		Frontmatter string `json:"frontmatter"`
	}
	if feed.Skills != nil && json.Unmarshal(feed.Skills, &skills) != nil || len(skills) > 4096 {
		return nil, packageFault("invalid official skill catalog")
	}
	entries := make([]protocol.PluginSkillcatalogEntry, 0, len(skills))
	retired, runtime := RetiredBundled(), RuntimeFromContext(ctx)
	commits := map[string]string{}
	for _, item := range skills {
		if slices.Contains(retired, item.Package) {
			continue
		}
		skillName := strings.TrimSuffix(strings.TrimPrefix(item.Path, "skills/"), "/SKILL.md")
		if !ValidateName(item.Package) || item.Path != "skills/"+skillName+"/SKILL.md" || strings.Contains(skillName, "/") {
			return nil, packageFault("invalid official skill catalog identity")
		}
		commit, checked := commits[item.Package]
		if !checked {
			entry, err := manager.officialSkillPackageEntry(feed, item.Package, runtime)
			if err != nil {
				return nil, err
			}
			if release, err := currentSkillRelease(entry, runtime); err == nil {
				commit = feed.Commit
				if release != nil {
					commit = release.Commit
				}
			}
			commits[item.Package] = commit
		}
		if commit == "" {
			continue
		}
		skill, err := ParseSkill([]byte(item.Frontmatter), skillName)
		if err != nil {
			return nil, err
		}
		skill.Path = item.Path
		entries = append(entries, officialSkillEntry(item.Package, skill, false, manager.officialRepositoryURL(), commit))
	}
	return entries, nil
}

func (manager *Manager) SkillCatalog(ctx context.Context, source protocol.PluginSkillcatalogSource, query string, page uint32, force bool) (protocol.PluginSkillcatalogPage, error) {
	if !SkillsEnabled {
		return protocol.PluginSkillcatalogPage{}, SkillsUnavailable()
	}
	result := protocol.DefaultPluginSkillcatalogPage()
	result.QueryScope, result.Page = protocol.PluginSkillcatalogQueryScopeCatalog, page
	if page == 0 || len(query) > 4096 || strings.ContainsRune(query, 0) {
		return result, packageFault("invalid skill catalog query")
	}
	query = strings.TrimSpace(query)
	key := fmt.Sprintf("%s\x00%s\x00%d", source, query, page)
	if source == protocol.PluginSkillcatalogSourceOfficial {
		runtime := RuntimeFromContext(ctx)
		if runtime.ProductID != "" || len(runtime.Modules) != 0 {
			slices.Sort(runtime.Modules)
			key += "\x00" + runtime.ProductID + "\x00" + strings.Join(runtime.Modules, "\x00")
		}
	}
	manager.repositoryMu.Lock()
	cached, exists := manager.skillPages[key]
	if exists {
		manager.skillPageUse++
		cached.used = manager.skillPageUse
		manager.skillPages[key] = cached
	}
	manager.repositoryMu.Unlock()
	if !force && exists && time.Since(cached.at) < 15*time.Minute {
		return cached.page, nil
	}
	readJSON := func(endpoint string, target any) error {
		request, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return manager.catalogJSON(request, endpoint, target)
	}
	var err error
	switch source {
	case protocol.PluginSkillcatalogSourceOfficial:
		request, cancel := context.WithTimeout(ctx, 30*time.Second)
		result.Entries, err = manager.officialSkillEntries(request)
		cancel()
		if err != nil {
			var fault *protocol.Fault
			if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeUnavailable && fault.Code != protocol.ErrorCodeNotFound {
				return result, err
			}
			result.Entries, err = bundledSkillEntries(ctx, manager.bundled)
			if err != nil {
				return result, err
			}
			result.Unavailable = true
		}
		result.Page = 1
		needle := strings.ToLower(strings.TrimSpace(query))
		result.Entries = slices.DeleteFunc(result.Entries, func(entry protocol.PluginSkillcatalogEntry) bool {
			text := entry.ID + " " + entry.Name
			if entry.DisplayName != nil {
				text += " " + *entry.DisplayName
			}
			if entry.Description != nil {
				text += " " + *entry.Description
			}
			for _, value := range entry.DisplayLocales {
				text += " " + value
			}
			return !strings.Contains(strings.ToLower(text), needle)
		})
		count := uint64(len(result.Entries))
		result.Total = &count
	case protocol.PluginSkillcatalogSourceSkillsSh:
		root := manager.SkillsDirectoryURL
		if root == "" {
			root = "https://skills.sh"
		}
		searching := utf8.RuneCountInString(query) >= 2
		endpoint := strings.TrimSuffix(root, "/") + "/api/skills/all-time/" + strconv.FormatUint(uint64(page-1), 10)
		if searching {
			if page != 1 {
				return result, packageFault("skill search does not provide another page")
			}
			endpoint = strings.TrimSuffix(root, "/") + "/api/search?" + url.Values{"q": {query}, "limit": {"100"}}.Encode()
		}
		var response struct {
			Skills []struct {
				Source      string  `json:"source"`
				ID          string  `json:"skillId"`
				Name        string  `json:"name"`
				Description *string `json:"description"`
				Installs    *uint64 `json:"installs"`
				Official    bool    `json:"isOfficial"`
			} `json:"skills"`
			Total *uint64 `json:"total"`
			More  *bool   `json:"hasMore"`
		}
		err = readJSON(endpoint, &response)
		if err == nil {
			if response.Skills == nil || !searching && response.More == nil {
				return result, packageFault("invalid skills.sh catalog response")
			}
			for _, skill := range response.Skills {
				if skill.Source == "" || !registrySegment(skill.ID) || strings.TrimSpace(skill.Name) == "" {
					return result, packageFault("invalid skills.sh entry")
				}
				entry := protocol.DefaultPluginSkillcatalogEntry()
				entry.ID, entry.Name, entry.DisplayName, entry.Description, entry.Origin = skill.Source+"/"+skill.ID, skill.ID, &skill.Name, skill.Description, skill.Source
				entry.Installs, entry.Verified = skill.Installs, skill.Official
				parts := strings.Split(skill.Source, "/")
				safe := true
				for _, part := range parts {
					safe = safe && registrySegment(part)
				}
				if safe {
					// The directory lists GitHub repositories: the owner is the
					// publisher, pictured by GitHub. A substitute directory
					// names its own hosts, so it gets no GitHub picture.
					owner := parts[0]
					entry.Publisher = &owner
					if manager.SkillsDirectoryURL == "" {
						avatar := "https://github.com/" + owner + ".png?size=96"
						entry.Avatar = &avatar
					}
					endpoint := "https://skills.sh/" + skill.Source + "/" + skill.ID
					entry.Url = &endpoint
					if len(parts) == 2 {
						entry.Source = &protocol.PluginSkillcatalogInstallSource{Kind: "git", Data: protocol.PluginSkillsSource{Repository: endpoint}}
					}
				}
				if !searching && query != "" && !strings.Contains(strings.ToLower(entry.ID+" "+skill.Name), strings.ToLower(query)) {
					continue
				}
				result.Entries = append(result.Entries, entry)
			}
			if !searching && *response.More && page < ^uint32(0) {
				next := page + 1
				result.Next = &next
			}
			if !searching && query == "" {
				result.Total = response.Total
			}
			if !searching && query != "" {
				result.QueryScope = protocol.PluginSkillcatalogQueryScopePage
			}
		}
	case protocol.PluginSkillcatalogSourceSkillhub:
		parameters := url.Values{"page": {strconv.FormatUint(uint64(page), 10)}, "pageSize": {"24"}}
		if query != "" {
			parameters.Set("keyword", query)
		}
		var response struct {
			Code *int64 `json:"code"`
			Data struct {
				Skills []struct {
					Icon        *string `json:"iconUrl"`
					Slug        string  `json:"slug"`
					Name        string  `json:"name"`
					Description *string `json:"description"`
					Chinese     *string `json:"description_zh"`
					Namespace   struct {
						Handle  string  `json:"handle"`
						Display *string `json:"displayName"`
					} `json:"namespace"`
					Version   *string `json:"version"`
					Downloads *uint64 `json:"downloads"`
					Stars     *uint64 `json:"stars"`
					Verified  bool    `json:"verified"`
				} `json:"skills"`
				Total *uint64 `json:"total"`
			} `json:"data"`
		}
		err = readJSON(manager.registryEndpoint()+"/api/skills?"+parameters.Encode(), &response)
		if err == nil {
			if response.Code == nil {
				return result, packageFault("invalid Skillhub catalog response")
			}
			if *response.Code != 0 {
				err = &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "Skillhub catalog is unavailable"}
				break
			}
			if response.Data.Skills == nil || response.Data.Total == nil {
				return result, packageFault("invalid Skillhub catalog response")
			}
			for _, skill := range response.Data.Skills {
				source := protocol.PluginSkillsRegistrySource{Namespace: &skill.Namespace.Handle, Slug: skill.Slug, Version: skill.Version}
				if err := ValidateRegistrySource(source); err != nil {
					return result, err
				}
				if strings.TrimSpace(skill.Name) == "" {
					return result, packageFault("invalid Skillhub name")
				}
				entry := protocol.DefaultPluginSkillcatalogEntry()
				entry.ID, entry.Name, entry.DisplayName, entry.Description, entry.Origin = skill.Namespace.Handle+"/"+skill.Slug, skill.Slug, &skill.Name, skill.Description, skill.Namespace.Handle
				if skill.Icon != nil {
					icon, parseErr := url.Parse(*skill.Icon)
					if parseErr == nil && icon.Scheme == "https" && icon.Host != "" && icon.User == nil {
						entry.Icon, entry.Avatar = skill.Icon, skill.Icon
					}
				}
				if skill.Chinese != nil {
					entry.DescriptionLocales["zh-CN"] = *skill.Chinese
				}
				publisher := skill.Namespace.Handle
				if skill.Namespace.Display != nil && strings.TrimSpace(*skill.Namespace.Display) != "" {
					publisher = strings.TrimSpace(*skill.Namespace.Display)
				}
				entry.Publisher, entry.Installs, entry.Stars, entry.Verified = &publisher, skill.Downloads, skill.Stars, skill.Verified
				endpoint := "https://skillhub.cn/skills/" + skill.Namespace.Handle + "/" + skill.Slug
				entry.Url, entry.Source = &endpoint, &protocol.PluginSkillcatalogInstallSource{Kind: "registry", Data: source}
				result.Entries = append(result.Entries, entry)
			}
			result.Total = response.Data.Total
			if uint64(page)*24 < *response.Data.Total && page < ^uint32(0) {
				next := page + 1
				result.Next = &next
			}
		}
	default:
		return result, packageFault("invalid skill catalog source")
	}
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeUnavailable && fault.Code != protocol.ErrorCodeNotFound {
			return result, err
		}
		if exists {
			result = cached.page
		}
		result.Unavailable = true
		return result, nil
	}
	if !result.Unavailable {
		now := time.Now()
		manager.repositoryMu.Lock()
		if _, held := manager.skillPages[key]; !held && len(manager.skillPages) >= maxSkillPages {
			oldest := ""
			for candidate, value := range manager.skillPages {
				if oldest == "" || value.used < manager.skillPages[oldest].used {
					oldest = candidate
				}
			}
			delete(manager.skillPages, oldest)
		}
		// Access order must not depend on the clock's timestamp resolution.
		manager.skillPageUse++
		manager.skillPages[key] = cachedSkillCatalog{page: result, at: now, used: manager.skillPageUse}
		manager.repositoryMu.Unlock()
	}
	return result, nil
}
