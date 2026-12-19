//go:build mygo1

package live

import (
	"github.com/sailry/sailry-harness/internal/protocol"
	"strings"
	"testing"
)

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
