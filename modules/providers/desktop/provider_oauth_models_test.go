//go:build !mygo1

package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestOAuthProviderDiscoversUsingEditedSettings(t *testing.T) {
	m := testController()
	m.Live = true
	m.Catalog = preview.Catalog{}
	old := preview.ChannelModel{ID: "saved-model", Name: "Saved model"}
	m.Brands = []preview.Brand{{ID: "fixture", Methods: []preview.Method{{
		ID: "oauth", API: "responses", Auth: preview.AuthOAuth, Login: "provider_access_login", OAuth: [4]string{"0.160.1", "Sailry"},
	}}}}
	channel := preview.Channel{ID: "channel", Name: "OAuth Fixture", Auth: preview.AuthOAuth,
		Method: "oauth", API: "responses", Revision: 2, Models: []preview.ChannelModel{old}}
	editor := &m.provider
	editor.edit(m, &channel)
	editor.oauth = [4]string{"0.171.0", "Custom Client"}
	var queried *settings.ProviderDraft
	m.ProviderActions.Discover = func(draft settings.ProviderDraft, finish func([]preview.ChannelModel)) {
		queried = &draft
		finish([]preview.ChannelModel{{ID: "fresh-model", Name: "Fresh model"}})
	}
	tester := ui.NewTesterWith(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		providerEditorDialog(c, m)
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	tester.SetLocale("en")
	tester.Frame()
	tester.Frame()
	label := testCatalog.In("en", "provider_discover")
	button, ok := tester.AccessByRole(ui.RoleButton, label)
	if !ok || button.Disabled {
		t.Fatalf("missing or disabled model update button %q", label)
	}
	tester.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	tester.Advance(time.Second)
	tester.Frame()
	if queried == nil || queried.OAuth != editor.oauth || queried.ExpectedRevision != channel.Revision {
		t.Fatalf("model update did not carry the edited OAuth settings: %+v", queried)
	}
	if len(editor.models) != 2 || editor.models[0].id != old.ID || editor.models[1].id != "fresh-model" {
		t.Fatalf("model update did not merge the account response: %+v", editor.models)
	}
}

func TestNewOAuthChannelHidesModelsSectionUntilEdit(t *testing.T) {
	m := testController()
	m.Live = true
	m.Catalog = preview.Catalog{Bundled: true}
	method := preview.Method{
		ID: "copilot", Name: "Copilot", API: "chat_completions", Auth: preview.AuthOAuth, Login: "provider_access_login",
	}
	m.Brands = []preview.Brand{{ID: "github", Name: "GitHub", Methods: []preview.Method{method}}}
	m.provider.add(m)
	m.provider.configure(method)

	tester := ui.NewTesterWith(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		providerEditorDialog(c, m)
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	tester.SetLocale("en")
	tester.Frame()
	tester.Frame()

	if _, ok := tester.AccessByRole(ui.RoleButton, testCatalog.In("en", "provider_discover")); ok {
		t.Fatal("new OAuth add dialog should not show Update models button")
	}
	if _, ok := tester.AccessByRole(ui.RoleButton, testCatalog.In("en", "provider_add_model")); ok {
		t.Fatal("new OAuth add dialog should not show Add model button")
	}
	if tester.HasText(testCatalog.In("en", "provider_models_empty")) {
		t.Fatal("new OAuth add dialog should not show empty models placeholder")
	}
	if !tester.HasText(testCatalog.In("en", "provider_oauth_auto_models_hint")) {
		t.Fatalf("new OAuth add dialog missing auto-fetch hint: %q", tester.Texts())
	}
}

func TestOAuthChannelRowShowsDiscoveringAndOneClickRetry(t *testing.T) {
	m := testController()
	m.Live = true
	synced := ""
	m.ProviderActions.SyncModels = func(node, id string) {
		synced = node + "/" + id
	}
	m.Channels = []preview.Channel{
		{ID: "loading-ch", Node: "local", Name: "Copilot", Auth: preview.AuthOAuth, SignedIn: true, Enabled: true, DiscoveringModels: true},
		{ID: "failed-ch", Node: "local", Name: "Claude", Auth: preview.AuthOAuth, SignedIn: true, Enabled: true, ModelError: "upstream timeout"},
	}

	tester := ui.NewTesterWith(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		m.render(c)
	}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	tester.SetLocale("en")
	tester.Frame()
	tester.Frame()

	if !tester.HasText(testCatalog.In("en", "provider_discovering_models")) {
		t.Fatalf("missing discovering models label: %q", tester.Texts())
	}
	retryLabel := testCatalog.In("en", "provider_retry_models")
	btn, ok := tester.AccessByRole(ui.RoleButton, retryLabel)
	if !ok {
		t.Fatalf("missing one-click retry button %q in %q", retryLabel, tester.Texts())
	}
	tester.ClickAt(btn.Bounds.X+btn.Bounds.W/2, btn.Bounds.Y+btn.Bounds.H/2)
	tester.Frame()
	if synced != "local/failed-ch" {
		t.Fatalf("SyncModels called with %q, want local/failed-ch", synced)
	}
}
