package shell

import (
	"fmt"
	"image/color"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// zoomTester is newTester that also reports the window's zoom and the
// content's width in its last frame.
func zoomTester(t *testing.T) (*App, *ui.Tester, *[2]float32) {
	t.Helper()
	// Mount the provider dialog before registering shortcuts. Keep the rail
	// below ten destinations so Cmd+0 is Reset, not the tenth rail command.
	a := New(preview.Load())
	assembly := TestHarnessAssembly()
	a.translations = i18n.New(assembly.Locales...)
	a.Settings.SetNativePages(assembly.SettingsPages)
	a.ProviderUI = assembly.ProviderUI(a.Settings)
	seen := &[2]float32{}
	tt := uitest.New(func(c *ui.Context) {
		a.View(c)
		size := c.Size()
		ui.Effect(func() { seen[0], seen[1] = c.Zoom(), size.Get().Width })
	}, 1280, 820, 1, "en", opaque)
	t.Cleanup(tt.Close)
	tt.Frame()
	return a, tt, seen
}

// In steps the interface size, then past its largest the conversation's text
// size; Out takes those text steps back before the interface size, and keeps
// a text size the user chose; Reset returns both to their defaults.
func TestViewZoomSteps(t *testing.T) {
	a := New(preview.Load())
	m := a.Settings.Model
	m.TextSize = 16
	for i, step := range []struct {
		id    string
		level int
		text  float64
	}{
		{ViewZoomIn, 1, 16}, {ViewZoomIn, 2, 16}, {ViewZoomIn, 3, 16},
		{ViewZoomIn, 3, 17}, {ViewZoomIn, 3, 18}, {ViewZoomIn, 3, 18},
		{ViewZoomOut, 3, 17}, {ViewZoomOut, 3, 16}, {ViewZoomOut, 2, 16},
		{ViewZoomOut, 1, 16}, {ViewZoomOut, 0, 16}, {ViewZoomOut, 0, 16},
	} {
		if !a.runViewZoom(step.id) {
			t.Fatalf("%d: %s was not a zoom command", i, step.id)
		}
		if m.ViewZoom != step.level || m.TextSize != step.text {
			t.Fatalf("%d %s: level %d, text %v; want %d, %v", i, step.id, m.ViewZoom, m.TextSize, step.level, step.text)
		}
	}
	// A text size chosen elsewhere ends the steps In added: Out lowers the
	// interface size and keeps it.
	for range 4 {
		a.runViewZoom(ViewZoomIn)
	}
	if m.ViewZoom != 3 || m.TextSize != 17 {
		t.Fatalf("level %d, text %v", m.ViewZoom, m.TextSize)
	}
	m.TextSize = 15
	a.runViewZoom(ViewZoomOut)
	if m.ViewZoom != 2 || m.TextSize != 15 {
		t.Fatalf("after a chosen text size Out shows level %d, text %v", m.ViewZoom, m.TextSize)
	}
	a.runViewZoom(ViewZoomReset)
	if m.ViewZoom != 0 || m.TextSize != settings.DefaultTextSize {
		t.Fatalf("reset to level %d, text %v", m.ViewZoom, m.TextSize)
	}
	if a.runViewZoom("app.settings") || m.ViewZoom != 0 {
		t.Error("another command changed the zoom")
	}
}

// handleCenter is the middle of a column's resize handle labelled label, in
// the window's DIPs.
func handleCenter(t *testing.T, tt *ui.Tester, label string) (x, y float32) {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if info.Name == label && info.Bounds.H > 200 && info.Bounds.W < 20 {
			return info.Bounds.X + info.Bounds.W/2, info.Bounds.Y + info.Bounds.H/2
		}
	}
	t.Fatalf("no resize handle %q", label)
	return 0, 0
}

func TestSplitGutterFollowsViewZoom(t *testing.T) {
	a, tt := newTester(t)
	splitTwo(t, a, tt)
	composer := i18n.In("en", "composer")
	if err := tt.Focus(composer); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	left, right := *a.panes.handle(session(preview.Big)), *a.panes.handle(session(themeChat))
	for _, level := range []int{0, len(preferences.ViewZoomLevels) - 1, 0} {
		a.Settings.ViewZoom = level
		a.Notify()
		settle(tt)
		if !left.Valid() || !right.Valid() || left != *a.panes.handle(session(preview.Big)) || right != *a.panes.handle(session(themeChat)) {
			t.Fatalf("at %d%% zoom, split panes were replaced", preferences.ViewZoomLevels[level])
		}
		if !tt.Focused(composer) || !left.FocusWithin() {
			t.Fatalf("at %d%% zoom, the first pane lost composer focus", preferences.ViewZoomLevels[level])
		}
		var handle ui.Rect
		for _, item := range tt.AccessAll() {
			if item.Role == ui.RoleSplitter && item.Name == "" && item.Bounds.H > handle.H {
				handle = item.Bounds
			}
		}
		if !near(handle.W, cardGap) {
			t.Fatalf("at %d%% zoom, split handle %v; want width %d window DIPs", preferences.ViewZoomLevels[level], handle, cardGap)
		}
	}
}

func TestViewZoomAdaptsSidebar(t *testing.T) {
	a, tt, seen := zoomTester(t)
	tt.Key(ui.Cmd, ui.KeyP)
	settle(tt)
	nav, details := i18n.In("en", "sidebar_toggle"), i18n.In("en", "details")
	navX, _ := handleCenter(t, tt, nav)
	panelX, _ := handleCenter(t, tt, details)
	main := a.mainLayoutWidth
	saved := a.prefs()
	// The resize handle bisects the gap between the two cards.
	if want := float32(RailWidth+cardGap/2) + saved.NavWidth; !near(navX, want) {
		t.Fatalf("100%% sidebar edge %v, want %v", navX, want)
	}
	lastEdge := navX
	for i, level := range preferences.ViewZoomLevels {
		a.Settings.ViewZoom = i
		a.Notify()
		settle(tt)
		z := float32(level) / 100
		if seen[0] != z || !near(seen[1], 1280/z) {
			t.Fatalf("%d%%: zoom %v, content %v wide", level, seen[0], seen[1])
		}
		button, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "projects"))
		wantRail := float32(RailWidth)
		if level == 150 {
			wantRail = 72
		}
		if !ok || !near(button.Bounds.W, RailButton*z) || !near(2*button.Bounds.X+button.Bounds.W, wantRail) {
			t.Errorf("%d%%: rail button %+v is not centered in %v window DIPs", level, button.Bounds, wantRail)
		}
		x, _ := handleCenter(t, tt, nav)
		limit := navX + 56 + (wantRail - RailWidth)
		if i > 0 && x <= lastEdge || i == 0 && !near(x, navX) || x > limit && !near(x, limit) {
			t.Errorf("%d%%: sidebar edge %v, previous %v, at 100%% %v", level, x, lastEdge, navX)
		}
		lastEdge = x
		if x, _ := handleCenter(t, tt, details); !near(x, panelX) {
			t.Errorf("%d%%: the panel's edge at %v, at 100%% %v", level, x, panelX)
		}
		if want := main - (x - navX) - 2*(z-1); !near(a.mainLayoutWidth*z, want) {
			t.Errorf("%d%%: the conversation %v window DIPs wide, want %v", level, a.mainLayoutWidth*z, want)
		}
		if p := a.prefs(); p.NavWidth != saved.NavWidth || p.PanelWidth != saved.PanelWidth || !a.PanelOpen {
			t.Errorf("%d%%: saved widths %v, %v, panel open %v", level, p.NavWidth, p.PanelWidth, a.PanelOpen)
		}
	}
	// A drag moves the edge as far on the window as the pointer, and the
	// width is saved at 100%. Give the full drag room next to the 150% rail.
	tt.Resize(1320, 820)
	settle(tt)
	x, y := handleCenter(t, tt, nav)
	tt.PressButton(ui.Point{X: x, Y: y}, 0, 1)
	tt.MoveTo(ui.Point{X: x + 20, Y: y})
	tt.MoveTo(ui.Point{X: x + 40, Y: y})
	tt.ReleaseButton(ui.Point{X: x + 40, Y: y}, 0)
	settle(tt)
	if !near(a.NavWidth, saved.NavWidth+40) {
		t.Errorf("a 40 DIP drag at 150%% made the sidebar %v, from %v", a.NavWidth, saved.NavWidth)
	}
	if got, _ := handleCenter(t, tt, nav); !near(got, x+40) {
		t.Errorf("the dragged edge is at %v, want %v", got, x+40)
	}
	a.PanelWidth = 420
	a.Notify()
	narrowW := 720 + a.PanelWidth
	tt.Resize(narrowW, 820)
	settle(tt)
	if got, _ := handleCenter(t, tt, nav); !near(got, narrowW-MainMin-a.PanelWidth-2.5*cardGap-2*seen[0]) || !near(a.mainLayoutWidth*seen[0], MainMin) {
		t.Errorf("the zoom allowance must yield at the main minimum: edge %v, main %v", got, a.mainLayoutWidth*seen[0])
	}

	// At the minimum Desktop width, preserve the fitted details and the main
	// area's width instead of adding zoom padding to a full window.
	tt.Resize(1024, 820)
	a.Settings.ViewZoom = 0
	a.Notify()
	settle(tt)
	baseEdge, _ := handleCenter(t, tt, nav)
	baseDetails, _ := handleCenter(t, tt, details)
	baseMain := a.mainLayoutWidth
	if !a.panes.Drop(session(preview.Big), session(themeChat), panes.Right) {
		t.Fatal("cannot split the conversation")
	}
	a.focusPane(session(preview.Big))
	group := a.panes.Displayed()
	group.Sizes[0], group.Sizes[1] = 0.4, 0.6
	shares := slices.Clone(group.Sizes)
	a.Settings.ViewZoom = len(preferences.ViewZoomLevels) - 1
	a.Notify()
	settle(tt)
	fitEdge, _ := handleCenter(t, tt, nav)
	fitDetails, _ := handleCenter(t, tt, details)
	// Only the main card's two scaled borders take extra space from navigation.
	if !near(baseDetails, 1024-1.5*cardGap-PanelMin) || !near(baseMain, MainMin) ||
		!near(fitEdge, baseEdge-2*(seen[0]-1)) || !near(fitDetails, baseDetails) || !near(a.mainLayoutWidth*seen[0], baseMain) {
		t.Errorf("zoom consumed the main or details area in a narrow window: nav %v→%v, details %v→%v, main %v→%v",
			baseEdge, fitEdge, baseDetails, fitDetails, baseMain, a.mainLayoutWidth*seen[0])
	}
	if a.panes.Displayed() != group || !slices.Equal(group.Sizes, shares) || !near(a.NavWidth, saved.NavWidth+40) {
		t.Fatal("narrow zoom changed the saved width or split shares")
	}
}

// Derive both gutters from the transcript rather than the handles' own
// labels. The hover, pointer hit and actual drag must use the same strip.
func TestCardResizeGutters(t *testing.T) {
	a, tt, seen := zoomTester(t)
	tt.Key(ui.Cmd, ui.KeyP)
	a.PanelWidth = 400
	for _, tc := range []struct {
		width, zoom int
		scale       float32
	}{{1280, 0, 1}, {1440, len(preferences.ViewZoomLevels) - 1, 2}} {
		tt.Resize(float32(tc.width), 820)
		tt.SetScale(tc.scale)
		a.Settings.ViewZoom = tc.zoom
		a.Notify()
		settle(tt)
		z := seen[0]
		for _, side := range []struct {
			key string
			dir float32
		}{{"sidebar_toggle", 1}, {"details", -1}} {
			log, _ := conversationLayoutRects(t, tt)
			x := log.X - z - cardGap/2
			if side.dir < 0 {
				x = log.X + log.W + z + cardGap/2
			}
			label := i18n.In("en", side.key)
			center, y := handleCenter(t, tt, label)
			if !near(center, x) {
				t.Fatalf("%s at zoom %v: center %v, want %v", label, z, center, x)
			}
			// Both borders and the entire space between them are draggable.
			// The adjacent content keeps its own pointer targets.
			border := cardGap/2 + z/2
			for _, offset := range []float32{-border - z, border + z, -border, -cardGap/2 + 1, 0, cardGap/2 - 1, border} {
				tt.MoveTo(ui.Point{X: x + offset, Y: y - 80})
				if got, want := tt.Cursor() == style.CursorResizeEW, offset >= -border && offset <= border; got != want {
					t.Fatalf("%s at zoom %v: resize cursor %v at offset %v", label, z, got, offset)
				}
			}
			at := func(dx, dy float32) color.RGBA {
				return tt.Image().RGBAAt(int((x+dx)*tc.scale), int((y+dy)*tc.scale))
			}
			// The cards' shadows darken the sides of the gutter.
			// Compare the same centerline before and during hover.
			tt.MoveTo(ui.Point{X: 1, Y: 1})
			gutter := at(0, 0)
			tt.MoveTo(ui.Point{X: x, Y: y - 80})
			if at(0, 0) == gutter || at(0, -80) != gutter || at(-4, 0) != at(-4, -80) {
				t.Fatalf("%s at zoom %v: hover grip not short and centered", label, z)
			}
			tt.MoveTo(ui.Point{X: 1, Y: 1})
			if at(0, 0) != gutter {
				t.Fatalf("%s at zoom %v: grip remains visible after hover", label, z)
			}
			start := x - side.dir*border
			tt.PressButton(ui.Point{X: start, Y: y - 80}, 0, 1)
			tt.MoveTo(ui.Point{X: start + side.dir*12, Y: y - 80})
			tt.ReleaseButton(ui.Point{X: start + side.dir*12, Y: y - 80}, 0)
			settle(tt)
			if edge, _ := handleCenter(t, tt, label); !near(edge, x+side.dir*12) {
				t.Fatalf("%s at zoom %v: dragging from border moved %v to %v", label, z, x, edge)
			}
		}
	}
}

// A narrow window can temporarily compress navigation. Dragging the
// splitter must start at its visible position, even with a larger saved width.
func TestFittedSidebarDrag(t *testing.T) {
	for i, level := range preferences.ViewZoomLevels {
		t.Run(fmt.Sprintf("%d%%", level), func(t *testing.T) {
			a, tt, _ := zoomTester(t)
			a.Settings.ViewZoom = i
			a.NavWidth, a.PanelWidth = 280, 420
			a.Notify()
			tt.Key(ui.Cmd, ui.KeyP)
			tt.Resize(1024, 820)
			settle(tt)
			nav := i18n.In("en", "sidebar_toggle")
			x, y := handleCenter(t, tt, nav)
			width := x - RailWidth - cardGap/2
			main := a.mainLayoutWidth * float32(level) / 100
			if width >= 280 || a.NavWidth != 280 || !near(main, MainMin) {
				t.Fatalf("expected a compressed sidebar, got %v saved %v, main %v", width, a.NavWidth, main)
			}
			drag := func(dx float32) float32 {
				t.Helper()
				tt.PressButton(ui.Point{X: x, Y: y}, 0, 1)
				tt.MoveTo(ui.Point{X: x + dx/2, Y: y})
				tt.MoveTo(ui.Point{X: x + dx, Y: y})
				tt.ReleaseButton(ui.Point{X: x + dx, Y: y}, 0)
				settle(tt)
				edge, _ := handleCenter(t, tt, nav)
				return edge
			}
			if edge := drag(10); !near(edge, x) || a.NavWidth != 280 {
				t.Fatalf("a blocked drag moved the edge %v to %v or changed the saved width to %v", x, edge, a.NavWidth)
			}
			if edge := drag(-10); !near(edge, x-10) || !near(a.NavWidth, width-10) {
				t.Fatalf("dragging left 10 from %v moved the edge to %v and saved width %v", x, edge, a.NavWidth)
			}
		})
	}
}

// Appearance holds the interface size and the conversation's text size,
// which Conversation no longer shows.
func TestAppearanceSizeSettings(t *testing.T) {
	a, tt, seen := zoomTester(t)
	a.Navigate(SettingsPage)
	a.Settings.Open(settings.Conversation)
	a.Notify()
	tt.Frame()
	textSize := i18n.In("en", "settings_message_text_size")
	if tt.HasText(textSize) {
		t.Error("Conversation still shows the text size")
	}
	a.Settings.Open(settings.Appearance)
	a.Notify()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "settings_view_size")) || !tt.HasText(textSize) || !tt.HasText("150%") {
		t.Fatalf("Appearance shows %q", tt.Texts())
	}
	if err := tt.Click("125%"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.Settings.ViewZoom != 2 || seen[0] != 1.25 {
		t.Fatalf("choosing 125%% set level %d, zoom %v", a.Settings.ViewZoom, seen[0])
	}
}

// The keys run the commands as the window's: not while the Shortcuts page
// records a key, which takes it instead, nor behind a modal dialog. They
// need the dispatcher's hook (shortcuts.go).
func TestViewZoomKeys(t *testing.T) {
	a, tt, seen := zoomTester(t)
	m := a.Settings.Model
	key := func(mods ui.Modifiers, k ui.Key) {
		tt.Key(mods, k)
		settle(tt)
	}
	key(ui.Cmd, ui.KeyEqual)
	key(ui.Cmd|ui.Shift, ui.KeyEqual)
	if m.ViewZoom != 2 || seen[0] != 1.25 {
		t.Fatalf("two steps in: level %d, zoom %v", m.ViewZoom, seen[0])
	}
	key(ui.Cmd, ui.KeyEqual)
	key(ui.Cmd, ui.KeyEqual)
	if m.ViewZoom != 3 || m.TextSize != settings.DefaultTextSize+1 {
		t.Fatalf("past the largest size: level %d, text %v", m.ViewZoom, m.TextSize)
	}
	key(ui.Cmd, ui.KeyMinus)
	key(ui.Cmd, ui.KeyMinus)
	if m.ViewZoom != 2 || m.TextSize != settings.DefaultTextSize {
		t.Fatalf("two steps out: level %d, text %v", m.ViewZoom, m.TextSize)
	}
	key(ui.Cmd, ui.Key0)
	if m.ViewZoom != 0 || seen[0] != 1 {
		t.Fatalf("reset: level %d, zoom %v", m.ViewZoom, seen[0])
	}

	a.Navigate(SettingsPage)
	a.Settings.Open(settings.Shortcuts)
	a.Settings.Keys.Record(settings.Registry[0].ID)
	a.Notify()
	tt.Frame()
	key(ui.Cmd, ui.KeyEqual)
	if m.ViewZoom != 0 {
		t.Error("a key being recorded zoomed the window")
	}
	a.Settings.Keys.Cancel()

	a.Welcome.SetOpen(true)
	a.Notify()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "onboarding_title", "app", "Sailry")) {
		t.Fatal("the welcome dialog did not open")
	}
	key(ui.Cmd, ui.KeyEqual)
	if m.ViewZoom != 0 {
		t.Error("a key behind the welcome dialog zoomed the window")
	}
}
