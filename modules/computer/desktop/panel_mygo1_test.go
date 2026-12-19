//go:build mygo1

package desktop

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestCanvasClickNormLetterboxingAndZoom(t *testing.T) {
	// Container 400x400 with 800x400 (2:1) image -> at 1.0x fitted is 400x200 centered vertically (Y: 120..320).
	bounds := ui.Rect{X: 10, Y: 20, W: 400, H: 400}
	if _, _, ok := canvasClickNorm(bounds, 800, 400, 1, 0, 0, 210, 50); ok {
		t.Fatal("click in top letterbox bar should be ignored")
	}
	nx, ny, ok := canvasClickNorm(bounds, 800, 400, 1, 0, 0, 210, 220)
	if !ok {
		t.Fatal("expected center click to hit image")
	}
	if math.Abs(nx-0.5) > 0.01 || math.Abs(ny-0.5) > 0.01 {
		t.Fatalf("center click = (%.3f, %.3f), want (0.5, 0.5)", nx, ny)
	}

	// At 2.0x zoom with panX=+100, rendered rect is 800x400 centered at (210+100, 220) -> X: -90..710, Y: 20..420.
	// Clicking canvas center (210, 220) corresponds to (210 - (-90)) / 800 = 300/800 = 0.375.
	nx, ny, ok = canvasClickNorm(bounds, 800, 400, 2, 100, 0, 210, 220)
	if !ok {
		t.Fatal("expected zoomed center click to hit image")
	}
	if math.Abs(nx-0.375) > 0.01 || math.Abs(ny-0.5) > 0.01 {
		t.Fatalf("zoomed click = (%.3f, %.3f), want (0.375, 0.5)", nx, ny)
	}
}

func TestRenderComputerPanelStates(t *testing.T) {
	catalog := i18n.New(Locales)

	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	img.Set(0, 0, color.RGBA{R: 50, G: 100, B: 150, A: 255})
	bmp := ui.NewBitmap(img)
	defer bmp.ReleasePixels()

	pausedToggled := false
	var clicks int
	var clickY float64

	state := &panel.State{
		Live: true,
		ComputerView: panel.ComputerCanvasView{
			Zoom:     2.0,
			PanX:     20,
			WindowID: "w-1",
		},
		ComputerActions: &panel.ComputerActions{
			State: func() panel.ComputerSnapshot {
				return panel.ComputerSnapshot{
					Available:        true,
					Enabled:          true,
					Local:            true,
					SelectedWindowID: "w-1",
					SelectedApp:      "Safari",
					Windows: []panel.ComputerWindow{
						{ID: "w-1", App: "Safari", Title: "Docs", Width: 800, Height: 600},
					},
					Frame:          bmp,
					FrameWidth:     200,
					FrameHeight:    100,
					AIActive:       true,
					HighlightX:     0.5,
					HighlightY:     0.5,
					HighlightUntil: time.Now().Add(time.Second),
				}
			},
			TogglePause: func() { pausedToggled = true },
			ClickAt: func(_, y float64) {
				clicks++
				clickY = y
			},
		},
	}

	snapshot := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, catalog)
		ui.Dynamic(func() { snapshot.Get(); renderComputerPanel(c, state, panel.Tab{Kind: panel.Computer}) })
	}, 520, 600)

	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()

	if tt.HasText("AI controlling window") || tt.HasText("Scroll to zoom, click to interact") {
		t.Fatal("the preview must not reserve a status or hint row")
	}
	for _, hidden := range []string{"Scroll down", "Refresh windows", "Take over"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, hidden); ok {
			t.Fatalf("button %q should not appear over the preview", hidden)
		}
	}
	clickButton := func(label string) {
		t.Helper()
		if _, ok := tt.AccessByRole(ui.RoleButton, label); !ok {
			t.Fatalf("missing button %q", label)
		}
		tt.Click(label)
		tt.Frame()
	}
	if !tt.HasText("200%") {
		t.Fatal("expected visible 200% zoom reset action")
	}
	clickButton("200%")
	if state.ComputerView.Zoom != 1.0 || state.ComputerView.PanX != 0 {
		t.Fatalf("expected 200%% click to reset zoom, got %+v", state.ComputerView)
	}
	clickButton("Pause")
	if !pausedToggled {
		t.Fatal("Pause click did not invoke TogglePause")
	}
	if clicks != 0 {
		t.Fatal("overlay actions also clicked the mirrored window")
	}
	assertCenter := func() {
		t.Helper()
		before := clicks
		tt.ClickAt(ui.Point{X: 260, Y: 300})
		tt.Frame()
		if clicks != before+1 || math.Abs(clickY-0.5) > 0.01 {
			t.Fatalf("full-panel center: clicks=%d, y=%.3f", clicks, clickY)
		}
	}
	assertCenter()
	snap := state.ComputerActions.State()
	snap.AIActive = false
	state.ComputerActions.State = func() panel.ComputerSnapshot { return snap }
	snapshot.Set(snapshot.Peek() + 1)
	tt.Frame()
	if tt.HasText("Scroll to zoom, click to interact") {
		t.Fatal("idle preview shows redundant instructions")
	}
	assertCenter()
	snap.Frame = nil
	snap.FrameError = "agent-desktop screenshot failed: WINDOW_NOT_FOUND: Window 'w-99369' was not found"
	snap.WindowGone = true
	snap.SelectedApp, snap.SelectedWindowID = "", ""
	snap.Windows = []panel.ComputerWindow{
		{ID: "w-1", App: "WeChat"}, {ID: "w-2", App: "App Store", Title: "Apps"},
		{ID: "w-3", App: "App Store"}, {ID: "w-4", App: "App Store"},
		{ID: "w-5", App: "Notes"}, {ID: "w-5", App: "Notes"},
	}
	var selected string
	state.ComputerActions.SelectWindow = func(id string) { selected = id }
	refreshed := false
	state.ComputerActions.RefreshWindows = func() { refreshed = true }
	tt.Resize(260, 500)
	snapshot.Set(snapshot.Peek() + 1)
	tt.Frame()
	if tt.HasText(snap.FrameError) || !tt.HasText("Window is no longer available") || tt.HasText("App Store") {
		t.Fatal("a missing window should show a short status and a collapsed picker")
	}
	clickButton("Refresh windows")
	if !refreshed {
		t.Fatal("refresh did not reach the mirror")
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, "Choose window"); !ok {
		t.Fatal("missing window menu trigger")
	}
	tt.Click("Choose window")
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"App Store — Apps", "App Store (1)", "App Store (2)", "Notes"} {
		if !tt.HasText(label) {
			t.Fatalf("missing window %q", label)
		}
	}
	tt.Click("App Store (2)")
	tt.Frame()
	if selected != "w-4" || len(computerWindowOptions(snap.Windows)) != 5 {
		t.Fatalf("duplicate window selection: %q", selected)
	}
	snap.WindowGone = false
	snapshot.Set(snapshot.Peek() + 1)
	tt.SetLocale("zh-CN")
	tt.Frame()
	if !tt.HasText("暂时无法预览") || tt.HasText(snap.FrameError) {
		t.Fatal("unexpected technical error in Chinese preview")
	}
	snap.FrameError, snap.Windows = "", nil
	snapshot.Set(snapshot.Peek() + 1)
	tt.Frame()
	if !tt.HasText("暂无可预览的窗口") {
		t.Fatal("missing empty state")
	}
}

func TestComputerPanelNotRegisteredOrRestored(t *testing.T) {
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, shell.Assemble(Register))
	if app.Panel.Offers(panel.Computer) {
		t.Fatal("expected panel.Computer to be hidden from launcher and '+' menu")
	}
	tab := panel.Tab{Kind: panel.Computer}
	if app.Panel.ValidTab(tab) {
		t.Fatal("a saved computer mirror must not be restored")
	}
	app.Panel.Show(tab)
	if app.Panel.Active == tab {
		t.Fatal("unexpected computer mirror activation")
	}
}
