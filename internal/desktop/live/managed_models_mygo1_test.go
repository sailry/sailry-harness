//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestManagedModelsWithoutProviderSettings(t *testing.T) {
	var signIns int
	var offered []kit.ModelOption
	assembly := shell.Assembly{
		EnableProjects: true,
		ModelPickerHooks: &kit.ModelPickerHooks{OnEmptyClick: func(*ui.Context) bool {
			signIns++
			return true
		}},
		ModelPickerRenderer: func(_ *ui.Context, view kit.ModelPickerView) bool {
			if view.OpenSettings != nil {
				t.Fatal("picker exposed a missing settings page")
			}
			offered = view.Models
			return false // Exercise the built-in picker with the same catalog.
		},
	}
	f := selectionWindowWithAssembly(t, selectionSnapshot(), assembly)
	r, w := f.r, f.window
	r.newDraft(nil)
	r.App.Notify()
	w.Frame()
	if r.App.Settings.HasSection(settings.Providers) || r.App.ProviderUI != nil {
		t.Fatal("provider settings registered without their module")
	}
	empty := i18n.In("en", "composer_no_model")
	checkEmpty := func() {
		t.Helper()
		manage := i18n.In("en", "composer_manage_models")
		addProvider := i18n.In("en", "composer_notice_no_model")
		for _, node := range w.AccessAll() {
			if node.Name == manage || node.Description == addProvider || node.Description == manage {
				t.Fatalf("unavailable provider setup offered: %+v", node)
			}
		}
		if len(r.models()) != 0 || !w.HasText(empty) {
			t.Fatalf("expected an empty account catalog: %q", w.Texts())
		}
	}
	checkEmpty()
	click(t, w, ui.RoleButton, empty)
	if signIns != 1 || r.App.Page != shell.ConversationPage {
		t.Fatalf("account hook calls=%d, page=%s", signIns, r.App.Page)
	}
	// SyncManagedProvider and RemoveManagedProvider publish these events.
	provider := protocol.ConversationProvider{
		ID: protocol.ProviderID{1}, Enabled: true, Name: "Account", ManagedSource: "account", Revision: 1,
		Api: protocol.ConversationModelApiChatCompletions, DefaultModel: "chat-basic",
		Models: []protocol.ConversationModel{
			{ID: "chat-basic", DisplayName: new("Account Basic"), Tools: true},
			{ID: "gpt-5", DisplayName: new("Account Pro"), Tools: true, Badge: "Pro"},
		},
	}
	f.event(t, "provider_changed", provider)
	r.workers.Wait()
	w.Frame()
	comp := r.App.Composer(r.App.FocusedConversation())
	// OpenModelList refreshes the toolbar itself. A second global refresh
	// would retire the newly opened picker's selection ticket.
	comp.OpenModelList()
	w.Frame()
	if len(offered) != 2 || offered[1].Name != "Account Pro" || offered[1].ManagedSource != "account" || offered[1].Badge != "Pro" {
		t.Fatalf("unexpected managed catalog: %+v, UI %q", offered, w.Texts())
	}
	click(t, w, ui.RoleListItem, "Account Pro")
	cfg, _, err := r.composerConfig(comp, composer.Message{Model: comp.Model})
	if err != nil || cfg.Provider != provider.ID || cfg.Model != "gpt-5" {
		t.Fatalf("account selection = %s/%s, error %v", cfg.Provider, cfg.Model, err)
	}
	f.event(t, "provider_removed", protocol.EventProviderRemovedPayload{ID: provider.ID})
	w.Frame()
	checkEmpty()
	r.App.ModelPickerHooks = nil
	r.App.Notify()
	w.Frame()
	checkEmpty()
	for _, name := range []string{empty, i18n.In("en", "composer_select_model")} {
		if _, ok := w.AccessByRole(ui.RoleButton, name); ok {
			t.Fatalf("offered %q without an account hook or settings page", name)
		}
	}
	r.openNodeSettings(settings.Providers)
	if r.App.Page != shell.ConversationPage {
		t.Fatal("an unavailable settings target changed the active page")
	}
	r.App.Navigate(shell.SettingsPage)
	r.App.Notify()
	w.Frame()
	if _, ok := w.AccessNamed(i18n.In("en", "settings_providers")); ok {
		t.Fatal("provider settings appeared in navigation")
	}
}
