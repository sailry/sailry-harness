package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSearchDefaultAndRetryActions(t *testing.T) {
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	en := func(key string) string { return catalog.In("en", key) }
	s := settings.NewLive()
	s.SetNativePages(assembly.SettingsPages)
	s.Open(settings.Search)
	s.Search = settings.SearchSettingsState{Loaded: true, Connected: true, DefaultDriver: "auto", Drivers: []settings.SearchDriver{{ID: "model"}}}
	var actions []string
	s.SearchActions = &settings.SearchActions{
		SetDefault:    func(driver string) { actions = append(actions, driver) },
		SetFallback:   func(bool) { actions = append(actions, "fallback") },
		Retry:         func() bool { actions = append(actions, "retry"); return true },
		ForgetPending: func() { actions = append(actions, "forget") },
		Reload:        func() { actions = append(actions, "reload") },
	}
	view := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 900, 700, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	t.Cleanup(view.Close)
	view.Frame()
	click := func(role ui.AccessRole, label string) {
		t.Helper()
		x, ok := view.AccessByRole(role, label)
		if !ok || x.Disabled {
			t.Fatalf("no enabled %q control: %q", label, view.Texts())
		}
		view.ClickAt(x.Bounds.Center())
		view.Frame()
		view.Advance(time.Second)
	}
	click(ui.RoleSwitch, en("search_fallback"))
	click(ui.RoleMenuButton, en("search_default_driver"))
	s.Refresh()
	view.Frame()
	click(ui.RoleMenuItem, en("search_driver_model"))
	if fallback, ok := view.AccessByRole(ui.RoleSwitch, en("search_fallback")); !ok || !fallback.Disabled || s.Search.DefaultDriver != "model" {
		t.Fatalf("choosing the model driver did not disable fallback: %+v", fallback)
	}
	s.Search.Retryable = true
	s.Refresh()
	view.Frame()
	if driver, ok := view.AccessByRole(ui.RoleMenuButton, en("search_default_driver")); !ok || !driver.Disabled {
		t.Fatal("unknown result allows changing the default driver")
	}
	click(ui.RoleButton, en("search_retry"))
	click(ui.RoleButton, en("search_reload"))
	if !slices.Equal(actions, []string{"fallback", "model", "retry", "forget", "reload"}) {
		t.Fatalf("actions = %v", actions)
	}
}

func TestSearchEditorKeepsDraftAcrossDeliveries(t *testing.T) {
	for _, id := range []string{"searxng", "model"} {
		t.Run(id, func(t *testing.T) {
			assembly := shell.Assemble(Register)
			catalog := i18n.New(assembly.Locales...)
			en := func(key string) string { return catalog.In("en", key) }
			s := settings.NewLive()
			s.SetNativePages(assembly.SettingsPages)
			s.Open(settings.Search)
			s.Search = settings.SearchSettingsState{Loaded: true, Connected: true, DefaultDriver: "auto", Drivers: []settings.SearchDriver{{ID: id}}}
			var saved settings.SearchDriverDraft
			var complete func(bool, bool)
			s.SearchActions = &settings.SearchActions{SaveDriver: func(d settings.SearchDriverDraft, done func(bool, bool)) { saved, complete = d, done }}
			view := uitest.New(func(c *ui.Context) {
				i18n.Bind(c, catalog)
				settings.Page(c, s, nil, settings.Look{})
			}, 980, 950, 1, "en", uitest.Quiet)
			defer view.Close()
			defer uitest.CheckSignals(t, view)
			view.Frame()
			click := func(label string) {
				t.Helper()
				if err := view.Click(en(label)); err != nil {
					t.Fatalf("%s: %v: %v", label, err, view.Texts())
				}
				view.Frame()
				view.Advance(time.Second)
			}
			click("search_more")
			click("settings_edit")
			if id == "searxng" {
				field, ok := view.AccessByRole(ui.RoleTextField, en("search_endpoint"))
				if !ok {
					t.Fatal("missing endpoint")
				}
				view.ClickAt(field.Bounds.Center())
				view.Type("https://")
				view.Frame()
			}
			before := len(view.Remakes())
			for range 4 {
				s.Search.Drivers = slices.Clone(s.Search.Drivers)
				s.Search.ModelOptions = []kit.ModelOption{{ID: "service/example", Name: "Example"}}
				actions := *s.SearchActions
				s.SearchActions = &actions
				s.Refresh()
				view.Frame()
			}
			for _, r := range view.Remakes()[before:] {
				if r.Remade() {
					t.Errorf("equivalent delivery replaced editor content: %+v", r)
					break
				}
			}
			if id == "searxng" {
				view.Type("search.example")
				view.Frame()
				field, ok := view.AccessByRole(ui.RoleTextField, en("search_endpoint"))
				if !ok || field.Value != "https://search.example" {
					t.Fatalf("lost endpoint focus or draft: %q", field.Value)
				}
				s.Search.Revision++
				s.Search.Drivers[0].Endpoint = "https://new.example"
				s.Refresh()
				view.Frame()
				click("search_reload")
			}
			click("settings_save")
			if complete == nil || saved.Driver != id || id == "searxng" && saved.Endpoint != "https://new.example" {
				t.Fatal("save did not use the current draft")
			}
			complete(true, false)
			view.Frame()
			if _, ok := view.AccessByRole(ui.RoleButton, en("settings_save")); ok {
				t.Fatal("saved editor stayed open")
			}
		})
	}
}
