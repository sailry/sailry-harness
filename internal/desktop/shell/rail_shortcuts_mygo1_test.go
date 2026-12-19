//go:build mygo1

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestRailHintDelayAndRelease(t *testing.T) {
	a, tt := newFastTester(t)
	tt.HoldModifiers(ui.Cmd)
	// HoldModifiers and Advance each paint one 16 ms frame.
	tt.Advance(499*time.Millisecond - 2*16*time.Millisecond)
	if a.railHint(0) != "" || a.Sidebar.NewChatHint != "" {
		t.Fatal("hints appeared before the hold delay")
	}
	tt.Advance(time.Millisecond)
	if r, ok := tt.Find("1"); !ok || r.X >= RailWidth || a.Sidebar.NewChatHint != "N" {
		t.Fatalf("missing hints at 500ms: %v, %q, %q", r, a.railHints, a.Sidebar.NewChatHint)
	}
	if _, ok := tt.Find("N"); !ok {
		t.Fatal("no shortcut on the workspace pencil")
	}
	tt.HoldModifiers(0)
	tt.Frame()
	if a.railHint(0) != "" || a.Sidebar.NewChatHint != "" {
		t.Fatal("hints remained on release")
	}
	tt.HoldModifiers(ui.Cmd)
	tt.Frame()
	tt.Advance(time.Second)
	tt.SetWindowActive(false)
	tt.Frame()
	if a.railHint(0) != "" || a.Sidebar.NewChatHint != "" {
		t.Fatal("hints remained after deactivation")
	}
}

func TestRailPositionsAndOverrides(t *testing.T) {
	a, tt := newFastTester(t)
	files, git := a.nativePage(FilesPage).Feature.ID, a.nativePage(GitPage).Feature.ID
	a.features = []string{"unavailable", git, files}
	a.unpinned[git] = true
	a.Notify()
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.Page != FilesPage {
		t.Fatal("unavailable or unpinned pages consumed a position")
	}
	a.unpinned[git] = false
	a.Notify()
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.Page != GitPage {
		t.Fatal("position did not follow pinning")
	}
	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if !a.more {
		t.Fatal("More did not take the next position")
	}
	a.more = false
	a.Settings.Keys.Record("conversation.new")
	a.Settings.Keys.Take(settings.Chord{Mods: ui.Cmd, Key: ui.Key2})
	a.Notify()
	tt.HoldModifiers(0)
	tt.Frame()
	tt.HoldModifiers(ui.Cmd)
	tt.Frame()
	tt.Advance(time.Second)
	if a.railHint(1) != "" || a.railHint(2) != "3" || a.Sidebar.NewChatHint != "2" {
		t.Fatalf("rebound new chat conflicts with the rail: %q %q", a.railHints, a.Sidebar.NewChatHint)
	}
}

func TestRailZeroOnlyOverridesZoomWithBadge(t *testing.T) {
	a, tt := newFastTester(t)
	a.Settings.ViewZoom = 1
	a.Notify()
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if a.Settings.ViewZoom != 0 || a.more {
		t.Fatal("quick Cmd+0 failed to reset zoom")
	}
	a.Settings.ViewZoom = 1
	a.Notify()
	tt.HoldModifiers(ui.Cmd)
	tt.Frame()
	tt.Advance(time.Second)
	if a.railHint(9) != "0" {
		t.Fatalf("expected a tenth position, got %q", a.railHints)
	}
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if !a.more || a.Settings.ViewZoom != 1 {
		t.Fatal("marked Cmd+0 should open More without zooming")
	}
}

func TestPanelToggleShortcutHint(t *testing.T) {
	a, tt := newFastTester(t)
	bounds := panelToggleButton(t, tt).Bounds
	tt.HoldModifiers(ui.Cmd)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if r, ok := tt.Find("D"); !ok || r.X < bounds.X+bounds.W/2 || r.Y+r.H/2 >= bounds.Y+bounds.H/2 || panelToggleButton(t, tt).Bounds != bounds {
		t.Fatalf("panel hint %v, button %v", r, bounds)
	}
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	if !a.PanelOpen {
		t.Fatal("Cmd+D did not open the right sidebar")
	}
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	if a.PanelOpen {
		t.Fatal("Cmd+D did not fold the right sidebar")
	}
	a.Settings.Keys.Record("panel.toggle")
	a.Settings.Keys.Take(settings.Chord{Mods: ui.Cmd, Key: ui.KeyJ})
	a.Notify()
	tt.Frame()
	if a.panelHint != "J" {
		t.Fatalf("hint did not follow rebound key: %q", a.panelHint)
	}
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	if a.PanelOpen {
		t.Fatal("old key still toggles the panel")
	}
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Frame()
	if !a.PanelOpen {
		t.Fatal("new key did not toggle the panel")
	}
	a.Settings.Keys.Record("panel.toggle")
	a.Settings.Keys.Clear()
	a.Notify()
	tt.Frame()
	if a.panelHint != "" {
		t.Fatal("disabled shortcut retained a hint")
	}
}

func TestPanelShortcutYieldsToCodeEditor(t *testing.T) {
	a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	menu := a.Menu("en", func(string) {})
	key := func() string {
		for _, group := range menu {
			for _, item := range group.Submenu {
				if item.ID == "panel.toggle" {
					return item.Accelerator
				}
			}
		}
		t.Fatal("missing panel toggle")
		return ""
	}
	var st *editor.State
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		a.context = c
		a.changes = ui.NewSignal(uint64(0))
		a.requests = a.changes
		a.shortcuts(c)
		ui.Effect(func() { a.Observe(); a.dispatchCommands(c) })
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			kit.Code(c, ui.Column().Style(style.Width(style.Fill)), "hello hello", kit.CodeOptions{Editable: true, Bind: func(state *editor.State) { st = state }})
			ui.ButtonBase().Label("Outside").Style(style.Size(80, 32))
		})
	}, 300, 110, "en")
	t.Cleanup(tt.Close)
	tt.ClickAt(ui.Point{X: 12, Y: 9})
	tt.Frame()
	tt.HoldModifiers(ui.Cmd)
	settle(tt)
	if !st.Focused() || key() != "" || a.panelHint != "" {
		t.Fatalf("editor focus %v, menu key %q, hint %q", st.Focused(), key(), a.panelHint)
	}
	st.Select(0, 5)
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	if len(st.Selections()) != 2 || a.PanelOpen {
		t.Fatalf("selections %v, panel open %v", st.Selections(), a.PanelOpen)
	}
	outside, _ := tt.AccessByRole(ui.RoleButton, "Outside")
	tt.ClickAt(ui.Point{X: outside.Bounds.X + 10, Y: outside.Bounds.Y + 10})
	settle(tt)
	if key() != Accelerator(ui.Cmd, ui.KeyD) {
		t.Fatalf("menu key not restored: %q", key())
	}
}
