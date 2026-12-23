package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func testThemeWindow(t *testing.T, view func(*ui.Context)) {
	t.Helper()
	tt := ui.NewTester(func() { view(ui.Current()) }, 200, 100)
	t.Cleanup(tt.Close)
	tt.Frame()
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked theme reads: %v", reads)
	}
}

func testThemed(_ *ui.Context, theme *ui.Theme, view func()) {
	ui.Themed(theme).Children(view)
}

func showTestPreview(t *testing.T, art *Decoration) func() {
	t.Helper()
	show := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Show(show, func() { art.BindPreview(ui.Box()) })
	}, 20, 20)
	t.Cleanup(tt.Close)
	tt.Frame()
	return func() {
		show.Set(false)
		tt.Frame()
	}
}

func TestWindowPicturesFollowAppearanceAndClose(t *testing.T) {
	variant := func(bitmap *diskBitmap) *Variant {
		art := &Decoration{pic: &picture{loads: []*diskBitmap{bitmap}}}
		return &Variant{Assets: map[string]*Decoration{"window": art}}
	}
	light, dark := &diskBitmap{value: new(ui.Bitmap)}, &diskBitmap{value: new(ui.Bitmap)}
	pkg := &Package{ID: "window-test", Light: variant(light), Dark: variant(dark)}
	previous := Packages()
	SetInstalled([]*Package{pkg})
	t.Cleanup(func() { SetInstalled(previous[1:]) })

	system := ui.NewTester(func() { Apply(ui.Current(), pkg.ID, System) }, 200, 100)
	fixed := ui.NewTester(func() { ApplyWithScheme(ui.Current(), pkg.ID, "ocean", Light) }, 200, 100)
	system.SetDark(false)
	fixed.SetDark(true)
	if light.owners != 2 || dark.owners != 0 {
		t.Errorf("initial light/dark owners = %d/%d, want 2/0", light.owners, dark.owners)
	}
	system.SetDark(true)
	if light.owners != 1 || dark.owners != 1 || light.value == nil {
		t.Error("system appearance change lost the fixed window's picture or missed the dark picture")
	}
	fixed.Close()
	if light.value != nil || dark.value == nil {
		t.Error("closing the light window retained its picture or released the dark window's")
	}
	system.Close()
	if dark.value != nil || dark.owners != 0 {
		t.Error("closing the last window retained its picture")
	}
}
