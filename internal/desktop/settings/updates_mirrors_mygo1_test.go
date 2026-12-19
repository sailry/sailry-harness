//go:build mygo1

package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestUpdateMirrorPicker(t *testing.T) {
	m := NewModel(preview.SettingsData())
	m.UpdateActions = &UpdateActions{MirrorHosts: []string{"first.example", "second.example"}}
	w := ui.NewTesterWith(func() { c := ui.Current(); updates(c, m) }, 800, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	w.SetLocale("en")
	w.Frame()
	click := func(s string) {
		t.Helper()
		if err := w.Click(s); err != nil {
			t.Fatalf("%s: %v %v", s, err, w.Texts())
		}
		w.Frame()
		w.Frame()
	}
	b, ok := w.AccessByRole(ui.RoleButton, "Download mirrors")
	if !ok {
		t.Fatal(w.Texts())
	}
	w.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
	w.Frame()
	w.Frame()
	click("second.example")
	click("first.example")
	if !slices.Equal(m.Updater.Mirrors, []string{"second.example", "first.example"}) {
		t.Fatal(m.Updater.Mirrors)
	}
	click("second.example")
	if !slices.Equal(m.Updater.Mirrors, []string{"first.example"}) {
		t.Fatal(m.Updater.Mirrors)
	}
	click("GitHub direct")
	if len(m.Updater.Mirrors) != 0 {
		t.Fatal(m.Updater.Mirrors)
	}
}
