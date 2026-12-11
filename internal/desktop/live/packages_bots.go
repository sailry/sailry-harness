package live

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) readBotCatalog(ctx context.Context, force bool) (protocol.BotCatalogListing, error) {
	out, err := r.controller.Do(ctx, protocol.Command{Kind: "read_bot_catalog", Data: protocol.ReadBotCatalog{Force: force}})
	listing, valid := detail[protocol.BotCatalogListing](out.Data)
	if err == nil && (!valid || out.Kind != "bot_catalog") {
		err = errors.New("unexpected bot catalog response")
	}
	return listing, err
}

func (r *Runtime) rememberCatalogBots(entries []protocol.BotCatalogEntry) {
	for _, entry := range entries {
		r.packages.botCatalog[entry.ID] = entry
	}
}

func resolveLocaleLabel(labels map[string]string, preferred string) string {
	if len(labels) == 0 {
		return ""
	}
	if v := strings.TrimSpace(labels[i18n.Match(preferred)]); v != "" {
		return v
	}
	if v := strings.TrimSpace(labels[preferred]); v != "" {
		return v
	}
	if strings.HasPrefix(strings.ToLower(preferred), "zh") {
		if v := strings.TrimSpace(labels["zh-CN"]); v != "" {
			return v
		}
	}
	if v := strings.TrimSpace(labels["en"]); v != "" {
		return v
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if v := strings.TrimSpace(labels[k]); v != "" {
			return v
		}
	}
	return ""
}

func resolveBotLocale(locales map[string]protocol.BotCatalogLocale, preferred string) protocol.BotCatalogLocale {
	if len(locales) == 0 {
		return protocol.BotCatalogLocale{}
	}
	matched := i18n.Match(preferred)
	if loc, ok := locales[matched]; ok {
		return loc
	}
	if loc, ok := locales[preferred]; ok {
		return loc
	}
	lower := strings.ToLower(preferred)
	if strings.HasPrefix(lower, "zh") {
		if loc, ok := locales["zh-CN"]; ok {
			return loc
		}
	}
	if loc, ok := locales["en"]; ok {
		return loc
	}
	keys := make([]string, 0, len(locales))
	for k := range locales {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return locales[keys[0]]
}

func resolveSkillLocale(skill protocol.RoleSkill, preferred string) (name, description, content string) {
	name, description, content = skill.Name, skill.Description, skill.Content
	if len(skill.Locales) == 0 {
		return name, description, content
	}
	pick := func(loc protocol.RoleSkillLocale) (string, string, string) {
		if strings.TrimSpace(loc.Name) != "" {
			name = strings.TrimSpace(loc.Name)
		}
		if strings.TrimSpace(loc.Description) != "" {
			description = strings.TrimSpace(loc.Description)
		}
		if strings.TrimSpace(loc.Content) != "" {
			content = loc.Content
		}
		return name, description, content
	}
	matched := i18n.Match(preferred)
	if loc, ok := skill.Locales[matched]; ok {
		return pick(loc)
	}
	if loc, ok := skill.Locales[preferred]; ok {
		return pick(loc)
	}
	if strings.HasPrefix(strings.ToLower(preferred), "zh") {
		if loc, ok := skill.Locales["zh-CN"]; ok {
			return pick(loc)
		}
	}
	if loc, ok := skill.Locales["en"]; ok {
		return pick(loc)
	}
	return name, description, content
}

func botCatalogNeedsUpdate(installed protocol.RoleProfile, entry protocol.BotCatalogEntry) bool {
	if installed.Catalog == nil {
		return false
	}
	if installed.Catalog.Version != entry.Version {
		return true
	}
	return installed.Catalog.Digest != "" && entry.Digest != "" && installed.Catalog.Digest != entry.Digest
}

func (r *Runtime) projectCatalogBots(rows []viewmodel.MarketBot) {
	roles := r.snapshot().Roles
	byCatalog := make(map[string]protocol.RoleProfile, len(roles))
	for _, role := range roles {
		if role.Catalog == nil || role.Catalog.ID == "" {
			continue
		}
		entry, known := r.packages.botCatalog[role.Catalog.ID]
		existing, exists := byCatalog[role.Catalog.ID]
		if !exists || (known && botCatalogNeedsUpdate(existing, entry) && !botCatalogNeedsUpdate(role, entry)) {
			byCatalog[role.Catalog.ID] = role
		}
	}
	locale := r.packageLocale()
	for i := range rows {
		row := &rows[i]
		if entry, known := r.packages.botCatalog[row.ID]; known {
			loc := resolveBotLocale(entry.Locales, locale)
			row.Name = loc.Name
			row.Description = loc.Description
			row.Instructions = loc.Instructions
			row.Version = entry.Version
			row.Category = entry.Category
			row.CategoryLabel = resolveLocaleLabel(entry.CategoryLabels, locale)
			row.Avatar = entry.Avatar
			row.ReadOnly = entry.ReadOnly
			row.Tags = slices.Clone(entry.Tags)
			row.Skills = make([]viewmodel.MarketBotSkill, 0, len(entry.Skills))
			for _, sk := range entry.Skills {
				skName, skDesc, skContent := resolveSkillLocale(sk, locale)
				row.Skills = append(row.Skills, viewmodel.MarketBotSkill{
					ID:          sk.ID,
					Name:        skName,
					Description: skDesc,
					Content:     skContent,
				})
			}
			if installed, ok := byCatalog[entry.ID]; ok {
				row.Installed = true
				row.InstalledRoleID = installed.ID.String()
				row.Update = botCatalogNeedsUpdate(installed, entry)
			} else {
				row.Installed = false
				row.InstalledRoleID = ""
				row.Update = false
			}
		}
	}
}

func (r *Runtime) installMarketBot(id string, duplicate bool) {
	busyKey := settings.BusyPackage + "bot:" + id
	if r.App.Settings.Busy[busyKey] {
		return
	}
	r.App.Settings.SetBusy(busyKey, true)
	sourceID := ""
	if r.App != nil && r.App.Settings != nil && r.App.Settings.Model != nil {
		sourceID = r.App.Settings.Model.ActiveSourceID(protocol.MarketKindBots, r.packageLocale())
	}
	payload := protocol.InstallMarketBot{
		BotID:     id,
		SourceID:  sourceID,
		Locale:    r.packageLocale(),
		Duplicate: duplicate,
	}
	entry, hasEntry := r.packages.botCatalog[id]
	if !duplicate {
		for _, role := range r.snapshot().Roles {
			if role.Catalog != nil && role.Catalog.ID == id {
				if hasEntry && !botCatalogNeedsUpdate(role, entry) {
					continue
				}
				roleID := role.ID
				payload.Role = &roleID
				payload.ExpectedRevision = role.Revision
				break
			}
		}
		if payload.Role == nil {
			for _, role := range r.snapshot().Roles {
				if role.Catalog != nil && role.Catalog.ID == id {
					roleID := role.ID
					payload.Role = &roleID
					payload.ExpectedRevision = role.Revision
					break
				}
			}
		}
	}
	updating := payload.Role != nil
	r.async(func() {
		out, err := r.controller.Do(r.ctx, protocol.Command{Kind: "install_market_bot", Data: payload})
		saved, hasSaved := detail[protocol.RoleProfile](out.Data)
		r.enqueue(func(c *ui.Context) {
			r.App.Settings.SetBusy(busyKey, false)
			if err != nil {
				r.packageReport(c, err)
				return
			}
			r.packages.catalogProjection++
			r.projectCatalogBots(r.App.Settings.MarketBots)
			if hasSaved {
				for i := range r.App.Settings.MarketBots {
					row := &r.App.Settings.MarketBots[i]
					if row.ID == id {
						row.Installed = true
						row.InstalledRoleID = saved.ID.String()
						if currentEntry, ok := r.packages.botCatalog[id]; ok {
							row.Update = botCatalogNeedsUpdate(saved, currentEntry)
						} else {
							row.Update = false
						}
					}
				}
			}
			toastKey := "market_bot_added"
			if updating {
				toastKey = "market_bot_updated"
			}
			kit.Toast(c, kit.Done, i18n.T(c, toastKey))
		})
	})
}
