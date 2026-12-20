package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestOpenProviderPreset(t *testing.T) {
	m := For(settings.New())
	m.Live, m.Catalog.Bundled = true, true
	method := viewmodel.Method{Node: "local", ID: "local/package:account:cloud", Name: "Cloud", Auth: viewmodel.AuthPlugin, Login: "provider_access_login"}
	m.Brands = []viewmodel.Brand{{ID: "cloud", Methods: []viewmodel.Method{{ID: "other"}, method}}}
	m.ProviderActions.NewID = func() string { return "fresh" }
	if m.OpenProviderPreset(nil, "other", method.ID, "") || m.OpenProviderPreset(nil, "local", "missing", "") {
		t.Fatal("unavailable preset was accepted")
	}
	if !m.OpenProviderPreset(nil, "local", method.ID, "") || !m.provider.open || !m.provider.login() || m.provider.step != stepConfigure || m.provider.id != "fresh" || m.provider.method.ID != method.ID {
		t.Fatal("the login form did not open for the selected preset")
	}
	if m.OpenProviderPreset(nil, "local", method.ID, "") {
		t.Fatal("a second request replaced an open draft")
	}
	m.CloseProviderEditor("")
	m.Channels = []viewmodel.Channel{{Node: "local", ID: "saved", Brand: "cloud"}}
	if !m.OpenProviderPreset(nil, "local", method.ID, "saved") || m.revealed != "local/saved" || m.family != "cloud" || m.provider.open {
		t.Fatal("existing channel did not open its native management row")
	}
}

func TestWelcomePluginAccountLogin(t *testing.T) {
	const node = "local"
	assembly := shell.Assemble(Register)
	catalog := i18n.New(assembly.Locales...)
	m := For(settings.NewLive())
	m.Catalog.Bundled = true
	method := viewmodel.Method{Node: node, ID: "local/package:example:account", Name: "Example", Locales: map[string]string{"zh-CN": "Example CN", "zh-TW": "Example TW"}, Auth: viewmodel.AuthPlugin, Login: "provider_access_login", API: "plugin", Endpoint: "https://example.test/v1"}
	m.Brands = []viewmodel.Brand{{Node: node, ID: "example", Name: method.Name, Methods: []viewmodel.Method{method}}}
	m.ProviderActions.NewID = func() string { return "draft" }
	m.ProviderActions.Hosts = func() []settings.ProviderHost {
		return []settings.ProviderHost{{Node: node, Local: true, Connected: true}}
	}
	var saved, authorized int
	m.ProviderActions.Save = func(draft settings.ProviderDraft, done func(settings.ProviderSaveResult)) {
		if draft.Channel.Auth != viewmodel.AuthPlugin || draft.Channel.Node != node || len(draft.Channel.Models) != 0 {
			t.Fatalf("wrong plugin login draft: %+v", draft.Channel)
		}
		saved++
		done(settings.ProviderSaveResult{Succeeded: []string{node}, TargetIDs: map[string]string{node: "saved"}})
	}
	m.ProviderActions.SignIn = func(target, id string) {
		if saved != 1 || target != node || id != "saved" {
			t.Fatalf("login target %q/%q", target, id)
		}
		authorized++
	}
	chosen := ui.NewSignal(false)
	view := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		i18n.Bind(c, catalog)
		ui.Dynamic(func() {
			c.Locale()
			if !chosen.Get() {
				m.Picker(c, func() { chosen.Set(true) }, func() { chosen.Set(false) })
			} else {
				providerEditorDialog(c, m)
			}
		})
	}, 800, 680, 1, "", ui.TesterOptions{})
	t.Cleanup(view.Close)
	defer checkProviderSignals(t, view)
	for _, tc := range []struct{ locale, label string }{
		{"en", "Example"}, {"zh-CN", "Example CN"}, {"zh-TW", "Example TW"}, {"de", "Example"}, {"zh-CN", "Example CN"},
	} {
		view.SetLocale(tc.locale)
		view.Frame()
		if _, ok := view.AccessByRole(ui.RoleButton, tc.label); !ok {
			t.Fatalf("missing localized login for %s: %v", tc.locale, view.Texts())
		}
	}
	if err := view.Click("Example CN"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Advance(time.Second)
	view.Frame()
	if m.provider.name != "Example CN" || m.provider.method.ID != method.ID || m.Brands[0].Methods[0].Name != "Example" {
		t.Fatal("localized selection lost its preset or mutated the catalog")
	}
	if !chosen.Get() || authorized != 0 || saved != 0 {
		t.Fatal("picker bypassed confirmation")
	}
	if err := view.Click(catalog.In("zh-CN", "provider_save_login")); err != nil {
		t.Fatalf("%v %v", err, view.Texts())
	}
	view.Frame()
	if saved != 1 || authorized != 1 {
		t.Fatalf("saved=%d authorized=%d %v", saved, authorized, view.Texts())
	}
}
