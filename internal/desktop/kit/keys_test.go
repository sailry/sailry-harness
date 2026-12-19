package kit

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestKitShortcutNames(t *testing.T) {
	for key, name := range map[ui.Key]string{
		ui.KeyA: "A", ui.KeyZ: "Z", ui.Key0: "0", ui.Key9: "9", ui.KeyF1: "F1", ui.KeyF12: "F12",
		ui.KeyBackslash: "\\", ui.KeyLeft: "←", ui.KeySpace: "Space", ui.KeyUnknown: "?",
	} {
		if got := KeyName(key); got != name || KeyText(0, key) != name {
			t.Errorf("key %v: name %q, shortcut %q, want %q", key, got, KeyText(0, key), name)
		}
	}
	want := "Ctrl+Alt+Shift+Super+B"
	if runtime.GOOS == "darwin" {
		want = "⌃⌥⇧⌘B"
	}
	if got := KeyText(ui.Ctrl|ui.Alt|ui.Shift|ui.Super, ui.KeyB); got != want {
		t.Errorf("shortcut = %q, want %q", got, want)
	}
}
