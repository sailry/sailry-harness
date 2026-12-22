package settings

import (
	"fmt"

	format "github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The extension details page: a plugin's, skill's or theme's details in the
// window's right column, over the settings or the market. Close, opening
// another section or another details closes it (CloseDetails,
// clear_extension_details).

// DetailKind is what a details page shows.
type DetailKind int

const (
	DetailPlugin DetailKind = iota
	DetailSkill
	DetailTheme
	DetailBot
)

// Detail is the details page shown: its kind, the item's ID and the tab
// (0 overview, 1 versions).
type Detail struct {
	Kind DetailKind
	ID   string
	Tab  int
	// Load is the details' fetch: the content's skeleton shows under the
	// summary while it runs.
	Load preview.Fetch
	// failure is the i18n key of the load's failure and reason the host's
	// own words for it, which may be "".
	failure, reason string
}

// ShowDetails opens an item's details, replacing those shown, and loads
// them.
func (s *State) ShowDetails(kind DetailKind, id string) {
	defer s.Refresh()
	s.Details = &Detail{Kind: kind, ID: id}
	s.Details.Load.Start()
	if s.Live && s.PackageActions != nil && s.PackageActions.LoadDetails != nil {
		detail := s.Details
		s.PackageActions.LoadDetails(kind, id, func(failure, reason string) {
			if s.Details == detail {
				detail.Load.Loading, detail.Load.Loaded = false, failure == ""
				detail.failure, detail.reason = failure, reason
				s.Refresh()
			}
		})
	}
}

// CloseDetails closes the details page (CloseDetails).
func (s *State) CloseDetails() { s.Details = nil; s.Refresh() }

func (m *Model) theme(id string) *preview.MarketTheme {
	for i := range m.Themes {
		if m.Themes[i].ID == id {
			return &m.Themes[i]
		}
	}
	return nil
}

func (m *Model) marketBot(id string) *preview.MarketBot {
	for i := range m.MarketBots {
		if m.MarketBots[i].ID == id {
			return &m.MarketBots[i]
		}
	}
	return nil
}

// DetailsTitle is the details page's title, which the window's header shows
// over the right column; "" without details.
func DetailsTitle(c *ui.Context, s *State) string {
	s.observe()
	if s.Details == nil {
		return ""
	}
	return i18n.T(c, map[DetailKind]string{DetailPlugin: "market_plugin_details", DetailSkill: "market_skill_details", DetailTheme: "market_theme_details", DetailBot: "market_bot_details"}[s.Details.Kind])
}

// DetailsPanel draws the details page in the right column: the item's
// summary and content. Its title is the window header's (DetailsTitle), and
// the header's fold toggle closes it.
func DetailsPanel(c *ui.Context, s *State) {
	type page struct {
		detail *Detail
		id     string
		kind   DetailKind
	}
	current := ObserveValue(s.Model, func() page {
		if d := s.Details; d != nil {
			return page{d, d.ID, d.Kind}
		}
		return page{}
	})
	ui.Dynamic(func() {
		d := current().detail
		if d == nil {
			return
		}
		p := theme.Of(c)
		// Stop listening to preview ticks on the same frame the skeleton
		// disappears, so the next update cannot replace a pressed control.
		loading := !s.Live && d.Load.Advance(c.Now())
		if loading {
			s.observe()
			ui.OnCleanup(c.After(preview.Tick, s.Refresh))
		}
		ui.Column().Key("extension-details").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0)).Children(func() {
			ui.ScrollView().Key(d.ID).Style(style.Grow(1), style.Shrink(1)).Children(func() {
				ui.Column().Style(style.Padding(20, 28, 28, 28), style.Gap(20), style.MinWidth(0)).Children(func() {
					switch d.Kind {
					case DetailPlugin:
						pluginDetails(c, s, func() *preview.Package {
							if pk := s.pkg(d.ID); pk != nil {
								return pk
							}
							return &preview.Package{}
						}, d)
					case DetailSkill:
						skillDetails(c, s, d)
					case DetailTheme:
						marketThemeDetails(c, s, d)
					case DetailBot:
						botDetails(c, s, d)
					}
				})
			})
		}).Style(style.TextColor(p.Foreground))
	})
}

func marketThemeDetails(c *ui.Context, s *State, d *Detail) {
	type view struct {
		theme         preview.MarketTheme
		loading, busy bool
	}
	current := ObserveValue(s.Model, func() view {
		if th := s.theme(d.ID); th != nil {
			return view{*th, d.Load.Loading, s.Busy[BusyPackage+d.ID]}
		}
		return view{}
	})
	ui.Dynamic(func() {
		v := current()
		if v.theme.ID == "" {
			return
		}
		th := &v.theme
		t := func(k string) string { return i18n.T(c, k) }
		summary(c, th.Name, th.Description, func() { kit.Tile(c, th.Name, icons.Palette) }, func() { themeAction(c, s.Model, th) })
		if v.loading {
			detailsSkeleton(c)
			return
		}
		modes := []string{}
		if th.Light {
			modes = append(modes, t("market_theme_light"))
		}
		if th.Dark {
			modes = append(modes, t("market_theme_dark"))
		}
		facts(c, [][2]string{{t("market_details_source"), t("market_local")}, {t("market_details_formats"), join(modes)}})
	})
}

func botDetails(c *ui.Context, s *State, d *Detail) {
	type heading struct {
		id, name, description, avatar string
		installed, update, busy       bool
	}
	header := ObserveValue(s.Model, func() heading {
		if bot := s.marketBot(d.ID); bot != nil {
			return heading{bot.ID, bot.Name, bot.Description, bot.Avatar, bot.Installed, bot.Update, s.Busy[BusyPackage+"bot:"+bot.ID]}
		}
		return heading{}
	})
	ui.Dynamic(func() {
		bot := header()
		if bot.id == "" {
			return
		}
		t := func(k string) string { return i18n.T(c, k) }
		busy := bot.busy
		action := func() {
			install := func(duplicate bool) {
				if s.PackageActions != nil && s.PackageActions.MarketBot != nil {
					s.PackageActions.MarketBot(bot.id, duplicate)
					return
				}
				kit.PreviewNotice(c)
			}
			ui.Row().Key("bot-actions").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				switch {
				case !bot.installed:
					kit.PrimaryBusy(c, t("market_bot_add"), busy, busy).Key("install").OnClick(func() { install(false) })
				case bot.update:
					kit.PrimaryBusy(c, t("market_update"), busy, busy).Key("update").OnClick(func() { install(false) })
					kit.Secondary(c, t("market_bot_add_copy")).Key("copy").Disabled(busy).OnClick(func() { install(true) })
				default:
					kit.Secondary(c, t("market_bot_add_copy")).Key("copy").Disabled(busy).OnClick(func() { install(true) })
				}
			})
		}
		summary(c, bot.name, bot.description, func() { kit.RoleAvatar(c, bot.id, bot.avatar, 44) }, action)
	})
	type info struct {
		id, version string
		count       int
		loading     bool
	}
	factsKey := ObserveValue(s.Model, func() info {
		if bot := s.marketBot(d.ID); bot != nil {
			return info{bot.ID, bot.Version, len(bot.Skills), d.Load.Loading}
		}
		return info{}
	})
	ui.Dynamic(func() {
		v := factsKey()
		if v.id == "" {
			return
		}
		if v.loading {
			detailsSkeleton(c)
			return
		}
		t := func(k string) string { return i18n.T(c, k) }
		facts(c, [][2]string{
			{t("appearance_identifier"), v.id},
			{t("market_details_version"), "v" + v.version},
			{t("market_bot_private_skills"), fmt.Sprintf("%d", v.count)},
		})
	})
	instructions := ObserveValue(s.Model, func() string {
		if bot := s.marketBot(d.ID); bot != nil && !d.Load.Loading {
			return bot.Instructions
		}
		return ""
	})
	ui.Dynamic(func() {
		if text := instructions(); text != "" {
			ui.Column().Key("instructions-section").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Text(i18n.T(c, "market_bot_prompt")).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
				kit.Markdown(c, text, kit.MarkdownProps{}).Key("instructions")
			})
		}
	})
	skills := ObserveRowsBy(s.Model, func() []preview.MarketBotSkill {
		if bot := s.marketBot(d.ID); bot != nil && !d.Load.Loading {
			return bot.Skills
		}
		return nil
	}, func(sk preview.MarketBotSkill) preview.MarketBotSkill { sk.Content = ""; return sk })
	ui.Dynamic(func() {
		if rows := skills(); len(rows) > 0 {
			privateSkills(c, rows)
		}
	})
}

func privateSkills(c *ui.Context, skills []preview.MarketBotSkill) {
	p := theme.Of(c)
	t := func(k string) string { return i18n.T(c, k) }
	ui.Column().Key("skills-section").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		ui.Text(t("market_bot_private_skills")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		for _, sk := range skills {
			ui.Column().Key(sk.ID).Style(style.Width(style.Fill), style.Padding(12), style.Gap(6), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Surface)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Icon(icons.BookOpen).Style(style.FontSize(14), style.TextColor(p.MutedForeground))
					ui.Text(sk.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
				})
				if sk.Description != "" {
					ui.Text(sk.Description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.Width(style.Fill))
				}
			})
		}
	})
}

// compactCount is a count in the locale's short compact notation with at
// most one fraction digit: 950, 1.2K, 12.3K and 4.4M in English, 1.2万 and
// 3.4亿 in Simplified Chinese, 1.2萬 in Traditional Chinese.
func compactCount(locale string, n uint64) string {
	return format.FormatNumber(i18n.Match(locale), n, format.NumberOptions{Notation: format.CompactShort, MaxFractionDigits: 1})
}

func skillDetails(c *ui.Context, s *State, d *Detail) {
	type summary struct {
		name, description string
		exists, loading   bool
	}
	header := ObserveValue(s.Model, func() summary {
		if skill := s.Skill(d.ID); skill != nil {
			return summary{skill.Name, skill.Description, true, d.Load.Loading}
		}
		return summary{loading: d.Load.Loading}
	})
	ui.Dynamic(func() {
		v := header()
		if v.exists {
			summaryClamped(c, v.name, v.description, true, func() { kit.Tile(c, v.name, icons.Bot) }, nil)
		}
		if v.loading {
			detailsSkeleton(c)
		}
	})
	type metadata struct {
		hasSkill, hasInstalls, hasStars bool
		source                          string
		installs, stars                 uint64
	}
	current := ObserveValue(s.Model, func() metadata {
		skill := s.Skill(d.ID)
		if skill == nil || d.Load.Loading {
			return metadata{}
		}
		v := metadata{hasSkill: true, source: SkillSource(c, skill)}
		// Installed skills may not carry the catalog's optional counts.
		for _, entry := range s.MarketSkills {
			if entry.ID != d.ID {
				continue
			}
			if entry.Installs != nil {
				v.hasInstalls, v.installs = true, *entry.Installs
			}
			if entry.Stars != nil {
				v.hasStars, v.stars = true, *entry.Stars
			}
			break
		}
		return v
	})
	ui.Dynamic(func() {
		v := current()
		if !v.hasSkill {
			return
		}
		rows := [][2]string{{i18n.T(c, "market_details_source"), v.source}}
		for _, stat := range []struct {
			key     string
			present bool
			count   uint64
		}{
			{"market_installs", v.hasInstalls, v.installs}, {"market_stars", v.hasStars, v.stars},
		} {
			if stat.present {
				if label, ok := i18n.Lookup(c, stat.key); ok {
					rows = append(rows, [2]string{label, compactCount(c.Locale(), stat.count)})
				}
			}
		}
		facts(c, rows)
	})
	type loadError struct{ failure, reason string }
	failed := ObserveValue(s.Model, func() loadError {
		if d.Load.Loading {
			return loadError{}
		}
		return loadError{d.failure, d.reason}
	})
	ui.Dynamic(func() {
		if err := failed(); err.failure != "" {
			kit.Result(c, kit.ResultProps{Status: kit.ResultError, Title: i18n.T(c, err.failure), SubTitle: err.reason, Card: true, Extra: func() {
				kit.Secondary(c, i18n.T(c, "settings_retry")).Key("retry").OnClick(func() { s.ShowDetails(DetailSkill, d.ID) })
			}}).Key("document-failed")
		}
	})
	document := ObserveValue(s.Model, func() string {
		if skill := s.Skill(d.ID); skill != nil && !d.Load.Loading {
			return skill.Content
		}
		return ""
	})
	ui.Dynamic(func() {
		if text := document(); text != "" {
			kit.Markdown(c, text, kit.MarkdownProps{}).Key("document")
		}
	})
}

// detailsSkeleton holds the details' content while they load: a two-thirds
// title line, four lines, the last three-quarters wide, and a 96 DIP block.
func detailsSkeleton(c *ui.Context) {
	ui.Column().Key("details-skeleton").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(20)).Busy(true).Children(func() {
		kit.Skeleton(c, kit.SkeletonProps{Height: 24}).Style(style.Width(style.Percent(200.0 / 3)))
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			for i := range 4 {
				line := kit.Skeleton(c, kit.SkeletonProps{Height: 16}).Key(i)
				if i == 3 {
					line.Style(style.Width(style.Percent(75)))
				}
			}
		})
		kit.Skeleton(c, kit.SkeletonProps{Height: 96})
	})
}

func join(xs []string) string {
	out := ""
	for i, x := range xs {
		if i > 0 {
			out += " · "
		}
		out += x
	}
	return out
}

// summary is a 56 DIP tile, the title with its description underneath, and
// the primary action.
func summary(c *ui.Context, title, description string, tile, action func()) {
	summaryClamped(c, title, description, false, tile, action)
}

func summaryClamped(c *ui.Context, title, description string, singleLineDesc bool, tile, action func()) {
	p := theme.Of(c)
	ui.Row().Key("summary").Style(style.Gap(12), style.MinWidth(0), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Size(56, 56), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center)).Children(tile)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(title).Style(style.FontSize(kit.PageTitleFont), style.SingleLine(true))
			if description != "" {
				desc := ui.Text(description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
				if singleLineDesc {
					desc.Style(style.SingleLine(true), style.Ellipsis("…"))
				}
			}
		})
		if action != nil {
			ui.Row().Style(style.Shrink(0)).Children(action)
		}
	})
}

// facts are details rows of a label and a value in a bordered box.
func facts(c *ui.Context, rows [][2]string) {
	ui.Dynamic(func() {
		p := theme.Of(c)
		ui.Column().Key("facts").Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.RadiusLg)).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
			for i, r := range rows {
				ui.Row().Key(i).Style(style.Gap(12), style.Padding(10, 12)).Children(func() {
					ui.Text(r[0]).Style(style.FontSize(kit.RowFont), style.Width(96), style.Shrink(0), style.TextColor(p.MutedForeground))
					ui.Text(r[1]).Style(style.FontSize(kit.RowFont), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Selectable()
				})
			}
		})
	})
}

// pluginDetails is the summary with Install or Update, what the plugin needs,
// its tabs and their content.
func pluginDetails(c *ui.Context, s *State, read func() *preview.Package, d *Detail) {
	// The host can replace the catalog with an equal copy or edit it in
	// place. Observe only the visible tab and resolve the record by ID.
	type header struct {
		id, name, description, icon, tint, requires, unsupported string
		installed, installable, update, busy, loading            bool
		tab                                                      int
		version, host, source                                    string
		official, pinned, hideHosts                              bool
	}
	current := ObserveValue(s.Model, func() header {
		p := read()
		h := header{id: p.ID, name: p.Name, description: p.Description, icon: p.Icon, tint: p.Tint,
			requires: p.Requires, unsupported: p.Unsupported, installed: p.Installed, installable: p.Installable,
			update: Update(p), busy: s.Busy[BusyPackage+p.ID], loading: d.Load.Loading, tab: d.Tab}
		if d.Tab == 0 {
			h.version, h.host, h.source = p.Version, p.Host, p.Source
			h.official, h.pinned, h.hideHosts = p.Official, p.Pinned, s.HideHosts
		}
		return h
	})
	tools := ObserveRows(s.Model, func() []string { return read().Tools })
	skills := ObserveRows(s.Model, func() []string { return read().Skills })
	mcp := ObserveRows(s.Model, func() []string { return read().MCP })
	permissions := ObserveRows(s.Model, func() []string { return read().Permissions })
	ui.Dynamic(func() {
		if current().id == "" {
			return
		}
		record := *read()
		pk := &record
		p := theme.Of(c)
		t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
		var action func()
		switch {
		case !pk.Installed && pk.Installable:
			action = func() {
				kit.PrimaryBusy(c, t("market_install"), false, s.Busy[BusyPackage+pk.ID]).Key("primary").Style(style.Height(28)).OnClick(func() {
					if s.PackageActions != nil && s.PackageActions.MarketPlugin != nil {
						s.PackageActions.MarketPlugin(pk.ID)
						return
					}
					notice(c)
				})
			}
		case Update(pk):
			action = func() {
				kit.PrimaryBusy(c, t("market_update"), false, s.Busy[BusyPackage+pk.ID]).Key("primary").Style(style.Height(28)).OnClick(func() {
					if s.PackageActions != nil && s.PackageActions.Update != nil {
						s.PackageActions.Update([]string{pk.ID})
						return
					}
					notice(c)
				})
			}
		}
		summary(c, pk.Name, pk.Description, func() { IconTile(c, pk.Name, pk.Icon, pk.Tint, icons.Puzzle, 48) }, action)
		if msg := compatibility(c, pk); msg != "" {
			ui.Row().Key("required").Style(style.Gap(8)).Children(func() {
				ui.Text(msg).Style(style.FontSize(kit.RowFont), style.Grow(1), style.TextColor(p.MutedForeground))
				if pk.Requires == "" {
					return
				}
				kit.Secondary(c, t("plugins_update_sailry")).Key("sailry").Style(style.Height(28)).OnClick(func() {
					if s.PackageActions != nil && s.PackageActions.About != nil {
						s.PackageActions.About()
						return
					}
					notice(c)
				})
			})
		}
		if d.Load.Loading {
			detailsSkeleton(c)
			return
		}
		tabs := []string{t("market_details_overview"), t("market_details_versions")}
		if d.Tab < 0 || d.Tab >= len(tabs) {
			d.Tab = 0
		}
		kit.Segmented(c, "tabs", bind(&d.Tab, s.Refresh), tabs, kit.SegmentedProps{Block: true}).Label(t("market_plugin_details"))
		switch d.Tab {
		case 0:
			installed := pk.Version
			if installed == "" {
				installed = t("market_details_latest")
			}
			host := pk.Host
			if host == "" {
				host = "local_host_name"
			}
			hostLabel := host
			if host == "local_host_name" || host == "composer_host_local" {
				hostLabel = t("local_host_name")
			}
			rows := [][2]string{{t("market_details_version"), installed}, {t("market_details_source"), t(pk.Source)}}
			if !s.HideHosts {
				rows = append(rows, [2]string{t("market_details_host"), hostLabel})
			}
			if pk.Official && pk.Installed {
				following := t("plugins_following_versions")
				if pk.Pinned {
					following = t("plugins_fixed_version", "version", pk.Version)
				}
				rows = append(rows, [2]string{t("plugins_version_updates"), following})
			}
			facts(c, rows)
			type featureGroup struct {
				key   string
				icon  *ui.SVG
				items []string
			}
			allGroups := []featureGroup{
				{key: "market_details_tools", icon: icons.Settings2, items: tools()},
				{key: "market_details_skills", icon: icons.BookOpen, items: skills()},
				{key: "market_details_mcp", icon: icons.Network, items: mcp()},
			}
			var groups []featureGroup
			for _, g := range allGroups {
				if len(g.items) > 0 {
					groups = append(groups, g)
				}
			}
			if len(groups) > 0 {
				ui.Column().Key("contents-section").Style(style.Gap(8)).Children(func() {
					ui.Text(t("market_details_contents")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					ui.Column().Key("contents").Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.RadiusLg)).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
						for _, g := range groups {
							ui.Column().Key(g.key).Style(style.Padding(10, 12), style.Gap(8)).Children(func() {
								ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									ui.Icon(g.icon).Style(style.FontSize(16), style.TextColor(p.MutedForeground))
									ui.Text(t(g.key)).Style(style.FontSize(kit.RowFont), style.Grow(1))
									ui.Textf("%d", len(g.items)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
								})
								ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
									for _, item := range g.items {
										ui.Text(item).Key(item).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.Padding(3, 8), style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.Radius))
									}
								})
							})
						}
					})
				})
			}
			ui.Column().Key("permissions-section").Style(style.Gap(8)).Children(func() {
				ui.Text(t("market_details_permissions")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
				ui.Column().Key("permissions").Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.RadiusLg)).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
					if len(permissions()) == 0 {
						ui.Row().Key("none").Style(style.Padding(10, 12)).Children(func() {
							ui.Text(t("market_details_permission_none")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
						})
						return
					}
					for _, k := range permissions() {
						ui.Row().Key(k).Style(style.Gap(10), style.Padding(10, 12), style.Align(style.Center)).Children(func() {
							ui.Icon(icons.Shield).Style(style.FontSize(16), style.TextColor(p.MutedForeground))
							ui.Text(t(k)).Style(style.FontSize(kit.RowFont), style.Grow(1), style.Shrink(1))
						})
					}
				})
			})
		case 1:
			pluginVersions(c, s, read)
		}
	})
}

func pluginVersions(c *ui.Context, s *State, read func() *preview.Package) {
	type release struct {
		id, name, version, marketVersion, latest, notes string
		installed, pinned, official, update, busy       bool
	}
	current := ObserveValue(s.Model, func() release {
		p := read()
		return release{p.ID, p.Name, p.Version, p.MarketVersion, p.Latest, p.Notes,
			p.Installed, p.Pinned, p.Official, Update(p), s.Busy[BusyPackage+p.ID]}
	})
	versions := ObserveRows(s.Model, func() []preview.PackageVersion { return read().Versions })
	permissions := ObserveRows(s.Model, func() []string { return read().AddedPermissions })
	ui.Dynamic(func() {
		if current().id == "" {
			return
		}
		record := *read()
		record.Versions, record.AddedPermissions = versions(), permissions()
		pk := &record
		// Retire pending confirmation if release availability or permissions change.
		versionToInstall := ui.NewSignal("")
		p := theme.Of(c)
		t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
		busy := s.Busy[BusyPackage+pk.ID]
		list := ui.Column().Key("versions")

		list.Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.RadiusLg)).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
			for i, version := range pk.Versions {
				ui.Column().Key(version.Version).Children(func() {
					current := pk.Installed && version.Version == pk.Version
					ui.Row().Style(style.Gap(8), style.Padding(10, 12)).Children(func() {
						ui.Text(version.Version).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.Grow(1))
						if version.Version == pk.MarketVersion || !pk.Official && i == 0 {
							kit.Badge(c, t("market_details_latest"), kit.Info)
						}
						if current {
							kit.Badge(c, t("plugins_version_current"), kit.Positive)
							if pk.Pinned {
								kit.Badge(c, t("plugins_version_pinned"), kit.Neutral)
							}
						}
						if pk.Official && !current {
							label := "market_install"
							if pk.Installed {
								label = "plugins_switch_version"
							}
							if busy {
								kit.BusyAction(c, t(label)+" "+version.Version).Key("install")
							} else {
								kit.Action(c, icons.Download, t(label)+" "+version.Version, !version.Compatible || version.Withdrawn).Key("install").OnClick(func() {
									versionToInstall.Set(version.Version)
								})
							}
						}
					})
					if pk.Official {
						ui.Row().Key("compatibility").Style(style.Padding(0, 12, 8, 12), style.Gap(8)).Children(func() {
							if version.Withdrawn {
								kit.Badge(c, t("plugins_version_withdrawn"), kit.Caution)
							}
							status := t("market_details_unsupported")
							switch {
							case version.Compatible:
								status = t("plugins_version_compatible")
							case version.Requires != "":
								status = t("plugins_requires_sailry", "version", version.Requires)
							case version.Unsupported != "":
								status = t("plugins_version_unsupported", "reason", version.Unsupported)
							}
							ui.Text(status).Style(style.FontSize(kit.CaptionFont), style.Grow(1), style.Shrink(1), style.TextColor(p.MutedForeground))
						})
					}
					notes := version.Notes
					if !pk.Official && i == 0 && notes == "" {
						notes = pk.Notes
					}
					releaseNotes(c, notes)
					if Update(pk) && version.Version == pk.Latest {
						addedPermissions(c, pk)
					}
				})
			}
		})
		ui.Dynamic(func() {
			if target := versionToInstall.Get(); target != "" {
				open := true
				action := t("market_install")
				if pk.Installed {
					action = t("plugins_switch_version")
				}
				Confirm(c, "confirm-version", &open, action+" "+target, t("plugins_switch_version_prompt", "name", pk.Name, "version", target), action, func(yes bool) {
					versionToInstall.Set("")
					if !yes {
						return
					}
					if s.PackageActions != nil && s.PackageActions.PluginVersion != nil {
						s.PackageActions.PluginVersion(pk.ID, target)
					} else {
						notice(c)
					}
				})
			}
		})
	})
}

// MarketAction is a card's action: install, installed or update.
func MarketAction(installed, update bool) string {
	switch {
	case !installed:
		return "market_install"
	case update:
		return "market_update"
	}
	return "market_installed"
}

// themeAction is a theme's action: Apply an installed theme, Install or
// Update one, or In use.
func themeAction(c *ui.Context, m *Model, th *preview.MarketTheme) {
	action := MarketAction(th.Installed, th.Update)
	switch {
	case th.Current:
		action = "market_theme_current"
	case th.Installed && !th.Update:
		action = "market_theme_apply"
	}
	label := i18n.T(c, action)
	if action == "market_theme_current" {
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
		return
	}
	kit.SecondaryBusy(c, label, m.Busy[BusyPackage+th.ID]).Key("theme-action").Style(style.Height(28)).OnClick(func() {
		if m.PackageActions != nil && m.PackageActions.Theme != nil {
			m.PackageActions.Theme(th.ID)
			return
		}
		notice(c)
	})
}
