//go:build !mygo1

package shell

import (
	"maps"
	"slices"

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
	ui.Column(c.Key("rail")).Width(width).Shrink(0).Padding(8, 0).Gap(8).AlignItems(ui.Center).Children(func() {
		position := 0
		for f := range a.pinnedFeatures {
			label := i18n.T(c, f.Label)
			btn := RailChosen(c, kit.IconButtonPlaced(c.Key(f.ID), f.Icon, label, RailButton, a.feature() == f.ID, kit.Right), a.feature() == f.ID).OnClick(func() { a.openFeature(c, f.ID) })
			if hint := a.railHint(position); hint != "" {
				kit.ShortcutBadge(c, btn, hint)
			} else if page := a.pageForFeature(f.ID); page != nil && a.pageRailUnread(c, page.Page) > 0 {
				drawRailDot(c, btn)
			}
			position++
		}
		a.moreButton(c, a.railHint(position))
		ui.Spacer(c)
		railSlotCtx := RailSlotContext{
			ButtonSize:   RailButton,
			OpenSettings: func(sec settings.Section) { a.Settings.Open(sec); a.Navigate(SettingsPage) },
			OpenWelcome:  func() { a.Welcome.Open = true },
		}
		for _, slot := range a.RailBottomSlots {
			if slot.Order < 0 && slot.Render != nil {
				slot.Render(c.Key("rail-slot-"+slot.ID), railSlotCtx)
			}
		}
		if transfers.Visible(a.installs) {
			// Only the preview plays a retry itself; a live queue retries
			// through its RetryAction, and offers no Retry without one.
			var retry func(transfers.Entry)
			if a.Preview {
				retry = func(transfers.Entry) { a.notice(c) }
			}
			transfers.Button(c, a.installs, &a.installsOpen, retry)
		}
		RailChosen(c, kit.IconButtonHintPlaced(c.Key("search"), icons.Search, i18n.T(c, "search"), a.hint("app.search"), RailButton, a.search.open, kit.Right), a.search.open).
			OnClick(func() { a.openSearch() })
		settings := RailChosen(c, kit.IconButtonHintPlaced(c.Key("settings"), icons.Settings, i18n.T(c, "settings"), a.hint("app.settings"), RailButton, a.Page == SettingsPage, kit.Right), a.Page == SettingsPage).
			OnClick(a.ToggleSettings)
		// A found update marks Settings until About shows it.
		if a.Settings.Updater.Attention() {
			drawRailDot(c, settings)
		}
		for _, slot := range a.RailBottomSlots {
			if slot.Order >= 0 && slot.Render != nil {
				slot.Render(c.Key("rail-slot-"+slot.ID), railSlotCtx)
			}
		}
	})
}

// featureDrag is the value a More row drags.
type featureDrag struct{ id string }

// moreButton is More: every feature in a popover to its right, each opening
// it, with a pin that keeps it on the rail; rows drag to reorder, Market
// staying last.
func (a *App) moreButton(c *ui.Context, hint string) {
	p := theme.Of(c)
	label := i18n.T(c, "features_all")
	b := RailChosen(c, kit.IconButtonPlaced(c.Key("more"), icons.EllipsisVertical, label, RailButton, a.more, kit.Right), a.more).OnClick(func() { a.more = !a.more })
	b.HasPopup(ui.PopupMenu).Expanded(a.more)
	if hint != "" {
		kit.ShortcutBadge(c, b, hint)
	} else if a.moreHasUnread(c) {
		drawRailDot(c, b)
	}
	panel := kit.Popover(c, b, &a.more, func() {
		ui.Scroll(c.Key("features")).Gap(1).Children(func() {
			for _, id := range a.features {
				f, ok := a.lookupFeature(id)
				if !ok {
					continue
				}
				name := i18n.T(c, f.Label)
				row := ui.ButtonBase(c.Key(f.ID)).Label(name).Height(36).PaddingX(8).Gap(8).Radius(p.Radius).Cursor(ui.CursorPointer).
					TextColor(p.PopoverForeground)
				hovered := row.Hovered()
				if hovered {
					row.Background(p.Hover)
				}
				dragging := false
				if !f.Fixed && !f.Last {
					row.Drag(featureDrag{f.ID})
					dragging = row.Dragging()
				}
				if dragging {
					// The copy following the pointer is this row: shown as
					// the reference's selected-item preview, dimmed in place.
					row.Background(p.Hover).Opacity(0.5)
				}
				edge, over := featureEdge(row, f)
				if v, ok := ui.Drop[featureDrag](row); ok && over {
					a.moveFeature(v.id, f.ID, edge)
				}
				row.Children(func() {
					if v, ok := ui.DragOver[featureDrag](row); ok && over && v.id != f.ID {
						featureDropLine(c, p, edge)
					}
					ui.Icon(c, f.Icon).FontSize(16)
					ui.Text(c, name).FontSize(kit.RowFont).SingleLine().Grow(1).Shrink(1)
					if page := a.pageForFeature(f.ID); page != nil && a.pageRailUnread(c, page.Page) > 0 {
						ui.Box(c.Key("unread-dot")).Size(6, 6).Radius(3).Background(p.Danger).Shrink(0)
					}
					if f.Fixed || dragging {
						return
					}
					pinned := !a.unpinned[f.ID]
					pin := i18n.T(c, "feature_pin")
					if pinned {
						pin = i18n.T(c, "feature_unpin")
					}
					pb := kit.IconButton(c.Key("pin"), icons.Pin, pin, 20, false).OnClick(func() {
						a.unpinned[f.ID] = pinned
						a.featurePrefsVersion++
					})
					switch {
					case pinned:
						pb.TextColor(p.Foreground)
					case !hovered && !pb.FocusVisible():
						pb.Opacity(0).TextColor(p.MutedForeground)
					default:
						pb.TextColor(p.MutedForeground)
					}
				}).OnClick(func() {
					a.more = false
					a.openFeature(c, f.ID)
				})
			}
		})
	})
	if panel != (ui.Element{}) {
		panel.AttachTo(b, ui.AnchorRight, ui.AnchorLeft).MarginStart(8).MinWidth(240).MaxHeight(480)
	}
}

// featureEdge is where a row takes a dragged feature: after it when the
// pointer is in its lower half, never after Market and never before the fixed
// Conversation. over is false where nothing would go.
func featureEdge(row ui.Element, f Feature) (after, over bool) {
	_, y, in := row.PointerPosition()
	if !in {
		return false, false
	}
	after = !f.Last && y >= row.Bounds().H/2
	return after, after || !f.Fixed
}

// featureDropLine is the insertion line on a row's edge: 4 DIPs of solid
// primary with a dot at its start, centered on the gap between rows.
func featureDropLine(c *ui.Context, p *theme.Palette, after bool) {
	line := ui.Box(c.Key("drop")).Absolute().Left(0).Right(0).Height(4).Radius(2).Background(p.Primary).PassThrough()
	if after {
		line.Bottom(-2.5)
	} else {
		line.Top(-2.5)
	}
	line.Children(func() {
		ui.Box(c.Key("dot")).Absolute().Left(0).Top(-2).Size(8, 8).Radius(4).Background(p.Primary).PassThrough()
	})
}

// RailChosen marks b, the rail's chosen destination, in the package's
// navigation accent (sidebar.accent.*), as the sidebar marks its chosen row;
// without one it keeps Kit's selected look.
func RailChosen(c *ui.Context, b ui.Element, chosen bool) ui.Element {
	p := theme.Of(c)
	switch {
	case chosen && p.SidebarAccent.A > 0:
		b.Background(p.SidebarAccent).TextColor(p.SidebarAccentForeground)
	case chosen || b.Hovered():
		b.TextColor(p.Foreground)
	default:
		b.TextColor(p.MutedForeground)
	}
	return b
}

func drawRailDot(c *ui.Context, el ui.Element) {
	p := theme.Of(c)
	el.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(ui.Rect{X: r.X + r.W - 12, Y: r.Y + 6, W: 6, H: 6}, p.Danger, 3)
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
