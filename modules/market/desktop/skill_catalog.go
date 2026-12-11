package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (c *catalogController) searchSkills(force bool) {
	c.readSkillPage(1, false, force)
}

func (c *catalogController) nextSkillPage() uint32 {
	if c.skillPage.Next != nil && *c.skillPage.Next > c.skillPage.Page {
		return *c.skillPage.Next
	}
	return 0
}

func (c *catalogController) readSkillPage(number uint32, paging, force bool) {
	ctx := c.start(paging)
	query, owner, m := c.query, c.owner, c.model
	if !paging {
		m.MarketLoad.Loading, m.MarketLoad.Loaded = len(m.MarketSkills) == 0, len(m.MarketSkills) > 0
	}
	legacy := settings.SkillLegacySource(query.sourceID)
	if !owner.Run(func() {
		page, err := owner.SearchSkills(ctx, protocol.CommandSearchSkillCatalogPayload{
			Source:   legacy,
			SourceID: query.sourceID,
			Query:    query.text,
			Page:     number,
			Force:    force,
		})
		if err == nil {
			page.Entries = slices.DeleteFunc(slices.Clone(page.Entries), func(entry protocol.PluginSkillcatalogEntry) bool {
				return settings.IsPluginOwnedMarketSkill(entry, plugins.OfficialRepository)
			})
			if page.QueryScope == protocol.PluginSkillcatalogQueryScopePage && len(page.Entries) == 0 {
				page.Next = nil
			}
		}
		c.service.Enqueue(func(view *ui.Context) {
			if !c.current(ctx, owner, query) {
				return
			}
			c.stop()
			if err == nil {
				if !page.Unavailable || !paging && len(page.Entries) > 0 {
					if paging {
						page.Entries = append(c.skillPage.Entries, page.Entries...)
					}
					c.skillPage = page
					c.publishSkills()
				}
			}
			if err != nil || page.Unavailable {
				if paging {
					m.MarketPagingFailed = true
				} else {
					m.MarketFailed = true
				}
				reason := i18n.T(view, "unavailable")
				if err != nil {
					reason = err.Error()
				}
				kit.Error(view, i18n.T(view, "market_skills"), reason)
			}
			if !paging {
				m.MarketLoad.Loading = false
				m.MarketLoad.Loaded = (err == nil && !page.Unavailable) || len(m.MarketSkills) > 0
			}
		})
	}) {
		c.stop()
		m.MarketLoad.Loading = false
	}
}

func (c *catalogController) publishSkills() {
	m := c.model
	locale := i18n.Match(c.owner.Locale())
	m.MarketSkills = nil
	seen, pictures := map[string]bool{}, map[marketImageKey]bool{}
	var entries []protocol.PluginSkillcatalogEntry
	for _, entry := range c.skillPage.Entries {
		if seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true
		entries = append(entries, entry)
		row := viewmodel.Skill{ID: entry.ID, Name: entry.Name, Origin: entry.Origin,
			Installs: entry.Installs, Stars: entry.Stars, Verified: entry.Verified}
		if entry.Description != nil {
			row.Description = *entry.Description
		}
		if entry.Publisher != nil {
			row.Publisher = *entry.Publisher
		}
		if entry.Avatar != nil {
			row.Avatar = *entry.Avatar
			pictures[marketImageKey{address: row.Avatar}] = true
		}
		if entry.DisplayName != nil {
			row.Name = *entry.DisplayName
		}
		if title := entry.DisplayLocales[locale]; title != "" {
			row.Name = title
		}
		if text := entry.DescriptionLocales[locale]; text != "" {
			row.Description = text
		}
		m.MarketSkills = append(m.MarketSkills, row)
	}
	c.pruneImages(pictures)
	m.MarketMore = c.nextSkillPage() != 0
	c.owner.RememberSkills(entries)
	c.projectRows()
}
