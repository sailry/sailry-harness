package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOnShortcutOncePreservesKeyDispatch(t *testing.T) {
	var runs, escaped, typing, child int
	tt := ui.NewTester(func() {
		ui.Column().OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods == ui.Cmd && ev.Key == ui.KeyR {
				escaped++
				return true
			}
			return false
		}).Children(func() {
			pane := ui.Column()
			OnShortcutOnce(pane, ui.Cmd, ui.KeyR, func() { runs++ })
			OnShortcutOnce(pane, 0, ui.KeyJ, func() { typing++ })
			pane.Children(func() {
				ui.TextInput(ui.NewSignal("")).Label("Query").AutoFocus()
				ui.ButtonBase().Label("Child").OnShortcut(ui.Cmd, ui.KeyR, func() { child++ })
			})
		})
	}, 320, 200)
	defer tt.Close()
	tt.Frame()
	if !tt.Focused("Query") {
		t.Fatal("text input is not focused")
	}
	tt.Key(0, ui.KeyJ)
	tt.KeyRepeat(0, ui.KeyJ)
	tt.KeyPress(ui.Cmd, ui.KeyR)
	tt.KeyRepeat(ui.Cmd, ui.KeyR)
	tt.KeyRelease(ui.Cmd, ui.KeyR)
	tt.Key(ui.Cmd, ui.KeyR)
	if err := tt.Focus("Child"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyR)
	if runs != 2 || escaped != 0 || typing != 0 || child != 1 {
		t.Fatalf("actions=%d, escaped=%d, typing=%d, child=%d", runs, escaped, typing, child)
	}
}
