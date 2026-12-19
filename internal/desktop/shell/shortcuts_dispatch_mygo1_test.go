//go:build mygo1

package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
)

func TestRetainedShortcutsAndMenuDispatch(t *testing.T) {
	a, tt := newFastTester(t)
	calls := 0
	a.Hooks.Refresh = func() { calls++ }
	for range 3 {
		a.Notify()
		tt.Frame()
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyR)
	if calls != 1 {
		t.Fatalf("one shortcut ran %d times after model updates", calls)
	}
	a.Do("host.refresh")
	a.Do("host.refresh")
	tt.Frame()
	if calls != 3 || len(a.sent) != 0 {
		t.Fatalf("menu commands: calls=%d pending=%v", calls, a.sent)
	}
	a.Notify()
	tt.Frame()
	if calls != 3 {
		t.Fatalf("a later sync replayed a command: calls=%d", calls)
	}
}

func TestSplitRetainsTerminalAcrossResizes(t *testing.T) {
	a, tt := newFastTester(t)
	mounts := 0
	a.Panel.TerminalActions = &panel.TerminalActions{Pane: func(c *ui.Context, id string) {
		mounts++
		ui.Text(id)
	}}
	terminal := splitThree(t, a, tt)
	pane := *a.panes.handle(terminal)
	if mounts != 1 || !pane.Valid() {
		t.Fatalf("initial terminal: mounts=%d valid=%v", mounts, pane.Valid())
	}
	for _, width := range []float32{780, 1500, 1180} {
		tt.Resize(width, 820)
		a.Notify()
		tt.Frame()
		if mounts != 1 || !pane.Valid() || *a.panes.handle(terminal) != pane {
			t.Fatalf("width %v remounted terminal: mounts=%d valid=%v", width, mounts, pane.Valid())
		}
	}
}
