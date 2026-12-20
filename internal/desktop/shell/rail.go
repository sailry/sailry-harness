package shell

import (
	"maps"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/transfers"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Feature is a rail entry.
type Feature struct {
	ID            string
	Icon          *ui.SVG
	Label         string // i18n key
	Fixed         bool   // always on the rail, never moved (Conversation)
	Last          bool   // always last (Market)
	DefaultPinned bool
	// LegacyPackage identifies the official package whose rail preferences this page inherits.
	LegacyPackage string
}

func (a *App) ReplacementFeature(packageName string) string {
	for _, page := range a.nativePages {
		if packageName != "" && page.Feature.LegacyPackage == packageName {
			return page.Feature.ID
		}
	}
	return ""
}

// InheritPackagePreferences binds only a verified installation on the profile's own Node.
func (a *App) InheritPackagePreferences(node, packageName string) {
	if id := a.ReplacementFeature(packageName); node != "" && id != "" {
		if a.legacyFeatures == nil {
			a.legacyFeatures = make(map[string]string)
		}
		a.legacyFeatures[id] = "plugin:" + node + "/" + packageName
	}
}

func (a *App) lookupFeature(id string) (Feature, bool) {
	if page := a.pageForFeature(id); page != nil {
		return page.Feature, !page.HideRail
	}
	feature, exists := a.pluginFeatures[id]
	return feature, exists
}

func (a *App) SetPluginFeatures(features []Feature) {
	if a.Preview {
		return
	}
	previous := a.pluginFeatures
	a.pluginFeatures = make(map[string]Feature, len(features))
	for _, feature := range features {
		if feature.ID == "" || a.pageForFeature(feature.ID) != nil {
			continue
		}
		a.pluginFeatures[feature.ID] = feature
		if _, known := a.unpinned[feature.ID]; !known {
			a.unpinned[feature.ID] = !feature.DefaultPinned && !feature.Fixed
		}
	}
	position := 1
	for _, feature := range features {
		if _, available := a.pluginFeatures[feature.ID]; !available || slices.Contains(a.features, feature.ID) {
			continue
		}
		position = min(position, len(a.features))
		a.features = slices.Insert(a.features, position, feature.ID)
		position++
	}
	a.features = a.mergeFeatureOrder(a.features)
	a.featurePrefsVersion++
	if a.OnFeatureMenuChanged != nil && !maps.EqualFunc(previous, a.pluginFeatures, func(x, y Feature) bool { return x.Label == y.Label }) {
		a.OnFeatureMenuChanged()
	}
	if a.Page == PluginPage {
		if _, available := a.pluginFeatures[a.pluginPage]; !available {
			a.Navigate(a.homePage())
		}
	}
}

// moveFeature moves a destination relative to another visible rail entry.
func (a *App) moveFeature(source, target string, after bool) {
	src, sourceAvailable := a.lookupFeature(source)
	dst, targetAvailable := a.lookupFeature(target)
	if !sourceAvailable || !targetAvailable || source == target || src.Fixed || src.Last || dst.Fixed && !after {
		return
	}
	if dst.Last {
		after = false
	}
	out := slices.DeleteFunc(slices.Clone(a.features), func(id string) bool { return id == source })
	at := slices.Index(out, target)
	if at < 0 {
		return
	}
	if after {
		at++
	}
	a.features = a.mergeFeatureOrder(slices.Insert(out, at, source))
	a.featurePrefsVersion++
	if a.OnFeatureMenuChanged != nil {
		a.OnFeatureMenuChanged()
	}
}

func (a *App) unpinnedList() []string {
	var unordered, out []string
	for id, unpinned := range a.unpinned {
		if unpinned && !slices.Contains(a.features, id) {
			unordered = append(unordered, id)
		}
	}
	for _, id := range a.features {
		if a.unpinned[id] {
			out = append(out, id)
		}
	}
	slices.Sort(unordered)
	return append(out, unordered...)
}

func (a *App) PluginFeature() string {
	if a.Page == PluginPage {
		return a.pluginPage
	}
	return ""
}

// openFeature opens a registered rail destination in the main column.
func (a *App) openFeature(c *ui.Context, id string) {
	if p := a.pageForFeature(id); p != nil {
		a.Navigate(p.Page)
		return
	}
	if _, exists := a.pluginFeatures[id]; exists {
		if a.Hooks.SelectPlugin != nil && a.Hooks.SelectPlugin(id) {
			a.Navigate(PluginPage)
			a.pluginPage = id
		}
		return
	}
	a.notice(c)
}

// rail is the column of features: 36 DIP ghost buttons, the pinned features
// in their order and More at the top; notifications, search and
// settings at the bottom. The frame gives its width in content DIPs.
func (a *App) rail(c *ui.Context, width float32) {
	ui.Column().Key("rail").Style(style.Width(func() float32 {
		if w := a.layout().rail; w > 0 {
			return w
		}
		return width
	}), style.Shrink(0), style.Padding(8, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
		type destination struct {
			Feature
			selected, unread bool
			hint, name       string
		}
		pinned := ui.NewMemoFunc(func() []destination {
			a.Observe()
			var out []destination
			for f := range a.pinnedFeatures {
				item := destination{Feature: f, selected: a.feature() == f.ID, hint: a.railHint(len(out)), name: i18n.T(c, f.Label)}
				if page := a.pageForFeature(f.ID); page != nil {
					item.unread = a.pageRailUnread(c, page.Page) > 0
				}
				out = append(out, item)
			}
			return out
		}, slices.Equal[[]destination])
		ui.For(pinned, func(f destination) string { return f.ID }, func(f destination) {
			btn := RailChosen(c, kit.IconButtonPlaced(c, f.Icon, f.name, RailButton, f.selected, kit.Right).Key(f.ID), f.selected).OnClick(a.action(func() { a.openFeature(c, f.ID) }))
			if f.hint != "" {
				kit.ShortcutBadge(c, btn, f.hint)
			} else if f.unread {
				drawRailDot(c, btn)
			}
		})
		a.moreButton(c)
		ui.Spacer()
		ctx := RailSlotContext{ButtonSize: RailButton,
			OpenSettings: func(sec settings.Section) { a.Settings.Open(sec); a.Navigate(SettingsPage); a.Notify() },
			OpenWelcome:  a.action(func() { a.Welcome.SetOpen(true) }),
		}
		for _, slot := range a.RailBottomSlots {
			if slot.Order < 0 && slot.Render != nil {
				slot.Render(c, ctx)
			}
		}
		a.installationButton(c)
		search := ui.NewMemo(func() bool { a.Observe(); return a.search.open })
		ui.Dynamic(func() {
			chosen := search.Get()
			RailChosen(c, kit.IconButtonHintPlaced(c, icons.Search, i18n.T(c, "search"), a.hint("app.search"), RailButton, chosen, kit.Right).Key("search"), chosen).OnClick(a.action(func() { a.openSearch() }))
		})
		type settingsButton struct {
			chosen, attention bool
			hint              string
		}
		prefs := ui.NewMemo(func() settingsButton {
			a.Observe()
			return settingsButton{a.Page == SettingsPage, a.Settings.Updater.Attention(), a.hint("app.settings")}
		})
		ui.Dynamic(func() {
			item := prefs.Get()
			btn := RailChosen(c, kit.IconButtonHintPlaced(c, icons.Settings, i18n.T(c, "settings"), item.hint, RailButton, item.chosen, kit.Right).Key("settings"), item.chosen).OnClick(a.action(a.ToggleSettings))
			if item.attention {
				drawRailDot(c, btn)
			}
		})
		for _, slot := range a.RailBottomSlots {
			if slot.Order >= 0 && slot.Render != nil {
				slot.Render(c, ctx)
			}
		}
	})
}

// Queue updates may replace the queue or change its entries in place.
func (a *App) installationButton(c *ui.Context) {
	queue := ui.NewSignalFunc(a.installs, nil)
	open := ui.NewSignal(a.installsOpen)
	ui.WatchFunc(func() *transfers.Queue { a.Observe(); return a.installs }, func(q, _ *transfers.Queue) {
		queue.Set(q)
	}, nil)
	ui.Watch(func() bool { a.Observe(); return a.installsOpen }, func(on, _ bool) { open.Set(on) })
	ui.Watch(open.Get, func(on, _ bool) {
		if a.installsOpen != on {
			a.installsOpen = on
			a.Notify()
		}
	})
	ui.Show(func() bool { return transfers.Visible(queue.Get()) }, func() {
		var retry func(transfers.Entry)
		if a.Preview {
			retry = func(transfers.Entry) { a.notice(c) }
		}
		transfers.Button(c, queue, open, retry)
	})
}

// featureDrag is the value a More row drags.
type featureDrag struct{ id string }

// Keep the More trigger mounted while the feature order changes.
func (a *App) moreButton(c *ui.Context) {
	open := ui.NewSignal(a.more)
	ui.Watch(func() bool { a.Observe(); return a.more }, func(on, _ bool) { open.Set(on) })
	ui.Watch(open.Get, func(on, _ bool) {
		if a.more != on {
			a.more = on
			a.Notify()
		}
	})
	b := kit.IconButtonPlaced(c, icons.EllipsisVertical, i18n.T(c, "features_all"), RailButton, false, kit.Right).Key("more").OnClick(func() { open.Set(!open.Peek()) })
	b.HasPopup(ui.PopupMenu).Expanded(open).Style(style.Dynamic(func() style.Attr { return railColors(c, open.Get()) }))
	type marker struct {
		label  string
		unread bool
	}
	badge := ui.NewMemo(func() marker {
		a.Observe()
		position := 0
		for range a.pinnedFeatures {
			position++
		}
		return marker{a.railHint(position), a.moreHasUnread(c)}
	})
	b.Children(func() {
		ui.Dynamic(func() {
			item := badge.Get()
			if item.label != "" {
				kit.ShortcutBadge(c, b, item.label)
			} else if item.unread {
				drawRailDot(c, b)
			}
		})
	})
	kit.Popover(c, b, open, func(panel ui.Element) {
		panel.Style(style.MinWidth(240), style.MaxHeight(480))
		ui.ScrollView().Key("features").Style(style.Gap(1)).Children(func() {
			ui.For(func() []Feature {
				a.Observe()
				var features []Feature
				for _, id := range a.features {
					if f, ok := a.lookupFeature(id); ok {
						features = append(features, f)
					}
				}
				return features
			}, func(f Feature) string { return f.ID }, func(f Feature) { a.featureRow(c, f, open) })
		})
	}, ui.Placement{Side: ui.SideRight, Offset: 8})
}

func (a *App) featureRow(c *ui.Context, f Feature, open *ui.Signal[bool]) {
	name := i18n.T(c, f.Label)
	hovered, dragging := ui.NewSignal(false), ui.NewSignal(false)
	row := ui.ButtonBase().Key(f.ID).Label(name).OnHover(hovered.Set).Style(style.Height(36), style.PaddingX(8), style.Gap(8), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		return style.Of(style.Radius(p.Radius), style.TextColor(p.PopoverForeground), style.Hover(style.Background(p.Hover)), style.When(dragging.Get(), style.Background(p.Hover), style.Opacity(.5)))
	}))
	if !f.Fixed && !f.Last {
		row.Drag(featureDrag{f.ID}).OnDragging(dragging.Set)
	}
	edge := ui.NewSignal(0)
	row.OnDragMove(func(v featureDrag, at ui.Point) {
		if v.id == f.ID {
			edge.Set(0)
			return
		}
		edge.Set(featureEdge(row.Bounds(), at, f))
	}).OnDragOver(func(_ featureDrag, in bool) {
		if !in {
			edge.Set(0)
		}
	}).OnDrop(func(v featureDrag, at ui.Point) {
		if where := featureEdge(row.Bounds(), at, f); where != 0 {
			a.moveFeature(v.id, f.ID, where > 0)
			a.Notify()
		}
	})
	row.Children(func() {
		ui.Dynamic(func() {
			if where := edge.Get(); where != 0 {
				featureDropLine(c, theme.Of(c), where > 0)
			}
		})
		ui.Icon(f.Icon).Style(style.FontSize(16))
		ui.Text(name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1))
		ui.Show(func() bool {
			a.Observe()
			page := a.pageForFeature(f.ID)
			return page != nil && a.pageRailUnread(c, page.Page) > 0
		}, func() {
			ui.Box().Key("unread-dot").Style(style.Size(6), style.Radius(3), style.Background(func() style.Color { return theme.Of(c).Danger }), style.Shrink(0))
		})
		if f.Fixed {
			return
		}
		pinned := ui.NewMemo(func() bool { a.Observe(); return !a.unpinned[f.ID] })
		ui.Dynamic(func() {
			if dragging.Get() {
				return
			}
			on := pinned.Get()
			label := "feature_pin"
			if on {
				label = "feature_unpin"
			}
			pin := kit.IconButton(c, icons.Pin, i18n.T(c, label), 20, false).Key("pin").OnClick(a.action(func() { a.unpinned[f.ID] = on; a.featurePrefsVersion++ }))
			pin.Style(style.Dynamic(func() style.Attr {
				p := theme.Of(c)
				if on {
					return style.TextColor(p.Foreground)
				}
				return style.Of(style.TextColor(p.MutedForeground), style.When(!hovered.Get(), style.Opacity(0)), style.FocusVisible(style.Opacity(1)))
			}))
		})
	}).OnClick(a.action(func() { open.Set(false); a.more = false; a.openFeature(c, f.ID) }))
}

// Native drag positions and Bounds both use window coordinates. Zero means
// the row cannot accept a feature on this edge.
func featureEdge(bounds ui.Rect, at ui.Point, f Feature) int {
	if !f.Last && at.Y >= bounds.Y+bounds.H/2 {
		return 1
	}
	if f.Fixed {
		return 0
	}
	return -1
}

func featureDropLine(c *ui.Context, p *theme.Palette, after bool) {
	line := ui.Box().Key("drop").PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Height(4), style.Radius(2), style.Background(p.Primary))
	if after {
		line.Style(style.Bottom(-2.5))
	} else {
		line.Style(style.Top(-2.5))
	}
	line.Children(func() {
		ui.Box().Key("dot").PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Top(-2), style.Size(8), style.Radius(4), style.Background(p.Primary))
	})
}

func railColors(c *ui.Context, chosen bool) style.Attr {
	p := theme.Of(c)
	if chosen && p.SidebarAccent.A > 0 {
		return style.Of(style.Background(p.SidebarAccent), style.TextColor(p.SidebarAccentForeground))
	}
	if chosen {
		return style.Of(style.Background(p.Active), style.TextColor(p.Foreground))
	}
	return style.Of(style.TextColor(p.MutedForeground), style.Hover(style.TextColor(p.Foreground)))
}

// RailChosen applies the navigation accent shared with the selected sidebar row.
func RailChosen(c *ui.Context, b ui.Element, chosen bool) ui.Element {
	return b.Style(style.Dynamic(func() style.Attr { return railColors(c, chosen) }))
}

func drawRailDot(c *ui.Context, el ui.Element) {
	el.Children(func() {
		ui.Box().Key("unread-dot").IgnoreInput(true).Style(style.Position(style.Absolute), style.Top(6), style.Right(6), style.Size(6), style.Radius(3), style.Background(func() style.Color { return theme.Of(c).Danger }))
	})
}

func (a *App) conversationUnreadCount() int {
	data := a.Data
	if a.Sidebar != nil && a.Sidebar.Data != nil {
		data = a.Sidebar.Data
	}
	if data == nil {
		return 0
	}
	count := 0
	for _, pr := range data.Projects {
		for _, cv := range pr.Conversations {
			if cv != nil && !cv.Archived && (cv.Status.IsUnread() || cv.Status == viewmodel.Waiting) {
				count++
			}
		}
	}
	return count
}

func (a *App) pageRailUnread(c *ui.Context, page Page) int {
	if page == "" {
		return 0
	}
	if page == ConversationPage {
		return a.conversationUnreadCount()
	}
	np := a.nativePage(page)
	if binding, ok := a.nativeWindowBindings[page]; ok && binding.RailUnread != nil && (!a.DemoOn() || (np != nil && np.SupportsDemo)) {
		return binding.RailUnread(c)
	}
	return a.pageUnreadCount(page)
}

func (a *App) moreHasUnread(c *ui.Context) bool {
	for _, id := range a.features {
		if !a.unpinned[id] {
			continue
		}
		if page := a.pageForFeature(id); page != nil && a.pageRailUnread(c, page.Page) > 0 {
			return true
		}
	}
	return false
}

func (a *App) pageUnreadCount(page Page) int {
	if a.Data == nil || page == "" {
		return 0
	}
	count := 0
	for _, n := range a.Data.Notices {
		if !n.Read && n.Target != nil && Page(n.Target.Page) == page {
			count++
		}
	}
	return count
}
