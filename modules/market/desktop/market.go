package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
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
			r := &renderer{notify: a.Notify}
			r.render(c, a.Settings)
		},
		ExtensionDetails: true,
	}
}

type renderer struct {
	scroll         *ui.ScrollState
	state          *settings.State
	availableWidth func() float32
	current        func() settings.MarketScope
	category       string
	query          string
	installed      bool
	scope          *catalogScope
	notify         func()
}

// The controller starts catalog reads during window sync, not on redraw.
func (r *renderer) queryChanged() {
	r.state.Refresh()
	if r.notify != nil {
		r.notify()
	}
}

type catalogScope struct {
	node    string
	kind    int
	source  string
	offline bool
}

func marketIdentity(c *ui.Context, m settings.MarketScope) catalogScope {
	kind := marketKindForTab(m.MarketKind)
	scope := catalogScope{
		kind:   m.MarketKind,
		source: m.ActiveSourceID(kind, c.Locale()),
	}
	if m.MarketKind != 2 {
		scope.node, scope.offline = m.Node, m.Offline
	}
	return scope
}

func (r *renderer) setScope(c *ui.Context, m settings.MarketScope) {
	scope := marketIdentity(c, m)
	if r.scope == nil {
		r.scope = &scope
	} else if *r.scope != scope {
		if r.state.Details != nil {
			m.CloseDetails()
		}
		if r.scope.kind != scope.kind {
			r.installed = false
		}
		r.category = ""
		r.scroll.ScrollTo(0, 0)
		*r.scope = scope
	}
}

func sourceSelect(c *ui.Context, key, title string, index int, options []string, selectIndex func(int)) {
	current := options[index]
	choice := ui.NewSignal(current)
	kit.Select(c, "setting-"+title, title, choice, options, false).Key(key).Style(style.Width(132), style.MinWidth(0), style.AlignSelf(style.Stretch))
	ui.Watch(choice.Get, func(value, _ string) {
		if value == current {
			return
		}
		current = value
		if i := slices.Index(options, value); i >= 0 {
			selectIndex(i)
		}
	})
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

func categoryName(c *ui.Context, cat, label string, bot bool) string {
	if label = strings.TrimSpace(label); label != "" || cat == "" {
		return label
	}
	key := cat
	if bot {
		key = "market_bot_category_" + cat
	}
	if translated, ok := i18n.Lookup(c, key); ok {
		return translated
	}
	if translated, ok := i18n.Lookup(c, "market_category_"+cat); ok {
		return translated
	}
	return humanizeCategory(cat)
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
		label := categoryName(c, cat, x.CategoryLabel, false)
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
		label := categoryName(c, cat, x.CategoryLabel, true)
		out = append(out, marketCategoryOption{id: cat, label: label})
	}
	return out
}

// Index installed packages once per delivery. A catalog entry can use a
// separate install name.
func installedPackages(m settings.MarketScope) map[string]*viewmodel.Package {
	installed := make(map[string]*viewmodel.Package, len(m.Packages))
	for i := range m.Packages {
		p := &m.Packages[i]
		if p.Installed {
			installed[p.ID] = p
		}
	}
	return installed
}

func installName(x *viewmodel.Package) string {
	if x.InstallName != "" {
		return x.InstallName
	}
	return x.ID
}

// The toolbar and the scroll viewport outlive catalog responses. Only the
// result cards depend on search text; typing never replaces the editor.
func (r *renderer) render(c *ui.Context, state *settings.State) {
	r.state = state
	r.scroll = ui.NewScrollState()
	// Scope changes can close details or open a linked result. Publish those
	// changes in the watcher, before rendering the toolbar and result cards.
	scope := ui.NewMemoFunc(func() settings.MarketScope {
		settings.Title(c, state)
		return state.MarketScope()
	}, nil)
	r.current = scope.Get
	ui.WatchFunc(scope.Get, func(m, _ settings.MarketScope) {
		if !m.Live && m.MarketLoad.Advance(c.Now()) {
			ui.OnCleanup(c.After(preview.Tick, state.Refresh))
		}
		r.setScope(c, m)
		r.openLinkedPlugin(c, m)
	}, nil)
	ui.Column().Key("market").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		bar := ui.Column().Key("toolbar").Style(style.Width(style.Fill), style.MaxWidth(marketWidth), style.AlignSelf(style.Center), style.Shrink(0), style.Padding(20, marketInset, 0, marketInset))
		width := ui.NewMemo(func() float32 {
			w := bar.Size().Get().Width
			if w <= 0 {
				w = c.Size().Get().Width
			}
			return min(w, marketWidth) - 2*marketInset
		})
		r.availableWidth = width.Get
		bar.Children(func() {
			banner := ui.NewMemo(func() string {
				m := scope.Get()
				if c.Size().Get().Height < 380 || m.MarketKind != 2 && m.Offline {
					return ""
				}
				switch m.MarketKind {
				case 0:
					return "market_discover_plugins"
				case 1:
					return "market_discover_skills"
				case 3:
					return "market_discover_bots"
				}
				return "market_discover_themes"
			})
			ui.Dynamic(func() {
				if title := banner.Get(); title != "" {
					kit.CatalogBanner(c, "market", i18n.T(c, title), nil).Style(style.MinHeight(func() float32 {
						return max(84, min(148, width.Get()/9, c.Size().Get().Height/5))
					}), style.Margin(0, 0, 16, 0))
				}
			})
			r.toolbar(c)
		})
		scroll := ui.ScrollView().Key("catalog").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).TrackScroll(r.scroll)
		ui.Effect(func() {
			if h := scroll.Size().Get().Height; h > 0 {
				kit.ScrollFadeMask(scroll, r.scroll.Y(), r.scroll.MaxY(), 180, min(0.16, 16/h))
			}
		})
		ui.Watch(func() string { settings.Title(c, state); return state.MarketQuery }, func(query, _ string) {
			if r.query != query {
				r.scroll.ScrollTo(0, 0)
				r.query = query
			}
		})
		scroll.Children(func() {
			ui.Column().Key("page").Style(style.Width(style.Fill), style.MaxWidth(marketWidth), style.AlignSelf(style.Center), style.Padding(16, marketInset, 24, marketInset), style.Gap(20)).Children(func() {
				type page struct {
					catalogScope
					loading bool
				}
				view := ui.NewMemo(func() page {
					m := scope.Get()
					return page{marketIdentity(c, m), m.MarketLoad.Loading}
				})
				ui.Dynamic(func() {
					v := view.Get()
					switch {
					case v.offline:
						kit.Result(c, kit.ResultProps{Title: i18n.T(c, "connections_offline"), Card: true})
					case v.loading:
						r.skeleton(c)
					case v.kind == 0:
						r.plugins(c)
					case v.kind == 1:
						r.skills(c)
					case v.kind == 3:
						r.bots(c)
					default:
						r.themes(c)
					}
				})
			})
		})
	})
}

// Review the exact match only after the toolbar has applied its current
// source and cleared any details inherited from an earlier scope.
func (r *renderer) openLinkedPlugin(c *ui.Context, m settings.MarketScope) {
	id := m.LinkedPlugin
	if id == "" {
		return
	}
	r.category, r.installed = "", false
	if !m.MarketLoad.Loaded || m.MarketLoad.Loading {
		return
	}
	m.LinkedPlugin = ""
	if m.Offline || m.MarketFailed || m.MarketQuery != id || m.MarketKind != pluginCatalog ||
		m.ActiveSourceID(protocol.MarketKindPlugins, c.Locale()) != string(protocol.PluginCatalogSourceOfficial) {
		return
	}
	for _, row := range m.MarketPlugins {
		if row.ID == id && row.Official {
			m.ShowDetails(settings.DetailPlugin, id)
			return
		}
	}
}

// The toolbar stays outside the scrolling viewport. The tab list keeps its
// keyboard navigation when the controls move to a second line.
func (r *renderer) toolbar(c *ui.Context) {
	type layout struct {
		kind                              int
		narrow, icons, controls, shortcut bool
	}
	labels := func() []string {
		return []string{i18n.T(c, "market_plugins"), i18n.T(c, "market_skills"), i18n.T(c, "market_themes"), i18n.T(c, "market_bots")}
	}
	options := kit.SegmentedProps{Icons: []*ui.SVG{icons.Puzzle, icons.BookOpen, icons.Palette, icons.Bot}}
	view := ui.NewMemo(func() layout {
		m := r.current()
		width := r.availableWidth()
		return layout{m.MarketKind, width < 880, width >= 880 || kit.SegmentedWidth(c, labels(), options) <= width, m.MarketKind == 2 || !m.Offline, width >= 1020}
	})
	ui.Dynamic(func() {
		v := view.Get()
		m := ui.Untrack(r.current)
		labels, options := labels(), options
		if !v.icons {
			options.Icons = nil
		}
		ui.Row().Key("navigation").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			kind := ui.NewSignal(m.MarketKind)
			ui.Watch(kind.Get, func(next, _ int) {
				if m.MarketKind != next {
					m.MarketKind = next
					r.queryChanged()
				}
			})
			kit.Segmented(c, "kind", kind, labels, options).Label(i18n.T(c, "market_kind")).Style(style.Shrink(0))
			if !v.narrow && v.controls {
				ui.Spacer()
				r.controls(c, m, false, v.shortcut)
			}
		})
		if v.narrow && v.controls {
			ui.Row().Key("controls").Style(style.Width(style.Fill), style.Padding(12, 0, 0, 0)).Children(func() { r.controls(c, m, true, v.shortcut) })
		}
	})
}

func (r *renderer) controls(c *ui.Context, m settings.MarketScope, narrow, shortcut bool) {
	t := func(key string) string { return i18n.T(c, key) }
	searchKeys := []string{"market_search_plugins", "market_search_skills", "market_search_themes", "market_search_bots"}
	search := t(searchKeys[min(max(m.MarketKind, 0), len(searchKeys)-1)])
	kind := marketKindForTab(m.MarketKind)
	row := ui.Row().Key("search").Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0), style.Shrink(1))
	if narrow {
		row.Style(style.Width(style.Fill))
	}
	row.Children(func() {
		query := ui.NewSignal(m.MarketQuery)
		ui.Watch(func() string { settings.Title(c, r.state); return m.MarketQuery }, func(v, _ string) { query.Set(v) })
		field := ui.SearchField(query).Placeholder(search).OnSubmit(func() {
			if retry := r.state.MarketScope().Retry; retry != nil {
				retry()
			}
		}).OnChange(func() { m.MarketQuery = query.Peek(); r.queryChanged() })
		field.Key("query").Label(search).Style(style.Width(272), style.MinWidth(110), style.Shrink(1), style.AlignSelf(style.Stretch))
		if narrow {
			field.Style(style.Grow(1))
		}
		ui.Shortcut(0, ui.KeySlash, func() {
			if !field.FocusWithin() {
				field.Focus()
			}
		})
		if shortcut {
			focused := ui.NewSignal(false)
			field.OnFocus(focused.Set)
			field.Children(func() {
				ui.Show(func() bool { return query.Get() == "" && !focused.Get() }, func() {
					ui.Row().Key("shortcut").Style(style.Align(style.Center), style.Justify(style.Center), style.Size(16, 16), style.Radius(5), style.BorderWidth(1), style.BorderColor(func() style.Color { return theme.Of(c).Border })).IgnoreInput(true).Children(func() {
						ui.Text("/").Style(style.FontSize(kit.BadgeFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
					})
				})
			})
		}
		type filters struct {
			sources, choices            []marketCategoryOption
			active, category            string
			installed, compact, loading bool
		}
		options := ui.NewMemoFunc(func() filters {
			m := r.current()
			sources := m.SourcesForKind(kind)
			width := r.availableWidth()
			v := filters{category: r.category, installed: r.installed, compact: width < 520 || len(sources) > 1 && width < 700, loading: m.MarketLoad.Loading}
			if len(sources) > 1 {
				locale := c.Locale()
				v.active = m.ActiveSourceID(kind, locale)
				for _, src := range sources {
					v.sources = append(v.sources, marketCategoryOption{src.ID, protocol.LocalizedMarketSourceLabel(src, locale)})
				}
			}
			switch m.MarketKind {
			case 0:
				v.choices = extractPluginCategories(c, m.MarketPlugins)
			case 2:
				v.choices = []marketCategoryOption{{"dark", t("market_theme_dark")}, {"light", t("market_theme_light")}}
			case 3:
				v.choices = extractBotCategories(c, m.MarketBots)
			}
			return v
		}, func(a, b filters) bool {
			return a.active == b.active && a.category == b.category && a.installed == b.installed && a.compact == b.compact && a.loading == b.loading && slices.Equal(a.sources, b.sources) && slices.Equal(a.choices, b.choices)
		})
		ui.Dynamic(func() {
			v := options.Get()
			if len(v.sources) > 1 {
				selectedIdx := 0
				labels := make([]string, len(v.sources))
				for i, src := range v.sources {
					labels[i] = src.label
					if src.id == v.active {
						selectedIdx = i
					}
				}
				sourceSelect(c, "source-"+string(kind), t("market_details_source"), selectedIdx, labels, func(i int) { m.SelectSource(kind, v.sources[i].id); r.queryChanged() })
			}
			compact, choices := v.compact, v.choices
			if len(choices) > 0 {
				all := t("market_categories")
				if m.MarketKind == 2 {
					all = t("market_all")
				}
				r.categories(c, append([]marketCategoryOption{{"", all}}, choices...), compact)
			} else if !m.MarketLoad.Loading {
				r.category = ""
			}
			installedLabel := t("market_installed_only")
			var b ui.Element
			if compact {
				b = kit.IconButton(c, icons.CircleCheck, installedLabel, 32, r.installed).Key("installed")
			} else {
				color := theme.Of(c).MutedForeground
				if r.installed {
					color = theme.Of(c).Foreground
				}
				b = kit.Subtle(c, ui.ButtonBase().Key("installed"), kit.SubtleProps{Name: installedLabel, Text: t("market_installed"), Icon: icons.CircleCheck, Color: color, Selected: r.installed})
			}
			b.AccessSelected(r.installed).Style(style.Shrink(0)).OnClick(func() { r.installed = !r.installed; r.scroll.ScrollTo(0, 0); r.state.Refresh() })
		})
	})
}

func (r *renderer) categories(c *ui.Context, choices []marketCategoryOption, compact bool) {
	selected := slices.IndexFunc(choices, func(opt marketCategoryOption) bool { return opt.id == r.category })
	if selected < 0 {
		selected = 0
		r.category = ""
	}
	display := choices[selected].label
	kit.MenuButton(c, "market-category", func(b ui.Element) {
		if compact {
			kit.GhostLook(c, b, selected != 0).Style(style.Size(32, 32), style.Shrink(0)).Label(display).Children(func() { ui.Icon(icons.ListFilter).Style(style.FontSize(kit.IconFont)) })
			kit.Tooltip(c, b, display)
		} else {
			kit.Subtle(c, b, kit.SubtleProps{Text: display, Icon: icons.ListFilter, Arrow: true, Selected: selected != 0, MaxWidth: 174})
		}
	}, func(menu *kit.Menu) {
		for i, choice := range choices {
			if menu.Item(choice.label).Checked(i == selected).Chosen() {
				r.category = choice.id
				r.scroll.ScrollTo(0, 0)
				r.state.Refresh()
			}
		}
	}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd, MaxHeight: 360})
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
func (r *renderer) marketEmpty(c *ui.Context, m settings.MarketScope, icon *ui.SVG, none, failed string) {
	props := kit.ResultProps{Icon: icon, Title: i18n.T(c, none), Card: true}
	if m.Live {
		switch {
		case m.MarketFailed || m.MarketPagingFailed:
			props.Icon, props.Status, props.Title = nil, kit.ResultError, i18n.T(c, failed)
			props.Extra = func() { r.marketRetry(c, m) }
		case m.MarketMore || m.MarketPaging:
			return
		}
	}
	kit.Result(c, props)
}

func (r *renderer) marketRetry(c *ui.Context, m settings.MarketScope) {
	retry := m.Retry
	if m.MarketPagingFailed {
		retry = m.More
	}
	ui.Row().Key("market-retry").Style(style.Justify(style.Center)).Children(func() {
		kit.Secondary(c, i18n.T(c, "settings_retry")).Key("retry").Disabled(retry == nil || m.Busy(settings.BusyMarket)).OnClick(func() {
			current := r.state.MarketScope()
			retry := current.Retry
			if current.MarketPagingFailed {
				retry = current.More
			}
			if retry != nil {
				retry()
			}
		})
	})
}

func (r *renderer) pagination(c *ui.Context, m settings.MarketScope) {
	if !m.Live || !m.MarketPaging && (!m.MarketMore || m.MarketPagingFailed) {
		return
	}
	ready := m.More != nil && !m.MarketPaging && !m.Busy(settings.BusyMarket)
	// A sparse local filter must not fetch the whole remote catalog.
	if ready && (r.installed || r.category != "") {
		ui.Row().Key("more").Style(style.Justify(style.Center)).Children(func() {
			kit.Secondary(c, i18n.T(c, "market_load_more")).Key("load").OnClick(func() {
				if more := r.state.MarketScope().More; more != nil {
					more()
				}
			})
		})
		return
	}
	footer := ui.Row().Key("more").Style(style.Width(style.Fill), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Busy(m.MarketPaging)
	if m.MarketPaging {
		footer.Children(func() { kit.Loader(c, 16) })
	} else if ready {
		// Before layout even a long catalog has zero scroll extent. InView starts
		// only after layout and also covers a short or empty first page.
		near := footer.InView(ui.InViewOptions{Margin: style.Pad(320, 0)})
		ui.Watch(near.Get, func(reached, _ bool) {
			m := r.state.MarketScope()
			if reached && m.More != nil && !m.MarketPaging && m.MarketMore && !m.MarketPagingFailed && !m.Busy(settings.BusyMarket) {
				m.More()
				if m.MarketPaging {
					r.state.Refresh()
				}
			}
		})
	}
}

// The banner, toolbar and catalog share a centered four-column maximum.
const (
	marketInset      = 24
	marketWidth      = 1400 + 2*marketInset
	marketCardWidth  = 320
	marketThemeWidth = 288
	marketGap        = 12
)

// grid fits as many columns of the minimum width as the page holds.
func (r *renderer) grid(c *ui.Context, least float32, cards func()) ui.Element {
	columns := ui.NewMemo(func() int {
		if w := r.availableWidth(); w > 0 {
			return max(1, int((w+marketGap)/(least+marketGap)))
		}
		return 2
	})
	return ui.Box().Key("cards").Style(style.Dynamic(func() style.Attr {
		return style.Columns(style.Repeat(columns.Get(), style.Fr(1)))
	}), style.Gap(marketGap), style.Width(style.Fill)).Children(cards)
}

const marketRowHeight = 124

// The detail target covers the whole card. Independent actions are drawn
// above it, so activation never also opens details.
func cardBody(c *ui.Context, el ui.Element, title string, open func()) ui.Element {
	p := theme.Of(c)
	card := kit.CardSurface(c, el.Style(style.MinWidth(0), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(p.Separator())))
	card.Style(style.Hover(style.Background(p.Hover)))
	return card.Children(func() {
		ui.ButtonBase().Key("open").Label(title).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(p.RadiusLg), style.Cursor(style.CursorPointer)).OnClick(open)
	})
}

func actionLook(c *ui.Context, b ui.Element, action string) ui.Element {
	p := theme.Of(c)
	label := i18n.T(c, action)
	kit.SecondaryLook(c, b.Label(label).Style(style.ZIndex(1))).Style(style.BorderWidth(0), style.BorderColor(p.Border), style.Shrink(0))

	b.Style(style.Background(p.Active))
	if action == "market_update" {
		b.Style(style.Background(p.Primary.Alpha(0.10)), style.TextColor(p.Primary))
	}
	return b.Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true)) })
}

func cardAction(c *ui.Context, action string, busy bool, act func()) {
	label := i18n.T(c, action)
	switch {
	case busy:
		kit.BusyAction(c, label).Key("action")
	case action == "market_installed" || action == "market_theme_current":
		ui.Row().Style(style.Gap(5), style.Align(style.Center), style.Shrink(0)).IgnoreInput(true).Children(func() {
			ui.Icon(icons.Check).Style(style.FontSize(16), style.TextColor(theme.Of(c).Success))
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(theme.Of(c).Success))
		})
	case act == nil:
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.Shrink(0), style.SingleLine(true), style.TextColor(theme.Of(c).MutedForeground))
	default:
		actionLook(c, ui.ButtonBase().Key("action"), action).OnClick(act)
	}
}

func marketCard(c *ui.Context, key, title, desc, category string, tile func(), action string, busy bool, open, act func()) ui.Element {
	p := theme.Of(c)
	panel := ui.Column().Key(key).Style(style.Padding(16), style.Gap(10))
	return cardBody(c, panel, title, open).Children(func() {
		ui.Row().Style(style.ZIndex(1)).PassThrough(true).Style(style.Width(style.Fill), style.MinHeight(44), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Row().IgnoreInput(true).Style(style.Shrink(0)).Children(tile)
			ui.Column().IgnoreInput(true).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(title).Style(style.FontSize(16), style.SingleLine(true), style.Ellipsis("…"))
				if category != "" {
					ui.Text(category).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground), style.Ellipsis("…"))
				}
			})
			cardAction(c, action, busy, act)
		})
		ui.Text(strings.TrimSpace(desc)).IgnoreInput(true).Style(style.FontSize(kit.RowFont), style.LineHeight(1.45), style.Height(42), style.MaxLines(2), style.Width(style.Fill), style.TextColor(p.MutedForeground))
	})
}

func (r *renderer) skeleton(c *ui.Context) {
	p := theme.Of(c)
	r.grid(c, marketCardWidth, func() {
		for i := range 6 {
			ui.Row().Key(i).Style(style.Height(marketRowHeight), style.MinWidth(0), style.PaddingX(16), style.Gap(12), style.Radius(p.RadiusLg), style.Background(p.Surface)).Children(func() {
				kit.Skeleton(c, kit.SkeletonProps{Width: 40, Height: 40})
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
					kit.Skeleton(c, kit.SkeletonProps{Height: 16}).Style(style.Width(style.Percent(50)))
					kit.Skeleton(c, kit.SkeletonProps{Height: 12})
				})
			})
		}
	}).Busy(true)
}

// Each item is a snapshot of the visible fields only. Commands resolve the
// active scope when invoked, even when a catalog delivery kept every card.
func catalogRows[T comparable](c *ui.Context, r *renderer, least float32, read func(settings.MarketScope) []T, id func(T) string, draw func(T), empty func(settings.MarketScope)) {
	items := ui.NewMemoFunc(func() []T { return read(r.current()) }, slices.Equal)
	ui.Show(func() bool { return len(items.Get()) > 0 }, func() {
		r.grid(c, least, func() {
			ui.For(items.Get, id, func(x T) { ui.Dynamic(func() { draw(x) }) })
		})
	})
	type footer struct {
		count                                    int
		live, failed, pagingFailed, paging, more bool
		busy, filtered, canRetry, canPage        bool
	}
	status := ui.NewMemo(func() footer {
		m := r.current()
		return footer{
			count: len(items.Get()), live: m.Live, failed: m.MarketFailed, pagingFailed: m.MarketPagingFailed,
			paging: m.MarketPaging, more: m.MarketMore, busy: m.Busy(settings.BusyMarket),
			filtered: r.installed || r.category != "", canRetry: m.Retry != nil, canPage: m.More != nil,
		}
	})
	ui.Dynamic(func() {
		f := status.Get()
		m := ui.Untrack(r.current)
		if f.count == 0 {
			empty(m)
		} else if m.MarketKind < 2 && f.live && (f.failed || f.pagingFailed) {
			r.marketRetry(c, m)
		}
		if m.MarketKind < 2 {
			r.pagination(c, m)
		}
	})
}

func (r *renderer) plugins(c *ui.Context) {
	type plugin struct {
		id, name, description, category, icon, tint, action string
		busy, install                                       bool
	}
	catalogRows(c, r, marketCardWidth, func(m settings.MarketScope) []plugin {
		installed := installedPackages(m)
		var shown []plugin
		for i := range m.MarketPlugins {
			x := &m.MarketPlugins[i]
			inst := installed[installName(x)]
			if !marketMatch(m, x.Name, x.Description) || r.category != "" && strings.TrimSpace(x.Category) != r.category || r.installed && inst == nil {
				continue
			}
			update := inst != nil && settings.Update(inst)
			action := settings.MarketAction(inst != nil, update)
			if inst == nil && !x.Installable {
				action = "market_details_unsupported"
			}
			category := categoryName(c, strings.TrimSpace(x.Category), x.CategoryLabel, false)
			shown = append(shown, plugin{x.ID, x.Name, x.Description, category, x.Icon, x.Tint, action, m.Busy(settings.BusyPackage + x.ID), inst == nil && x.Installable || update})
		}
		return shown
	}, func(x plugin) string { return x.id }, func(x plugin) {
		var install func()
		if x.install {
			install = func() {
				if action := r.state.MarketScope().Plugin; action != nil {
					action(x.id)
					return
				}
				kit.PreviewNotice(c)
			}
		}
		marketCard(c, x.id, x.name, x.description, x.category, func() { settings.IconTile(c, x.name, x.icon, x.tint, icons.Puzzle, kit.TileSize) }, x.action, x.busy, func() { r.state.ShowDetails(settings.DetailPlugin, x.id) }, install)
	}, func(m settings.MarketScope) { r.marketEmpty(c, m, icons.Puzzle, "plugins_none", "unavailable") })
}

func (r *renderer) skills(c *ui.Context) {
	type skill struct {
		item       viewmodel.Skill
		action     string
		busy, menu bool
	}
	catalogRows(c, r, marketCardWidth, func(m settings.MarketScope) []skill {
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
		installed := make(map[string]bool, len(m.Skills))
		for _, item := range m.Skills {
			installed[item.ID] = true
		}
		var shown []skill
		for i := range m.MarketSkills {
			x := &m.MarketSkills[i]
			if previewOrigin != "" && !strings.HasPrefix(x.Origin, previewOrigin) {
				continue
			}
			present := x.Installed || installed[x.ID]
			if (!r.installed || present) && marketMatch(m, x.Name, x.Description) {
				item := viewmodel.Skill{ID: x.ID, Name: x.Name, Description: x.Description, Publisher: x.Publisher, Origin: x.Origin, Avatar: x.Avatar, Verified: x.Verified}
				shown = append(shown, skill{item, settings.MarketAction(present, x.Update), m.Busy(settings.BusyPackage + x.ID), len(m.Roles) > 0 && m.InstallSkillToBot != nil})
			}
		}
		return shown
	}, func(x skill) string { return x.item.ID }, func(x skill) { r.marketSkillCard(c, &x.item, x.action, x.busy, x.menu) }, func(m settings.MarketScope) {
		r.marketEmpty(c, m, icons.Bot, "skills_no_matches", "skill_catalog_load_failed")
	})
}

func (r *renderer) marketSkillCard(c *ui.Context, x *viewmodel.Skill, action string, busy, menu bool) {
	p := theme.Of(c)
	open := func() { r.state.ShowDetails(settings.DetailSkill, x.ID) }
	card := cardBody(c, ui.Column().Key(x.ID).Style(style.Padding(16), style.Gap(10)), x.Name, open)
	card.Children(func() {
		ui.Row().Style(style.ZIndex(1)).PassThrough(true).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Row().IgnoreInput(true).Style(style.Shrink(0)).Children(func() { r.skillPicture(c, x, card) })
			ui.Column().IgnoreInput(true).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Text(x.Name).Style(style.FontSize(16), style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.Ellipsis("…"))
					if x.Verified {
						kit.Badge(c, i18n.T(c, "market_verified"), kit.Positive).Style(style.Shrink(0))
					}
				})
				publisher := x.Publisher
				if publisher == "" {
					publisher = x.Origin
				}
				if publisher != "" {
					ui.Text(publisher).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.Ellipsis("…"))
				}
			})
			r.skillAction(c, x, action, busy, menu)
		})
		ui.Text(strings.TrimSpace(x.Description)).Style(style.FontSize(kit.RowFont), style.LineHeight(1.45), style.TextColor(p.MutedForeground), style.MaxLines(2), style.Height(42), style.Width(style.Fill))
	})
}

func (r *renderer) skillAction(c *ui.Context, x *viewmodel.Skill, action string, busy, menu bool) {
	t := func(key string) string { return i18n.T(c, key) }
	install := func() {
		m := r.state.MarketScope()
		if m.Skill != nil {
			m.Skill(x.ID)
			return
		}
		kit.PreviewNotice(c)
	}
	if busy || !menu {
		cardAction(c, action, busy, install)
		return
	}
	kit.MenuButton(c, "skill-install-menu/"+x.ID, func(btn ui.Element) {
		if action == "market_installed" {
			kit.Subtle(c, btn, kit.SubtleProps{Text: t(action), Color: theme.Of(c).MutedForeground, Arrow: true})
		} else {
			actionLook(c, btn, action)
		}
	}, func(menu *kit.Menu) {
		globalLabel := t("market_install_global")
		if action == "market_update" {
			globalLabel = t("market_update")
		}
		if menu.Item(globalLabel).Icon(icons.Web).Checked(action == "market_installed").Disabled(action == "market_installed").Chosen() {
			install()
		}
		menu.Separator()
		m := r.state.MarketScope()
		if m.InstallSkillToBot == nil {
			return
		}
		for _, role := range m.Roles {
			r := role
			has := slices.ContainsFunc(r.BotSkills, func(sk viewmodel.RoleSkillSummary) bool {
				return strings.EqualFold(sk.ID, x.ID) || strings.EqualFold(sk.Name, x.Name)
			})
			if menu.Item(r.Name).Icon(icons.Bot).Checked(has).Disabled(has).Chosen() {
				m.InstallSkillToBot(x.ID, r.ID)
			}
		}
	}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd, CheckRight: true})
}

// skillPicture is the card's 36 DIP picture once fetched, else the tile.
func (r *renderer) skillPicture(c *ui.Context, x *viewmodel.Skill, card ui.Element) {
	visible := card.InView(ui.InViewOptions{Margin: style.Pad(160)})
	picture := ui.NewMemo(func() *ui.Bitmap {
		m := r.current()
		var bitmap *ui.Bitmap
		if x.Avatar != "" && m.Image != nil {
			if visible.Get() {
				bitmap = m.Image(x.Avatar)
			} else if m.CachedImage != nil {
				// A new card has not yet reported its visibility.
				// Paint its cached picture before layout confirms visibility.
				bitmap = m.CachedImage(x.Avatar)
			}
		}
		return bitmap
	})
	ui.Dynamic(func() {
		bitmap := picture.Get()
		if bitmap == nil {
			kit.Tile(c, x.Name, icons.Bot)
			return
		}
		p := theme.Of(c)
		ui.Row().Style(style.Size(kit.TileSize, kit.TileSize), style.Shrink(0), style.Radius(kit.TileSize*11/36), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(p.Border)).Children(func() {
			ui.Image(bitmap).Style(style.Size(kit.TileSize, kit.TileSize))
		})
	})
}

func (r *renderer) themes(c *ui.Context) {
	type tile struct {
		item viewmodel.MarketTheme
		busy bool
	}
	catalogRows(c, r, marketThemeWidth, func(m settings.MarketScope) []tile {
		var shown []tile
		for _, x := range m.Themes {
			if !marketQueryMatch(m.MarketQuery, x.Name+" "+x.Description) || r.installed && !x.Installed ||
				r.category == "dark" && !x.Dark || r.category == "light" && !x.Light {
				continue
			}
			shown = append(shown, tile{x, m.Busy(settings.BusyPackage + x.ID)})
		}
		return shown
	}, func(x tile) string { return x.item.ID }, func(x tile) { r.marketThemeCard(c, &x.item, x.busy) }, func(settings.MarketScope) {
		kit.Result(c, kit.ResultProps{Icon: icons.Palette, Title: i18n.T(c, "market_no_themes"), Card: true})
	})
}

func (r *renderer) themeAction(c *ui.Context, x *viewmodel.MarketTheme, busy bool) {
	action := settings.MarketAction(x.Installed, x.Update)
	if x.Current {
		action = "market_theme_current"
	} else if action == "market_installed" {
		action = "market_theme_apply"
	}
	cardAction(c, action, busy, func() {
		m := r.state.MarketScope()
		if m.Theme != nil {
			m.Theme(x.ID)
			return
		}
		kit.PreviewNotice(c)
	})
}

// marketThemeCard is a catalog theme as its preview over its name and two
// lines of description beside its action, like the Appearance gallery. A theme the Desktop
// holds no package of yet previews as a placeholder. A theme of one mode
// previews in that mode, else in the current one.
func (r *renderer) marketThemeCard(c *ui.Context, x *viewmodel.MarketTheme, busy bool) {
	p := theme.Of(c)
	dark := p.Dark
	if x.Dark != x.Light {
		dark = x.Dark
	}
	card := cardBody(c, ui.Column().Key(x.ID).Style(style.Padding(10), style.Gap(12), style.Overflow(style.Clip)), x.Name, func() { r.state.ShowDetails(settings.DetailTheme, x.ID) })
	card.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Radius(p.Radius), style.Overflow(style.Clip)).IgnoreInput(true).Children(func() {
			if pkg := theme.Find(x.ID); pkg.ID == x.ID {
				settings.ThemeMiniature(c, pkg, dark)
			} else {
				previewURL := x.LightPreviewURL
				if dark && x.DarkPreviewURL != "" {
					previewURL = x.DarkPreviewURL
				} else if previewURL == "" {
					previewURL = x.DarkPreviewURL
				}
				visible := card.InView(ui.InViewOptions{Margin: style.Pad(200)})
				picture := ui.NewMemo(func() *ui.Bitmap {
					m := r.current()
					var bmp *ui.Bitmap
					if previewURL != "" && visible.Get() {
						if m.ThemeImage != nil {
							bmp = m.ThemeImage(previewURL, x.SourceID)
						} else if m.Image != nil {
							bmp = m.Image(previewURL)
						}
					}
					return bmp
				})
				ui.Dynamic(func() {
					if bmp := picture.Get(); bmp != nil {
						ui.Box().Style(style.Width(style.Fill), style.Height(settings.ThemePreviewHeight), style.Overflow(style.Clip), style.Background(p.Muted.Alpha(0.5))).Draw(func(pt *ui.Painter, r ui.Rect) {
							kit.PaintCover(pt, bmp, r, 1)
						})
					} else {
						ui.Row().Style(style.Width(style.Fill), style.Height(settings.ThemePreviewHeight), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Muted.Alpha(0.5))).Children(func() {
							ui.Icon(icons.Palette).Style(style.FontSize(24), style.TextColor(p.MutedForeground))
						})
					}
				})
			}
		})
		ui.Row().Key("body").Style(style.ZIndex(1)).PassThrough(true).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(0, 4, 4, 4), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Column().IgnoreInput(true).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
				ui.Text(x.Name).Style(style.FontSize(16), style.SingleLine(true), style.Ellipsis("…"))
				ui.Text(x.Description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.MaxLines(2), style.LineHeight(1.45), style.Height(42), style.Ellipsis("…"))
			})
			r.themeAction(c, x, busy)
		})
	})
}

func (r *renderer) bots(c *ui.Context) {
	type bot struct {
		id, name, description, category, avatar, action string
		busy                                            bool
	}
	catalogRows(c, r, marketCardWidth, func(m settings.MarketScope) []bot {
		var shown []bot
		for i := range m.MarketBots {
			x := &m.MarketBots[i]
			if r.category != "" && strings.TrimSpace(x.Category) != r.category || r.installed && !x.Installed {
				continue
			}
			searchable := x.Name + " " + x.ID + " " + x.Description + " " + strings.Join(x.Tags, " ")
			if !marketQueryMatch(m.MarketQuery, searchable) {
				continue
			}
			category := categoryName(c, strings.TrimSpace(x.Category), x.CategoryLabel, true)
			shown = append(shown, bot{x.ID, x.Name, x.Description, category, x.Avatar, settings.MarketAction(x.Installed, x.Update), m.Busy(settings.BusyPackage + "bot:" + x.ID)})
		}
		return shown
	}, func(x bot) string { return x.id }, func(x bot) {
		panel := marketCard(c, x.id, x.name, x.description, x.category, func() { kit.RoleAvatar(c, x.id, x.avatar, 48) }, x.action, x.busy,
			func() { r.state.ShowDetails(settings.DetailBot, x.id) }, func() {
				if action := r.state.MarketScope().Bot; action != nil {
					action(x.id, false)
					return
				}
				kit.PreviewNotice(c)
			})
		kit.CatalogPanel(c, panel, kit.CatalogTint(x.id, x.avatar))
	}, func(m settings.MarketScope) { r.marketEmpty(c, m, icons.Bot, "market_no_bots", "market_bots_failed") })
}
