package shell

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestQuietShellHeaders(t *testing.T) {
	check := func(t *testing.T, a *App, tt *ui.Tester) {
		t.Helper()
		still(tt)
		before := len(tt.Remakes())
		for range 4 {
			a.Notify()
			tt.Frame()
		}
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() && r.Retired > 0 && strings.Contains(r.At, "/shell/header.go:") {
				t.Errorf("unchanged header remounted: %+v", r)
			}
		}
	}
	t.Run("host and metrics", func(t *testing.T) {
		a, tt := newFastTester(t)
		a.openHost("remote", false)
		a.Metrics = true
		a.Notify()
		check(t, a, tt)
		h, _ := a.hostPage()
		h.Name = "Renamed device"
		a.Notify()
		tt.Frame()
		if !tt.HasText(h.Name) {
			t.Error("missing device rename")
		}
	})
	t.Run("project", func(t *testing.T) {
		a, tt := newFastTester(t)
		p := a.Data.Projects[0]
		a.OpenProject(p, ProjectActions{})
		a.Notify()
		still(tt)
		updated := *p
		a.Data.Projects[0] = &updated
		check(t, a, tt)
		updated.Name = "Renamed project"
		a.Notify()
		tt.Frame()
		if !tt.HasText(updated.Name) {
			t.Error("missing project rename")
		}
		openHostMore(t, tt)
		clickItem(t, tt, i18n.In("en", "project_edit"))
		if a.Sidebar.Draft().Project != &updated {
			t.Fatal("menu action kept the previous project snapshot")
		}
	})
	t.Run("terminal", func(t *testing.T) {
		a, tt := newFastTester(t)
		a.OpenWorkspaceTerminal("fixed", "Stable terminal")
		a.Notify()
		check(t, a, tt)
		a.workspaceTerminal("fixed").Title = "Renamed terminal"
		a.Notify()
		tt.Frame()
		if !tt.HasText("Renamed terminal") {
			t.Error("missing terminal rename")
		}
	})
	t.Run("empty selection and plugin", func(t *testing.T) {
		a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
		a.Hooks.PluginPage = func(*ui.Context, string) { ui.Text("Body") }
		tt := uitest.Fast(a.View, 1280, 820, "en")
		defer tt.Close()
		defer uitest.CheckSignals(t, tt)
		check(t, a, tt)
		a.pluginPage = "fixture"
		a.SetPluginFeatures([]Feature{{ID: "fixture", Label: "extension name"}})
		a.Navigate(PluginPage)
		a.Notify()
		check(t, a, tt)
		a.SetPluginFeatures([]Feature{{ID: "fixture", Label: "new extension name"}})
		a.Notify()
		tt.Frame()
		if !tt.HasText("new extension name") {
			t.Error("missing new feature name")
		}
		title := "Plugin tab"
		a.Hooks.PluginTitle = func(*ui.Context) bool { ui.Text(title); return true }
		a.Hooks.PluginHeaderKey = func() PluginHeaderKey { return PluginHeaderKey{Generation: 1, Body: title} }
		a.Notify()
		tt.Frame()
		check(t, a, tt)
		title = "New plugin tab"
		a.Notify()
		tt.Frame()
		if !tt.HasText(title) {
			t.Fatal("bound plugin title did not update")
		}
		a.Hooks.PluginHeaderKey = nil
		a.Notify()
		tt.Frame()
		title = "Snapshot title"
		a.Notify()
		tt.Frame()
		if !tt.HasText(title) {
			t.Fatal("custom plugin snapshot did not refresh")
		}
	})
	t.Run("plugin without a feature", func(t *testing.T) {
		a, tt := newFastTester(t)
		a.Hooks.PluginPage = func(*ui.Context, string) { ui.Text("Body") }
		a.Navigate(PluginPage)
		a.Notify()
		check(t, a, tt)
		a.SelectedConversation().Title = "Updated selection"
		a.Notify()
		tt.Frame()
		if !tt.HasText("Updated selection") {
			t.Fatal("plugin fallback kept the old title")
		}
	})
	t.Run("settings detail", func(t *testing.T) {
		a, tt := newFastTester(t)
		a.Navigate(SettingsPage)
		a.Settings.Details = &settings.Detail{Kind: settings.DetailSkill}
		a.Notify()
		check(t, a, tt)
		a.Settings.Details.Kind = settings.DetailTheme
		a.Settings.Refresh()
		tt.Frame()
		if !tt.HasText(i18n.In("en", "market_theme_details")) {
			t.Error("missing updated details title")
		}
	})
}
