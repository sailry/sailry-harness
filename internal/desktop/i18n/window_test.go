package i18n

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAssemblyCatalogFollowsWindowLocale(t *testing.T) {
	catalog := windowTestCatalog()
	var window *ui.Context
	tt := ui.NewTester(func() {
		window = ui.Current()
		BindAssembly(window, catalog)
		ui.Text(T(window, "module_title", "name", "Sailry"))
		ui.Text(func() string { return T(window, "settings") })
	}, 300, 150)
	t.Cleanup(func() {
		tt.Close()
		if assemblies[window] != nil {
			t.Error("closed window retained its assembly")
		}
	})
	for _, locale := range []string{"en", "zh-CN", "en"} {
		tt.SetLocale(locale)
		tt.Frame()
		if !tt.HasExactText(catalog.In(locale, "module_title", "name", "Sailry")) || !tt.HasExactText(In(locale, "settings")) {
			t.Fatalf("%s: %q", locale, tt.Texts())
		}
	}
	if len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatalf("untracked=%v, writes=%v", tt.Untracked(), tt.OwnedWrites())
	}
}

func TestBindUsesWindowAssembly(t *testing.T) {
	assembled := windowTestCatalog()
	var first, second *ui.Context
	mounts := 0
	a := ui.NewTester(func() {
		mounts++
		first = ui.Current()
		Bind(first, assembled)
		ui.Text(func() string { return T(first, "module_title", "name", "Sailry") })
		ui.Text(func() string { return T(first, "settings") })
		ui.Text(func() string {
			if status, ok := Lookup(first, "module_status"); ok {
				return status
			}
			return "missing"
		})
	}, 300, 150)
	t.Cleanup(func() {
		a.Close()
		if windowCatalogs[first] != nil {
			t.Error("closed window retained its catalog")
		}
	})
	b := ui.NewTester(func() {
		second = ui.Current()
		Bind(second, nil)
		ui.Text(func() string { return T(second, "module_title", "name", "Sailry") })
	}, 300, 150)
	t.Cleanup(b.Close)
	a.Frame()
	b.Frame()
	if !a.HasExactText("Module for Sailry") || !b.HasExactText("module_title") || In("en", "module_title") != "module_title" {
		t.Fatalf("initial windows: %q, %q", a.Texts(), b.Texts())
	}
	a.SetLocale("zh-CN")
	a.Frame()
	if !a.HasExactText("Sailry的模块") || !a.HasExactText("Ready") || !a.HasExactText(In("zh-CN", "settings")) {
		t.Fatalf("localized window: %q", a.Texts())
	}
	Bind(first, nil)
	Bind(second, assembled)
	a.Frame()
	b.Frame()
	if !a.HasExactText("module_title") || !a.HasExactText("missing") || !b.HasExactText("Module for Sailry") {
		t.Fatalf("rebound windows: %q, %q", a.Texts(), b.Texts())
	}
	if mounts != 1 || len(a.Untracked()) != 0 || len(a.OwnedWrites()) != 0 {
		t.Fatalf("mounts=%d, untracked=%v, owned writes=%v", mounts, a.Untracked(), a.OwnedWrites())
	}
}
