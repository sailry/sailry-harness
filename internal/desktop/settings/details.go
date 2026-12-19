//go:build !mygo1

package settings

import (
	"fmt"

	format "github.com/egoist/mygo/i18n"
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
	s.Details = &Detail{Kind: kind, ID: id}
	s.Details.Load.Start()
	if s.Live && s.PackageActions != nil && s.PackageActions.LoadDetails != nil {
		detail := s.Details
		s.PackageActions.LoadDetails(kind, id, func(failure, reason string) {
			if s.Details == detail {
				detail.Load.Loading, detail.Load.Loaded = false, failure == ""
				detail.failure, detail.reason = failure, reason
			}
		})
	}
}

// CloseDetails closes the details page (CloseDetails).
func (s *State) CloseDetails() { s.Details = nil }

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
	if s.Details == nil {
		return ""
	}
	return i18n.T(c, map[DetailKind]string{DetailPlugin: "market_plugin_details", DetailSkill: "market_skill_details", DetailTheme: "market_theme_details", DetailBot: "market_bot_details"}[s.Details.Kind])
}

// DetailsPanel draws the details page in the right column: the item's
// summary and content. Its title is the window header's (DetailsTitle), and
// the header's fold toggle closes it.
func DetailsPanel(c *ui.Context, s *State) {
	d := s.Details
	if d == nil {
		return
	}
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	if !s.Live && d.Load.Advance(c.Now()) {
		c.After(preview.Tick)
	}
	ui.Column(c.Key("extension-details")).Fill().MinWidth(0).Children(func() {
		ui.Scroll(c.Key(d.ID)).Grow(1).Shrink(1).Children(func() {
			ui.Column(c).Padding(20, 28, 28, 28).Gap(20).MinWidth(0).Children(func() {
				switch d.Kind {
				case DetailPlugin:
					if pk := s.pkg(d.ID); pk != nil {
						pluginDetails(c, s, pk, d)
					}
				case DetailSkill:
					skillDetails(c, s, d)
				case DetailTheme:
					if th := s.theme(d.ID); th != nil {
						summary(c, th.Name, th.Description, func() { kit.Tile(c, th.Name, icons.Palette) }, func() { themeAction(c, s.Model, th) })
						if d.Load.Loading {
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
					}
				case DetailBot:
					botDetails(c, s, d)
				}
			})
		})
	}).TextColor(p.Foreground)
}

func botDetails(c *ui.Context, s *State, d *Detail) {
	bot := s.marketBot(d.ID)
	if bot == nil {
		return
	}
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	busy := s.Busy[BusyPackage+"bot:"+bot.ID]
	action := func() {
		install := func(duplicate bool) {
			if s.PackageActions != nil && s.PackageActions.MarketBot != nil {
				s.PackageActions.MarketBot(bot.ID, duplicate)
				return
			}
			kit.PreviewNotice(c)
		}
		ui.Row(c.Key("bot-actions")).Gap(8).AlignItems(ui.Center).Children(func() {
			switch {
			case !bot.Installed:
				kit.PrimaryBusy(c.Key("install"), t("market_bot_add"), busy, busy).OnClick(func() { install(false) })
			case bot.Update:
				kit.PrimaryBusy(c.Key("update"), t("market_update"), busy, busy).OnClick(func() { install(false) })
				kit.Secondary(c.Key("copy"), t("market_bot_add_copy")).Disabled(busy).OnClick(func() { install(true) })
			default:
				kit.Secondary(c.Key("copy"), t("market_bot_add_copy")).Disabled(busy).OnClick(func() { install(true) })
			}
		})
	}
	summary(c, bot.Name, bot.Description, func() { kit.RoleAvatar(c, bot.ID, bot.Avatar, 44) }, action)
	if d.Load.Loading {
		detailsSkeleton(c)
		return
	}
	facts(c, [][2]string{
		{t("appearance_identifier"), bot.ID},
		{t("market_details_version"), "v" + bot.Version},
		{t("market_bot_private_skills"), fmt.Sprintf("%d", len(bot.Skills))},
	})
	if bot.Instructions != "" {
		ui.Column(c.Key("instructions-section")).FillWidth().Gap(8).Children(func() {
			ui.Text(c, t("market_bot_prompt")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			kit.Markdown(c.Key("instructions"), bot.Instructions, kit.MarkdownProps{})
		})
	}
	if len(bot.Skills) > 0 {
		ui.Column(c.Key("skills-section")).FillWidth().Gap(10).Children(func() {
			ui.Text(c, t("market_bot_private_skills")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			for _, sk := range bot.Skills {
				ui.Column(c.Key(sk.ID)).FillWidth().Padding(12).Gap(6).Radius(p.Radius).Border(1, p.Border).Background(p.Surface).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icons.BookOpen).FontSize(14).TextColor(p.MutedForeground)
						ui.Text(c, sk.Name).FontSize(kit.RowFont).SingleLine()
					})
					if sk.Description != "" {
						ui.Text(c, sk.Description).FontSize(kit.RowFont).TextColor(p.MutedForeground).FillWidth()
					}
				})
			}
		})
	}
}

// compactCount is a count in the locale's short compact notation with at
// most one fraction digit: 950, 1.2K, 12.3K and 4.4M in English, 1.2万 and
// 3.4亿 in Simplified Chinese, 1.2萬 in Traditional Chinese.
func compactCount(locale string, n uint64) string {
	return format.FormatNumber(i18n.Match(locale), n, format.NumberOptions{Notation: format.CompactShort, MaxFractionDigits: 1})
}

func skillDetails(c *ui.Context, s *State, d *Detail) {
	skill := s.Skill(d.ID)
	if skill != nil {
		summaryClamped(c, skill.Name, skill.Description, true, func() { kit.Tile(c, skill.Name, icons.Bot) }, nil)
	}
	if d.Load.Loading {
		detailsSkeleton(c)
		return
	}
	if skill != nil {
		rows := [][2]string{{i18n.T(c, "market_details_source"), SkillSource(c, skill)}}
		// Installed skills may not carry the catalog's optional counts.
		for _, entry := range s.MarketSkills {
			if entry.ID != skill.ID {
				continue
			}
			for _, stat := range []struct {
				key   string
				count *uint64
			}{{"market_installs", entry.Installs}, {"market_stars", entry.Stars}} {
				if stat.count != nil {
					if label, ok := i18n.Lookup(c, stat.key); ok {
						rows = append(rows, [2]string{label, compactCount(c.Locale(), *stat.count)})
					}
				}
			}
			break
		}
		facts(c, rows)
	}
	if d.failure != "" {
		kit.Result(c.Key("document-failed"), kit.ResultProps{Status: kit.ResultError, Title: i18n.T(c, d.failure), SubTitle: d.reason, Card: true, Extra: func() {
			kit.Secondary(c.Key("retry"), i18n.T(c, "settings_retry")).OnClick(func() { s.ShowDetails(DetailSkill, d.ID) })
		}})
	}
	if skill != nil && skill.Content != "" {
		kit.Markdown(c.Key("document"), skill.Content, kit.MarkdownProps{})
	}
}

// detailsSkeleton holds the details' content while they load: a two-thirds
// title line, four lines, the last three-quarters wide, and a 96 DIP block.
func detailsSkeleton(c *ui.Context) {
	ui.Column(c.Key("details-skeleton")).FillWidth().MinWidth(0).Gap(20).Busy(true).Children(func() {
		kit.Skeleton(c, kit.SkeletonProps{Height: 24}).WidthPercent(200.0 / 3)
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			for i := range 4 {
				line := kit.Skeleton(c.Key(i), kit.SkeletonProps{Height: 16})
				if i == 3 {
					line.WidthPercent(75)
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
	ui.Row(c.Key("summary")).Gap(12).MinWidth(0).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Size(56, 56).Shrink(0).Center().Children(tile)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(kit.PageTitleFont).SingleLine()
			if description != "" {
				desc := ui.Text(c, description).FontSize(kit.RowFont).TextColor(p.MutedForeground)
				if singleLineDesc {
					desc.SingleLine().Ellipsis("…")
				}
			}
		})
		if action != nil {
			ui.Row(c).Shrink(0).Children(action)
		}
	})
}

// facts are details rows of a label and a value in a bordered box.
func facts(c *ui.Context, rows [][2]string) {
	p := theme.Of(c)
	ui.Column(c.Key("facts")).Border(1, p.Border).Radius(p.RadiusLg).Dividers(1, p.Border).Children(func() {
		for i, r := range rows {
			ui.Row(c.Key(i)).Gap(12).Padding(10, 12).Children(func() {
				ui.Text(c, r[0]).FontSize(kit.RowFont).Width(96).Shrink(0).TextColor(p.MutedForeground)
				ui.Text(c, r[1]).FontSize(kit.RowFont).Grow(1).Shrink(1).MinWidth(0).Selectable()
			})
		}
	})
}

// pluginDetails is the summary with Install or Update, what the plugin needs,
// its tabs and their content.
func pluginDetails(c *ui.Context, s *State, pk *preview.Package, d *Detail) {
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	var action func()
	switch {
	case !pk.Installed && pk.Installable:
		action = func() {
			kit.PrimaryBusy(c.Key("primary"), t("market_install"), false, s.Busy[BusyPackage+pk.ID]).Height(28).OnClick(func() {
				if s.PackageActions != nil && s.PackageActions.MarketPlugin != nil {
					s.PackageActions.MarketPlugin(pk.ID)
					return
				}
				notice(c)
			})
		}
	case Update(pk):
		action = func() {
			kit.PrimaryBusy(c.Key("primary"), t("market_update"), false, s.Busy[BusyPackage+pk.ID]).Height(28).OnClick(func() {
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
		ui.Row(c.Key("required")).Gap(8).Children(func() {
			ui.Text(c, msg).FontSize(kit.RowFont).Grow(1).TextColor(p.MutedForeground)
			if pk.Requires == "" {
				return
			}
			kit.Secondary(c.Key("sailry"), t("plugins_update_sailry")).Height(28).OnClick(func() {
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
	kit.Segmented(c, "tabs", &d.Tab, tabs, kit.SegmentedProps{Block: true}).Label(t("market_plugin_details"))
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
			{key: "market_details_tools", icon: icons.Settings2, items: pk.Tools},
			{key: "market_details_skills", icon: icons.BookOpen, items: pk.Skills},
			{key: "market_details_mcp", icon: icons.Network, items: pk.MCP},
		}
		var groups []featureGroup
		for _, g := range allGroups {
			if len(g.items) > 0 {
				groups = append(groups, g)
			}
		}
		if len(groups) > 0 {
			ui.Column(c.Key("contents-section")).Gap(8).Children(func() {
				ui.Text(c, t("market_details_contents")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
				ui.Column(c.Key("contents")).Border(1, p.Border).Radius(p.RadiusLg).Dividers(1, p.Border).Children(func() {
					for _, g := range groups {
						ui.Column(c.Key(g.key)).Padding(10, 12).Gap(8).Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, g.icon).FontSize(16).TextColor(p.MutedForeground)
								ui.Text(c, t(g.key)).FontSize(kit.RowFont).Grow(1)
								ui.Textf(c, "%d", len(g.items)).FontSize(kit.RowFont).TextColor(p.MutedForeground)
							})
							ui.Row(c).Wrap().Gap(6).Children(func() {
								for _, item := range g.items {
									ui.Text(c.Key(item), item).FontSize(kit.RowFont).Font("monospace").Padding(3, 8).Border(1, p.Border).Radius(p.Radius)
								}
							})
						})
					}
				})
			})
		}
		ui.Column(c.Key("permissions-section")).Gap(8).Children(func() {
			ui.Text(c, t("market_details_permissions")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			ui.Column(c.Key("permissions")).Border(1, p.Border).Radius(p.RadiusLg).Dividers(1, p.Border).Children(func() {
				if len(pk.Permissions) == 0 {
					ui.Row(c.Key("none")).Padding(10, 12).Children(func() {
						ui.Text(c, t("market_details_permission_none")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					})
					return
				}
				for _, k := range pk.Permissions {
					ui.Row(c.Key(k)).Gap(10).Padding(10, 12).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icons.Shield).FontSize(16).TextColor(p.MutedForeground)
						ui.Text(c, t(k)).FontSize(kit.RowFont).Grow(1).Shrink(1)
					})
				}
			})
		})
	case 1:
		pluginVersions(c, s, pk)
	}
}

func pluginVersions(c *ui.Context, s *State, pk *preview.Package) {
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	busy := s.Busy[BusyPackage+pk.ID]
	list := ui.Column(c.Key("versions"))
	// target is the version a press asks to install or switch to, until
	// its confirmation closes.
	target := ui.Local(list, "target", func() string { return "" })
	list.Border(1, p.Border).Radius(p.RadiusLg).Dividers(1, p.Border).Children(func() {
		for i, version := range pk.Versions {
			ui.Column(c.Key(version.Version)).Children(func() {
				current := pk.Installed && version.Version == pk.Version
				ui.Row(c).Gap(8).Padding(10, 12).Children(func() {
					ui.Text(c, version.Version).FontSize(kit.RowFont).Font("monospace").Grow(1)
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
							kit.BusyAction(c.Key("install"), t(label)+" "+version.Version)
						} else {
							kit.Action(c.Key("install"), icons.Download, t(label)+" "+version.Version, !version.Compatible || version.Withdrawn).OnClick(func() {
								*target = version.Version
							})
						}
					}
				})
				if pk.Official {
					ui.Row(c.Key("compatibility")).Padding(0, 12, 8, 12).Gap(8).Children(func() {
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
						ui.Text(c, status).FontSize(kit.CaptionFont).Grow(1).Shrink(1).TextColor(p.MutedForeground)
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
	if *target != "" {
		open := true
		action := t("market_install")
		if pk.Installed {
			action = t("plugins_switch_version")
		}
		if Confirm(c, "confirm-version", &open, action+" "+*target, t("plugins_switch_version_prompt", "name", pk.Name, "version", *target), action) {
			if s.PackageActions != nil && s.PackageActions.PluginVersion != nil {
				s.PackageActions.PluginVersion(pk.ID, *target)
			} else {
				notice(c)
			}
			*target = ""
		} else if !open {
			*target = ""
		}
	}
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
		ui.Text(c, label).FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground)
		return
	}
	kit.SecondaryBusy(c.Key("theme-action"), label, m.Busy[BusyPackage+th.ID]).Height(28).OnClick(func() {
		if m.PackageActions != nil && m.PackageActions.Theme != nil {
			m.PackageActions.Theme(th.ID)
			return
		}
		notice(c)
	})
}
