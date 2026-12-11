package desktop

import (
	"slices"
	"strings"

	format "github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Page contributes the market with renderer state owned by each window.
func Page() shell.NativePage {
	return shell.NativePage{
		Page:    shell.MarketPage,
		Feature: shell.Feature{ID: "page:settings_plugins", Icon: icons.Puzzle, Label: "market_title", Last: true, DefaultPinned: true},
		Usage:   protocol.FeatureUsePageMarket,
		Bind:    bindCatalog,
		Render: func(c *ui.Context, a *shell.App) {
			r := ui.Local(c.Root(), rendererKey{}, func() renderer { return renderer{} })
			r.render(c, a.Settings.MarketScope())
		},
		ExtensionDetails: true,
	}
}

type rendererKey struct{}

type renderer struct {
	scroll      ui.ScrollState
	end         settings.ScrollEnd
	width       float32
	category    string
	mode        int
	botCategory string
	installed   bool
	scope       *catalogScope
}

type catalogScope struct {
	node    string
	kind    int
	source  string
	offline bool
}

func (r *renderer) setScope(c *ui.Context, m settings.MarketScope) {
	kind := marketKindForTab(m.MarketKind)
	scope := catalogScope{
		kind:   m.MarketKind,
		source: m.ActiveSourceID(kind, c.Locale()),
	}
	if m.MarketKind != 2 {
		scope.node, scope.offline = m.Node, m.Offline
	}
	if r.scope == nil {
		r.scope = &scope
	} else if *r.scope != scope {
		m.CloseDetails()
		r.end = settings.ScrollEnd{}
		r.category = ""
		r.botCategory = ""
		*r.scope = scope
	}
}

func sourceSelect(c *ui.Context, key, title string, index *int, options []string) {
	var current string
	if *index >= 0 && *index < len(options) {
		current = options[*index]
	}
	trigger, changed := kit.Select(c.Key(key), "setting-"+title, title, &current, options, false)
	trigger.Width(132).MinWidth(0)
	if changed {
		if selected := slices.Index(options, current); selected >= 0 {
			*index = selected
		}
	}
}

type marketCategoryOption struct {
	id    string
	label string
}

func humanizeCategory(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "market_bot_category_")
	s = strings.TrimPrefix(s, "market_category_")
	if s == "" {
		return ""
	}
	for _, r := range s {
		if r > 0x7f {
			return s
		}
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	for i, part := range parts {
		if part == "" {
			continue
		}
		if part[0] >= 'a' && part[0] <= 'z' {
			parts[i] = string(part[0]-('a'-'A')) + part[1:]
		}
	}
	return strings.Join(parts, " ")
}

func hasCategoryOption(options []marketCategoryOption, id string) bool {
	for _, opt := range options {
		if opt.id == id {
			return true
		}
	}
	return false
}

func extractPluginCategories(c *ui.Context, rows []viewmodel.Package) []marketCategoryOption {
	seen := make(map[string]bool)
	var out []marketCategoryOption
	for _, x := range rows {
		cat := strings.TrimSpace(x.Category)
		if cat == "" || seen[cat] {
			continue
		}
		seen[cat] = true
		label := strings.TrimSpace(x.CategoryLabel)
		if label == "" {
			if translated, ok := i18n.Lookup(c, cat); ok {
				label = translated
			} else if translated, ok := i18n.Lookup(c, "market_category_"+cat); ok {
				label = translated
			} else {
				label = humanizeCategory(cat)
			}
		}
		out = append(out, marketCategoryOption{id: cat, label: label})
	}
	return out
}

func extractBotCategories(c *ui.Context, rows []viewmodel.MarketBot) []marketCategoryOption {
	seen := make(map[string]bool)
	var out []marketCategoryOption
	for _, x := range rows {
		cat := strings.TrimSpace(x.Category)
		if cat == "" || seen[cat] {
			continue
		}
		seen[cat] = true
		label := strings.TrimSpace(x.CategoryLabel)
		if label == "" {
			if translated, ok := i18n.Lookup(c, "market_bot_category_"+cat); ok {
				label = translated
			} else if translated, ok := i18n.Lookup(c, "market_category_"+cat); ok {
				label = translated
			} else {
				label = humanizeCategory(cat)
			}
		}
		out = append(out, marketCategoryOption{id: cat, label: label})
	}
	return out
}

// installedPackage is the installed package of a catalog entry.
func installedPackage(m settings.MarketScope, id string) *viewmodel.Package {
	for _, entry := range m.MarketPlugins {
		if entry.ID == id && entry.InstallName != "" {
			id = entry.InstallName
			break
		}
	}
	for i := range m.Packages {
		if m.Packages[i].ID == id && m.Packages[i].Installed {
			return &m.Packages[i]
		}
	}
	return nil
}

func (r *renderer) render(c *ui.Context, m settings.MarketScope) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	if !m.Live && m.MarketLoad.Advance(c.Now()) {
		c.After(preview.Tick)
	}
	ui.Scroll(c.Key("market")).Fill().TrackScroll(&r.scroll).Children(func() {
		page := ui.Column(c.Key("page")).FillWidth().MaxWidth(marketWidth).Margin(0, ui.Auto).Padding(24).Gap(20)
		// The cards' columns follow the width the page had in the last frame.
		r.width = page.LayoutBounds().W - 48
		page.Children(func() {
			ui.Text(c, t("market_title")).FontSize(kit.PageTitleFont)
			searchKeys := []string{"market_search_plugins", "market_search_skills", "market_search_themes", "market_search_bots"}
			search := searchKeys[0]
			if m.MarketKind >= 0 && m.MarketKind < len(searchKeys) {
				search = searchKeys[m.MarketKind]
			}
			offline := m.MarketKind != 2 && m.Offline
			ui.Row(c.Key("toolbar")).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
				kit.Segmented(c, "kind", &m.MarketKind, []string{t("market_plugins"), t("market_skills"), t("market_themes"), t("market_bots")}, kit.SegmentedProps{}).Label(t("market_kind")).Shrink(0)
				ui.Spacer(c)
				if !offline {
					ui.Row(c.Key("search")).Gap(8).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
						ui.SearchField(c.Key("query"), &m.MarketQuery).Placeholder(t(search)).Label(t(search)).Width(210).Shrink(1).MinWidth(120).OnSubmit(m.Retry)
						kind := marketKindForTab(m.MarketKind)
						sources := m.SourcesForKind(kind)
						if len(sources) > 1 {
							locale := c.Locale()
							activeID := m.ActiveSourceID(kind, locale)
							selectedIdx := 0
							labels := make([]string, len(sources))
							for i, src := range sources {
								labels[i] = protocol.LocalizedMarketSourceLabel(src, locale)
								if src.ID == activeID {
									selectedIdx = i
								}
							}
							prev := selectedIdx
							sourceSelect(c, "source-"+string(kind), t("market_details_source"), &selectedIdx, labels)
							if selectedIdx != prev && selectedIdx >= 0 && selectedIdx < len(sources) {
								m.SelectSource(kind, sources[selectedIdx].ID)
							}
						}
					})
				}
			})
			if offline {
				r.setScope(c, m)
				kit.Result(c, kit.ResultProps{Title: t("connections_offline"), Card: true})
				return
			}
			r.setScope(c, m)
			r.filters(c, m)
			if m.MarketKind == 2 || m.MarketKind == 3 || m.MarketLoad.Loading {
				r.end = settings.ScrollEnd{}
			}
			switch {
			case m.MarketLoad.Loading:
				r.skeleton(c)
			case m.MarketKind == 0:
				rows := r.plugins(c, m)
				r.pagination(c, m, rows)
			case m.MarketKind == 1:
				rows := r.skills(c, m)
				r.pagination(c, m, rows)
			case m.MarketKind == 3:
				r.bots(c, m)
			default:
				r.themes(c, m)
			}
		})
	})
}

// filters shows category or theme mode chips and the installed-only filter.
func (r *renderer) filters(c *ui.Context, m settings.MarketScope) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	p := theme.Of(c)
	chip := func(key, label string, on bool, pick func()) {
		b := kit.Ghost(c.Key(key), label, on).Height(28).PaddingX(10).Radius(999).Border(1, p.Border)
		b.Children(func() { ui.Text(c, label).FontSize(kit.RowFont) }).OnClick(pick)
	}
	ui.Row(c.Key("filters")).Wrap().Gap(6).Children(func() {
		switch m.MarketKind {
		case 0:
			cats := extractPluginCategories(c, m.MarketPlugins)
			if r.category != "" && !hasCategoryOption(cats, r.category) {
				r.category = ""
			}
			if len(cats) > 0 {
				chip("all-chip", t("market_all"), r.category == "", func() { r.category = "" })
				for _, cat := range cats {
					cat := cat
					chip(cat.id+"-chip", cat.label, r.category == cat.id, func() { r.category = cat.id })
				}
			}
		case 2:
			for i, k := range []string{"market_all", "market_theme_dark", "market_theme_light"} {
				chip(k, t(k), r.mode == i, func() { r.mode = i })
			}
		case 3:
			cats := extractBotCategories(c, m.MarketBots)
			if r.botCategory != "" && !hasCategoryOption(cats, r.botCategory) {
				r.botCategory = ""
			}
			if len(cats) > 0 {
				chip("bot-cat-all", t("market_all"), r.botCategory == "", func() { r.botCategory = "" })
				for _, cat := range cats {
					cat := cat
					chip("bot-cat-"+cat.id, cat.label, r.botCategory == cat.id, func() { r.botCategory = cat.id })
				}
			}
		}
		ui.Spacer(c)
		if m.MarketKind != 1 {
			ui.Checkbox(c.Key("installed"), &r.installed, t("market_installed_only"))
		}
	})
}

// marketMatch reports whether a card shows for the preview's query. The
// live catalog is searched by its request, so a live card always shows and
// its text is not joined each frame.
func marketMatch(m settings.MarketScope, name, description string) bool {
	return m.Live || marketQueryMatch(m.MarketQuery, name+" "+description)
}

func marketQueryMatch(q, text string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	return q == "" || strings.Contains(strings.ToLower(text), q)
}

// marketEmpty shows the empty state or a retry when the catalog failed.
func marketEmpty(c *ui.Context, m settings.MarketScope, icon *ui.SVG, none, failed string) {
	props := kit.ResultProps{Icon: icon, Title: i18n.T(c, none), Card: true}
	if m.Live {
		switch {
		case m.MarketFailed || m.MarketPagingFailed:
			props.Icon, props.Status, props.Title = nil, kit.ResultError, i18n.T(c, failed)
			props.Extra = func() { marketRetry(c, m) }
		case m.MarketMore || m.MarketPaging:
			return
		}
	}
	kit.Result(c, props)
}

func marketRetry(c *ui.Context, m settings.MarketScope) {
	retry := m.Retry
	if m.MarketPagingFailed {
		retry = m.More
	}
	ui.Row(c.Key("market-retry")).Justify(ui.Center).Children(func() {
		kit.Secondary(c.Key("retry"), i18n.T(c, "settings_retry")).Disabled(retry == nil || m.Busy(settings.BusyMarket)).OnClick(retry)
	})
}

func (r *renderer) pagination(c *ui.Context, m settings.MarketScope, rows int) {
	if !m.Live {
		return
	}
	if m.More != nil && m.MarketMore && !m.MarketPagingFailed && !m.Busy(settings.BusyMarket) && r.end.Reached(c, &r.scroll, rows) {
		m.More()
	}
	if m.MarketPaging || m.MarketMore && !m.MarketPagingFailed {
		ui.Row(c.Key("more")).Height(24).Center().Busy(m.MarketPaging).Children(func() {
			if m.MarketPaging {
				kit.Loader(c, 16)
			}
		})
	}
}

// The market is up to marketWidth wide, room for three cards of at least
// marketCardWidth or four theme previews of at least marketThemeWidth.
const (
	marketWidth      = 1120
	marketCardWidth  = 320
	marketThemeWidth = 240
	marketGap        = 12
)

// grid fits as many columns of the minimum width as the page holds.
func (r *renderer) grid(c *ui.Context, least float32, cards func()) ui.Element {
	columns := 2
	if r.width > 0 {
		columns = max(1, int((r.width+marketGap)/(least+marketGap)))
	}
	return ui.Grid(c.Key("cards")).Columns(columns).Gap(marketGap).FillWidth().Children(cards)
}

// marketCard is a 76 DIP bordered card of the item's summary and its action.
func marketCard(c *ui.Context, key, title, desc string, tile func(), action string, busy bool, open, act func()) {
	p := theme.Of(c)
	card := kit.Frost(c, ui.Row(c.Key(key)).Height(76).MinWidth(0).PaddingX(16).Gap(12).Radius(p.RadiusLg).Border(1, p.Border), p.Surface, kit.CardTint)
	if card.Hovered() {
		card.Background(p.Hover)
	}
	card.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Label(title).Grow(1).Shrink(1).MinWidth(0).Gap(12).Justify(ui.Start).Cursor(ui.CursorPointer).OnClick(open)
		b.Children(func() {
			ui.Row(c).Shrink(0).Children(tile)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
				ui.Text(c, title).FontSize(kit.RowFont).SingleLine()
				ui.Text(c, desc).FontSize(kit.RowFont).SingleLine().TextColor(p.MutedForeground)
			})
		})
		// The action is an icon: install or update, the spinner while it
		// runs, and a check that takes no press once installed.
		label := i18n.T(c, action)
		switch {
		case busy:
			kit.BusyAction(c.Key("action"), label)
		case action == "market_installed" || action == "market_theme_current":
			kit.Action(c.Key("action"), icons.Check, label, true)
		case action == "market_install":
			kit.Action(c.Key("action"), icons.Download, label, act == nil).OnClick(act)
		case action == "market_update":
			kit.Action(c.Key("action"), icons.ArrowUp, label, act == nil).OnClick(act)
		default:
			kit.SecondaryBusy(c.Key("action"), label, busy).Height(28).Shrink(0).Disabled(act == nil).OnClick(act)
		}
	})
}

// skeleton holds the cards' place while the catalog loads: six bordered
// 76 DIP cards of a 40 DIP tile, a half-width title and a full-width line.
func (r *renderer) skeleton(c *ui.Context) {
	p := theme.Of(c)
	r.grid(c, marketCardWidth, func() {
		for i := range 6 {
			ui.Row(c.Key(i)).Height(76).MinWidth(0).PaddingX(16).Gap(12).Radius(p.RadiusLg).Border(1, p.Border).Children(func() {
				kit.Skeleton(c, kit.SkeletonProps{Width: 40, Height: 40})
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
					kit.Skeleton(c, kit.SkeletonProps{Height: 16}).WidthPercent(50)
					kit.Skeleton(c, kit.SkeletonProps{Height: 12})
				})
			})
		}
	}).Busy(true)
}

func (r *renderer) plugins(c *ui.Context, m settings.MarketScope) int {
	if r.category != "" && !hasCategoryOption(extractPluginCategories(c, m.MarketPlugins), r.category) {
		r.category = ""
	}
	var shown []*viewmodel.Package
	for i := range m.MarketPlugins {
		x := &m.MarketPlugins[i]
		installed := installedPackage(m, x.ID) != nil
		if !marketMatch(m, x.Name, x.Description) ||
			r.category != "" && x.Category != r.category || r.installed && !installed {
			continue
		}
		shown = append(shown, x)
	}
	if len(shown) == 0 {
		marketEmpty(c, m, icons.Puzzle, "plugins_none", "unavailable")
		return 0
	}
	r.grid(c, marketCardWidth, func() {
		for _, x := range shown {
			inst := installedPackage(m, x.ID)
			action := settings.MarketAction(inst != nil, inst != nil && settings.Update(inst))
			// The source is the filter above the cards, not repeated on each.
			desc := x.Description
			var install func()
			if inst == nil && x.Installable || inst != nil && settings.Update(inst) {
				install = func() {
					if m.Plugin != nil {
						m.Plugin(x.ID)
						return
					}
					kit.PreviewNotice(c)
				}
			}
			marketCard(c, x.ID, x.Name, desc, func() { settings.IconTile(c, x.Name, x.Icon, x.Tint, icons.Puzzle, kit.TileSize) }, action, m.Busy(settings.BusyPackage+x.ID),
				func() { m.ShowDetails(settings.DetailPlugin, x.ID) }, install)
		}
	})
	if m.Live && (m.MarketFailed || m.MarketPagingFailed) {
		marketRetry(c, m)
	}
	return len(shown)
}

func (r *renderer) skills(c *ui.Context, m settings.MarketScope) int {
	// Preview fixtures use catalog URLs as origins. Live sources are selected
	// by the request, since a live origin names the repository or publisher.
	var previewOrigin string
	if !m.Live {
		switch m.ActiveSourceID(protocol.MarketKindSkills, c.Locale()) {
		case "skills_sh":
			previewOrigin = "skills.sh/"
		case "skillhub":
			previewOrigin = "skillhub.cn/"
		}
	}
	var shown []*viewmodel.Skill
	for i := range m.MarketSkills {
		x := &m.MarketSkills[i]
		if previewOrigin != "" && !strings.HasPrefix(x.Origin, previewOrigin) {
			continue
		}
		if marketMatch(m, x.Name, x.Description) {
			shown = append(shown, x)
		}
	}
	if len(shown) == 0 {
		marketEmpty(c, m, icons.Bot, "skills_no_matches", "skill_catalog_load_failed")
		return 0
	}
	r.grid(c, marketCardWidth, func() {
		for _, x := range shown {
			installed := x.Installed
			for _, y := range m.Skills {
				installed = installed || y.ID == x.ID
			}
			marketSkillCard(c, m, x, settings.MarketAction(installed, x.Update))
		}
	})
	if m.Live && (m.MarketFailed || m.MarketPagingFailed) {
		marketRetry(c, m)
	}
	return len(shown)
}

// marketSkillCard is a catalog skill as a card: the publisher's or the skill's
// picture beside the publisher and the name, the directory's verified mark,
// two lines of description, then the directory's counts with Details and the
// action. The publisher stands in for a directory without a description.
func marketSkillCard(c *ui.Context, m settings.MarketScope, x *viewmodel.Skill, action string) {
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	open := func() { m.ShowDetails(settings.DetailSkill, x.ID) }
	card := kit.Frost(c, ui.Column(c.Key(x.ID)).MinWidth(0).Padding(16).Gap(12).Radius(p.RadiusLg).Border(1, p.Border), p.Surface, kit.CardTint)
	if card.Hovered() {
		card.Background(p.Hover)
	}
	card.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Label(x.Name).FillWidth().MinWidth(0).Cursor(ui.CursorPointer).OnClick(open)
		b.Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Gap(10).Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					skillPicture(c, m, x, card)
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
						ui.Text(c, x.Name).FontSize(kit.RowFont).SingleLine().Ellipsis("…")
						publisher := x.Publisher
						if publisher == "" {
							publisher = x.Origin
						}
						if publisher != "" {
							ui.Text(c, publisher).FontSize(kit.CaptionFont).Font("monospace").TextColor(p.Description()).SingleLine().Ellipsis("…")
						}
					})
					if x.Verified {
						kit.Badge(c, t("market_verified"), kit.Positive).Shrink(0).AlignSelf(ui.Start)
					}
				})
				desc := strings.TrimSpace(x.Description)
				if desc == "" {
					desc = x.Origin
				}
				ui.Text(c, desc).FontSize(kit.RowFont).LineHeight(1.45).TextColor(p.MutedForeground).MaxLines(2).Height(42).FillWidth()
			})
		})
		ui.Row(c.Key("footer")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			count := func(icon *ui.SVG, label string, value *uint64) {
				if value == nil {
					return
				}
				text := compactCount(c.Locale(), *value)
				ui.Row(c.Key(label)).Gap(4).AlignItems(ui.Center).Label(label + " " + text).Children(func() {
					ui.Icon(c, icon).FontSize(13).TextColor(p.MutedForeground)
					ui.Text(c, text).FontSize(kit.CaptionFont).FontFeatures("tnum").TextColor(p.MutedForeground).SingleLine()
				})
			}
			count(icons.Download, t("market_installs"), x.Installs)
			count(icons.Star, t("market_stars"), x.Stars)
			ui.Spacer(c)
			kit.TextAction(c.Key("details"), t("market_details"), false).OnClick(open)
			label := t(action)
			switch {
			case m.Busy(settings.BusyPackage + x.ID):
				kit.PrimaryBusy(c.Key("action"), label, false, true).Height(28)
			case len(m.Roles) > 0 && m.InstallSkillToBot != nil:
				kit.MenuButton(c.Key("install-menu"), "skill-install-menu/"+x.ID, func(btn ui.Element) {
					if action == "market_installed" {
						kit.Subtle(c, btn, kit.SubtleProps{Text: label, Icon: icons.Check, Color: p.MutedForeground})
					} else {
						kit.Subtle(c, btn, kit.SubtleProps{Text: label, Icon: icons.Download, Color: p.Primary})
					}
				}, func(menu *kit.Menu) {
					globalLabel := t("market_install_global")
					if action == "market_update" {
						globalLabel = t("market_update")
					}
					if menu.Item(globalLabel).Icon(icons.Web).Checked(action == "market_installed").Disabled(action == "market_installed").Chosen() {
						if m.Skill != nil {
							m.Skill(x.ID)
						} else {
							kit.PreviewNotice(c)
						}
					}
					menu.Separator()
					for _, role := range m.Roles {
						r := role
						has := slices.ContainsFunc(r.BotSkills, func(sk viewmodel.RoleSkillSummary) bool {
							return strings.EqualFold(sk.ID, x.ID) || strings.EqualFold(sk.Name, x.Name)
						})
						if menu.Item(r.Name).Icon(icons.Bot).Checked(has).Disabled(has).Chosen() {
							m.InstallSkillToBot(x.ID, r.ID)
						}
					}
				}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, CheckRight: true})
			case action == "market_installed":
				ui.Text(c, label).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine()
			default:
				kit.PrimaryBusy(c.Key("action"), label, false, false).Height(28).OnClick(func() {
					if m.Skill != nil {
						m.Skill(x.ID)
						return
					}
					kit.PreviewNotice(c)
				})
			}
		})
	})
}

// skillPicture is the card's 36 DIP picture once fetched, else the tile.
func skillPicture(c *ui.Context, m settings.MarketScope, x *viewmodel.Skill, card ui.Element) {
	var bitmap *ui.Bitmap
	if x.Avatar != "" && m.Image != nil && card.InViewMargin(160) {
		bitmap = m.Image(x.Avatar)
	}
	if bitmap == nil {
		kit.Tile(c, x.Name, icons.Bot)
		return
	}
	p := theme.Of(c)
	ui.Row(c).Size(kit.TileSize, kit.TileSize).Shrink(0).Radius(kit.TileSize*11/36).Clip().Border(1, p.Border).Children(func() {
		ui.Image(c, bitmap).Size(kit.TileSize, kit.TileSize)
	})
}

// compactCount is a count in the locale's short compact notation with at
// most one fraction digit: 950, 1.2K, 12.3K and 4.4M in English, 1.2万 and
// 3.4亿 in Simplified Chinese, 1.2萬 in Traditional Chinese.
func compactCount(locale string, n uint64) string {
	return format.FormatNumber(i18n.Match(locale), n, format.NumberOptions{Notation: format.CompactShort, MaxFractionDigits: 1})
}

func (r *renderer) themes(c *ui.Context, m settings.MarketScope) {
	var shown []*viewmodel.MarketTheme
	for i := range m.Themes {
		x := &m.Themes[i]
		if !marketQueryMatch(m.MarketQuery, x.Name+" "+x.Description) || r.installed && !x.Installed ||
			r.mode == 1 && !x.Dark || r.mode == 2 && !x.Light {
			continue
		}
		shown = append(shown, x)
	}
	if len(shown) == 0 {
		kit.Result(c, kit.ResultProps{Icon: icons.Palette, Title: i18n.T(c, "market_no_themes"), Card: true})
		return
	}
	r.grid(c, marketThemeWidth, func() {
		for _, x := range shown {
			marketThemeCard(c, m, x)
		}
	})
}

// themeIconAction is a theme card's action as an icon: Install, Update or
// Apply, the spinner while it runs, and a disabled check for the theme in use.
func themeIconAction(c *ui.Context, m settings.MarketScope, x *viewmodel.MarketTheme) {
	icon, action := icons.Palette, "market_theme_apply"
	switch {
	case m.Busy(settings.BusyPackage + x.ID):
		kit.BusyAction(c.Key("theme-action"), i18n.T(c, settings.MarketAction(x.Installed, x.Update)))
		return
	case x.Current:
		kit.Action(c.Key("theme-action"), icons.CircleCheck, i18n.T(c, "market_theme_current"), true).TextColor(theme.Of(c).Success)
		return
	case !x.Installed:
		icon, action = icons.Download, "market_install"
	case x.Update:
		icon, action = icons.ArrowUp, "market_update"
	}
	kit.Action(c.Key("theme-action"), icon, i18n.T(c, action), false).OnClick(func() {
		if m.Theme != nil {
			m.Theme(x.ID)
			return
		}
		kit.PreviewNotice(c)
	})
}

// marketThemeCard is a catalog theme as its preview over its name and one
// line of description beside its icon action, like the Appearance gallery. A theme the Desktop
// holds no package of yet previews as a placeholder. A theme of one mode
// previews in that mode, else in the current one.
func marketThemeCard(c *ui.Context, m settings.MarketScope, x *viewmodel.MarketTheme) {
	p := theme.Of(c)
	dark := p.Dark
	if x.Dark != x.Light {
		dark = x.Dark
	}
	card := kit.Frost(c, ui.Column(c.Key(x.ID)).MinWidth(0).Radius(p.RadiusLg).Border(1, p.Border).Clip(), p.Surface, kit.CardTint)
	if card.Hovered() {
		card.Background(p.Hover)
	}
	card.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Label(x.Name).FillWidth().MinWidth(0).Cursor(ui.CursorPointer).OnClick(func() { m.ShowDetails(settings.DetailTheme, x.ID) })
		b.Children(func() {
			if pkg := theme.Find(x.ID); pkg.ID == x.ID {
				settings.ThemeMiniature(c, pkg, dark)
			} else {
				previewURL := x.LightPreviewURL
				if dark && x.DarkPreviewURL != "" {
					previewURL = x.DarkPreviewURL
				} else if previewURL == "" {
					previewURL = x.DarkPreviewURL
				}
				var bmp *ui.Bitmap
				if previewURL != "" && card.InViewMargin(200) {
					if m.ThemeImage != nil {
						bmp = m.ThemeImage(previewURL)
					} else if m.Image != nil {
						bmp = m.Image(previewURL)
					}
				}
				if bmp != nil {
					ui.Box(c).FillWidth().Height(settings.ThemePreviewHeight).Clip().Background(p.Muted.Alpha(0.5)).Draw(func(pt *ui.Painter, r ui.Rect) {
						paintCoverBitmap(pt, bmp, r)
					})
				} else {
					ui.Row(c).FillWidth().Height(settings.ThemePreviewHeight).Center().Background(p.Muted.Alpha(0.5)).Children(func() {
						ui.Icon(c, icons.Palette).FontSize(24).TextColor(p.MutedForeground)
					})
				}
			}
		})
		ui.Row(c.Key("body")).FillWidth().MinWidth(0).Padding(10, 8, 12, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
				ui.Text(c, x.Name).FontSize(kit.RowFont).SingleLine()
				ui.Text(c, x.Description).FontSize(kit.CaptionFont).TextColor(p.MutedForeground).SingleLine()
			})
			themeIconAction(c, m, x)
		})
	})
}

func paintCoverBitmap(pt *ui.Painter, b *ui.Bitmap, r ui.Rect) {
	if b == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	iw, ih := b.Size()
	w, h := float32(iw), float32(ih)
	if w <= 0 || h <= 0 {
		return
	}
	scale := max(r.W/w, r.H/h)
	sw, sh := r.W/scale, r.H/scale
	src := ui.Rect{X: (w - sw) * 0.5, Y: (h - sh) * 0.5, W: sw, H: sh}
	pt.ImageRegion(b, src, r, ui.ImageOptions{})
}

func (r *renderer) bots(c *ui.Context, m settings.MarketScope) {
	catID := r.botCategory
	if catID != "" && !hasCategoryOption(extractBotCategories(c, m.MarketBots), catID) {
		catID = ""
		r.botCategory = ""
	}
	var shown []*viewmodel.MarketBot
	for i := range m.MarketBots {
		x := &m.MarketBots[i]
		if catID != "" && x.Category != catID {
			continue
		}
		if r.installed && !x.Installed {
			continue
		}
		searchable := x.Name + " " + x.Description + " " + strings.Join(x.Tags, " ")
		if !marketQueryMatch(m.MarketQuery, searchable) {
			continue
		}
		shown = append(shown, x)
	}
	if len(shown) == 0 {
		marketEmpty(c, m, icons.Bot, "market_no_bots", "market_bots_failed")
		return
	}
	r.grid(c, marketCardWidth, func() {
		for _, x := range shown {
			marketBotCard(c, m, x)
		}
	})
}

func marketBotCard(c *ui.Context, m settings.MarketScope, x *viewmodel.MarketBot) {
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	open := func() { m.ShowDetails(settings.DetailBot, x.ID) }
	card := kit.Frost(c, ui.Column(c.Key(x.ID)).MinWidth(0).Padding(16).Gap(12).Radius(p.RadiusLg).Border(1, p.Border), p.Surface, kit.CardTint)
	if card.Hovered() {
		card.Background(p.Hover)
	}
	card.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Label(x.Name).FillWidth().MinWidth(0).Cursor(ui.CursorPointer).OnClick(open)
		b.Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Gap(10).Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					kit.RoleAvatar(c, x.ID, x.Avatar, kit.TileSize)
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
						ui.Text(c, x.Name).FontSize(kit.RowFont).SingleLine().Ellipsis("…")
						if key := strings.TrimSpace(x.ID); key != "" {
							ui.Text(c, key).FontSize(kit.CaptionFont).Font("monospace").TextColor(p.Description()).SingleLine().Ellipsis("…")
						}
					})
				})
				ui.Text(c, x.Description).FontSize(kit.RowFont).LineHeight(1.45).TextColor(p.MutedForeground).MaxLines(2).Height(42).FillWidth()
			})
		})
		ui.Row(c.Key("footer")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			if len(x.Skills) > 0 {
				ui.Row(c.Key("skills-count")).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.BookOpen).FontSize(13).TextColor(p.MutedForeground)
					ui.Text(c, t("market_bot_skills_count", "count", len(x.Skills))).FontSize(kit.CaptionFont).FontFeatures("tnum").TextColor(p.MutedForeground).SingleLine()
				})
			}
			ui.Spacer(c)
			kit.TextAction(c.Key("details"), t("market_details"), false).OnClick(open)
			busy := m.Busy(settings.BusyPackage + "bot:" + x.ID)
			add := func() {
				if m.Bot != nil {
					m.Bot(x.ID, false)
					return
				}
				kit.PreviewNotice(c)
			}
			switch {
			case busy:
				label := t("market_install")
				if x.Update {
					label = t("market_update")
				}
				kit.PrimaryBusy(c.Key("action"), label, false, true).Height(28)
			case x.Installed && !x.Update:
				ui.Text(c, t("market_installed")).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine()
			case x.Update:
				kit.PrimaryBusy(c.Key("action"), t("market_update"), false, false).Height(28).OnClick(add)
			default:
				kit.PrimaryBusy(c.Key("action"), t("market_install"), false, false).Height(28).OnClick(add)
			}
		})
	})
}
