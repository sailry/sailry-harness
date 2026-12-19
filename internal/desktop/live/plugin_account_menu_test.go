//go:build !mygo1

package live

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginAccountMenu(t *testing.T) {
	const path = "dev.sailry.platform/desktop/settings.js"
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Digest, info.Summary.Enabled = "sample-account", strings.Repeat("b", 64), true
	info.Summary.Compatibility.Kind = "compatible"
	ext := protocol.DefaultPluginExtension()
	page := protocol.DefaultPluginDesktopSettings()
	page.Navigation.Label, page.Entry, page.AccountMenu, page.FullWidth = "Account", new(path), true, true
	ext.SettingsPage, info.Extension = &page, &ext
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins = protocol.NodeID{1}, []protocol.PluginSummary{info.Summary}
	source := &pluginViewTestNode{snapshot: snapshot, bundle: make(chan link.Response, 2), reads: make(chan protocol.Request, 4)}
	r := pluginViewFixture(t, source)
	r.packages.infos[info.Summary.Name] = info
	bundle := protocol.PluginDesktopBundle{
		Package: packageReference(info.Summary), Entry: path,
		Files: map[string]string{path: `import {View,div} from "gpui-kit";
import {Button} from "gpui-component";
import {accountMenu, accountSettingsTab, openAccountSettings} from "sailry/sdk";
export default class extends View{
  render(){
    if(!accountMenu()) return div().child("Settings tab " + accountSettingsTab());
    return div().w_full().v_flex().p_3().gap_3()
      .child(div().h(260).child("Account summary"))
      .child(new Button("usage").w_full().label("Show usage").on_click((_e,cx)=>cx.spawn(async ()=>{await openAccountSettings("usage");})));
  }
}`},
	}
	for range 2 {
		source.bundle <- link.Response{Output: protocol.Output{Kind: "plugin_view", Data: bundle}}
	}
	tester := ui.NewTester(func(view *ui.Context) {
		theme.Apply(view, "", theme.Dark)
		r.mu.Lock()
		queued := r.queue
		r.queue = nil
		r.mu.Unlock()
		for _, apply := range queued {
			apply(view)
		}
		r.pluginViewsFrame(view)
		ui.Row(view).Fill().Children(func() {
			ui.Column(view.Key("rail")).Width(48).FillHeight().Children(func() {
				ui.Spacer(view)
				for _, slot := range r.App.RailBottomSlots {
					slot.Render(view.Key(slot.ID), shell.RailSlotContext{ButtonSize: 36})
				}
			})
			if r.App.Page == shell.SettingsPage {
				r.renderPluginSettingsContent(view.Key("page"), r.pluginViews.settings[r.App.Settings.Section])
			}
		})
		r.pluginViewsAfterFrame()
	}, 800, 560)
	tester.SetLocale("en")
	tester.Frame()
	if len(r.pluginViews.accounts) != 1 || r.pluginViews.accounts[0].signedIn || len(r.pluginViews.mounts) != 0 {
		t.Fatal("the signed-out account must be visible before running its code")
	}
	if err := tester.Click("Account"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	r.workers.Wait()
	tester.Frame()
	if !tester.HasText("Account summary") || len(source.reads) != 1 {
		for _, m := range r.pluginViews.mounts {
			t.Logf("menu failure: %v", m.failure)
		}
		t.Fatalf("missing account popover: %v", tester.Texts())
	}
	// The body grows after the asynchronous mount. Its last row must be
	// reachable immediately, including by scrolling a short window.
	if btn, ok := tester.AccessByRole(ui.RoleButton, "Show usage"); !ok || btn.Bounds.H < 20 || btn.Bounds.Y+btn.Bounds.H > 560 {
		t.Fatalf("action clipped after menu expanded: %+v", btn.Bounds)
	}
	tester.SetSize(800, 240)
	tester.Frame()
	tester.Move(130, 120)
	tester.Scroll(130, 120, 0, 600)
	tester.Frame()
	if err := tester.Click("Show usage"); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until) && !tester.HasText("Settings tab usage"); {
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tester.HasText("Settings tab usage") || r.pluginViews.accounts[0].open || len(source.reads) != 2 || len(r.pluginViews.mounts) != 1 {
		t.Fatalf("settings or release failed, page=%v, mounts=%d, texts=%v", r.App.Page, len(r.pluginViews.mounts), tester.Texts())
	}
}

func TestPluginAccountRailIdentity(t *testing.T) {
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Digest, info.Summary.Enabled = "cloud", strings.Repeat("b", 64), true
	info.Summary.Compatibility.Kind = "compatible"
	ext := protocol.DefaultPluginExtension()
	page := protocol.DefaultPluginDesktopSettings()
	page.Entry, page.AccountMenu = new("dev.sailry.platform/account.js"), true
	page.Navigation.Label = "Cloud account"
	preset := protocol.DefaultConversationPresetsPreset()
	preset.ID, preset.Offered = "cloud", true
	ext.Actions = []protocol.PluginAction{protocol.PluginActionProvideModels}
	ext.ModelProviders = []protocol.ConversationPresetsPreset{preset}
	ext.SettingsPage, info.Extension = &page, &ext
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins = protocol.NodeID{1}, []protocol.PluginSummary{info.Summary}
	current := providerRouteFixture()
	current.Enabled, current.Authentication = true, protocol.AuthenticationPlugin
	current.Preset = &protocol.ConversationPresetsPresetRef{Source: protocol.ConversationPresetsSource{Kind: "package", Data: protocol.ConversationPresetsSourcePackagePayload{Name: info.Summary.Name}}, ID: preset.ID}
	current.Credential = &protocol.CredentialRef{Node: snapshot.Node, ID: protocol.NewCredentialID()}
	foreign := current
	foreign.ID = protocol.NewProviderID()
	foreign.Credential = &protocol.CredentialRef{Node: snapshot.Node, ID: protocol.NewCredentialID()}
	foreign.Preset = &protocol.ConversationPresetsPresetRef{Source: protocol.ConversationPresetsSource{Kind: "package", Data: protocol.ConversationPresetsSourcePackagePayload{Name: "unrelated"}}, ID: preset.ID}
	snapshot.Providers = []protocol.ConversationProvider{foreign, current}
	r := pluginViewFixture(t, &pluginViewTestNode{snapshot: snapshot})
	r.packages.infos[info.Summary.Name] = info
	r.initProviders()
	r.authorizations.credentialKey = r.providerCredentialKey(snapshot.Providers)
	r.authorizations.credentials[current.Credential.ID] = protocol.Credential{Provider: current.ID, AccountLabel: new("  测试账号 ")}
	r.authorizations.credentials[foreign.Credential.ID] = protocol.Credential{Provider: foreign.ID, AccountLabel: new("other")}
	r.projectPluginSettings(nil)
	a := r.pluginViews.railAccount(packageReference(info.Summary))
	if a == nil || !a.signedIn || a.initial != "测" {
		t.Fatal("avatar did not use the local provider's first character")
	}
	a.open = true
	r.authorizations.credentials[current.Credential.ID] = protocol.Credential{Provider: current.ID, Revoked: true}
	r.projectPluginSettings(nil)
	if !a.open || a.signedIn || a.initial != "" {
		t.Fatal("revocation must clear the old account without recreating the visible popover")
	}
	replacement := a.entry
	replacement.scope.Package.Digest = strings.Repeat("c", 64)
	r.projectPluginAccounts([]pluginSettingsEntry{replacement})
	if len(r.pluginViews.accounts) != 1 || r.pluginViews.accounts[0].open || r.pluginViews.railAccount(a.entry.scope.Package) != nil {
		t.Fatal("changed package inherited a visible menu")
	}
}
