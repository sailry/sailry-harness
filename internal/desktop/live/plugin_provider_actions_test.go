package live

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	providerdesktop "github.com/sailry/sailry-harness/modules/providers/desktop"
)

func TestPluginProviderWorkspace(t *testing.T) {
	address := "https://example.test/account/"
	preset := protocol.DefaultConversationPresetsPreset()
	preset.ID, preset.Name, preset.Offered, preset.Homepage = "cloud", "Cloud", true, &address
	preset.Auth = protocol.ConversationPresetsAuth{Kind: "plugin", Data: protocol.ConversationPresetsAuthPluginPayload{Flow: "sign-in"}}
	preset.Routes = []protocol.ConversationPresetsRoute{{Protocol: protocol.ConversationPresetsProtocolOpenAiChatCompletions, Endpoint: "https://example.test/v1"}}
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Digest, info.Summary.Enabled = "account", strings.Repeat("b", 64), true
	info.Summary.Compatibility.Kind = "compatible"
	info.Extension = &protocol.PluginExtension{Actions: []protocol.PluginAction{protocol.PluginActionProvideModels}, ModelProviders: []protocol.ConversationPresetsPreset{preset}}
	scope := protocol.DefaultPluginContext()
	scope.Package, scope.Surface.Kind = packageReference(info.Summary), "workspace"
	source := protocol.ConversationPresetsSource{Kind: "package", Data: protocol.ConversationPresetsSourcePackagePayload{Name: info.Summary.Name}}
	entry := protocol.DefaultConversationPresetsEntry()
	entry.Package, entry.Source, entry.Preset = &scope.Package, source, preset
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins, snapshot.ModelCatalog.Bundled = protocol.NodeID{1}, []protocol.PluginSummary{info.Summary}, true
	transport := &conversationTestTransport{snapshot: snapshot}
	transport.handle = func(request protocol.Request) (link.Response, bool) {
		if request.Command.Kind != "list_channel_presets" {
			return link.Response{}, false
		}
		listing := protocol.DefaultConversationPresetsListing()
		listing.Entries = []protocol.ConversationPresetsEntry{entry}
		return link.Response{Output: protocol.Output{Kind: "channel_presets", Data: listing}}, true
	}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, shell.Assemble(providerdesktop.Register))
	r := &Runtime{Preferences: &preferences.Store{Data: preferences.Default()}, controller: controller, App: app, ctx: t.Context(), packages: newPackageState()}
	r.packages.infos[info.Summary.Name] = info
	r.initPluginViews()
	app.Hooks.PluginPage = func(*ui.Context, string) {}
	defer r.closePluginViews()
	r.pluginViews.navigation["fixture"] = pluginNavigationEntry{owner: r, info: info, scope: scope}
	app.SetPluginFeatures([]shell.Feature{{ID: "fixture", Label: "Account fixture", Icon: icons.Puzzle, DefaultPinned: true}})
	tester := ui.NewTester(func() { app.View(ui.Current()) }, 960, 600)
	defer tester.Close()
	tester.Frame()
	if err := tester.Click("Account fixture"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	key := pluginMountKey{scope: pluginScopeIdentity(snapshot.Node, scope), role: "navigation", name: info.Summary.Name}
	mount := &pluginMountedView{key: key, owner: r, info: info, scope: scope, locale: r.packageLocale(), ctx: ctx, cancel: cancel}
	r.pluginViews.mounts[key] = mount
	binding := r.pluginNativeBinding(ctx, scope, "")
	args := []json.RawMessage{json.RawMessage(`"cloud"`)}
	run := func(name string, input []json.RawMessage) error {
		t.Helper()
		op := binding.Operations["sailry/sdk."+name]
		if op == nil {
			t.Fatalf("missing operation %s", name)
		}
		_, err := op(ctx, input)
		return err
	}
	var ran bool
	var created int
	app.Settings.ProviderActions.NewID = func() string { created++; return protocol.NewProviderID().String() }
	window := ui.NewTester(func() {
		c := ui.Current()
		if ran {
			return
		}
		ran = true
		c.Post(func() {
			binding.Post = func(apply func(*ui.Context)) bool { apply(c); return true }
			if run("openProviderHomepage", args) == nil {
				t.Fatal("hidden view opened a URL")
			}
			mount.appNavigation = app.BindAppNavigation(shell.AppActionScope{Node: snapshot.Node}, func() bool { return true }, nil)
			if run("openProvider", []json.RawMessage{json.RawMessage(`"foreign"`)}) == nil || run("openProviderHomepage", append(args, json.RawMessage(`"https://other.test"`))) == nil {
				t.Fatal("account navigation accepted an undeclared target")
			}
			if err := run("openProviderHomepage", args); err != nil {
				t.Fatal(err)
			}
			if err := run("openProvider", args); err != nil {
				t.Fatal(err)
			}
		})
	}, 640, 480)
	defer window.Close()
	window.Frame()
	if !slices.Equal(window.OpenedURLs(), []string{address}) || !r.settingsSectionVisible(settings.Providers) || created != 1 {
		t.Fatalf("account navigation URLs=%v created=%d section=%s", window.OpenedURLs(), created, app.Settings.Section)
	}
	if len(transport.requests) != 1 || transport.requests[0].Command.Kind != "list_channel_presets" {
		t.Fatal("opening the editor must only read the catalog")
	}
	read := binding.Operations["sailry/ui.readProviderContexts"]
	if body, err := read(ctx, nil); err != nil || !strings.Contains(string(body), `"providers":[]`) {
		t.Fatalf("unexpected initial channels %s %v", body, err)
	}
	provider := providerRouteFixture()
	provider.Authentication, provider.Enabled = protocol.AuthenticationPlugin, true
	provider.Credential = &protocol.CredentialRef{Node: snapshot.Node, ID: protocol.NewCredentialID()}
	provider.Preset = &protocol.ConversationPresetsPresetRef{Source: source, ID: preset.ID}
	foreign := provider
	foreign.ID = protocol.NewProviderID()
	foreign.Preset = &protocol.ConversationPresetsPresetRef{Source: protocol.ConversationPresetsSource{Kind: "package", Data: protocol.ConversationPresetsSourcePackagePayload{Name: "other"}}, ID: preset.ID}
	transport.snapshot.Cursor++
	transport.snapshot.Providers = []protocol.ConversationProvider{foreign, provider}
	if err := controller.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	body, err := read(ctx, nil)
	if err != nil || !strings.Contains(string(body), provider.ID.String()) || strings.Contains(string(body), foreign.ID.String()) || strings.Contains(string(body), provider.Credential.ID.String()) || strings.Contains(string(body), provider.Endpoint) {
		t.Fatalf("channel projection %s %v", body, err)
	}
	app.ProviderUI.CloseProviderEditor("")
	stale := scope.Package
	stale.SettingsRevision++
	if err := r.showPluginProvider(nil, stale, preset.ID); err == nil {
		t.Fatal("stale package was allowed to manage a saved channel")
	}
	if err := r.showPluginProvider(nil, scope.Package, preset.ID); err != nil || created != 1 {
		t.Fatalf("saved channel was not reused: created %d, error %v", created, err)
	}
	next := binding.Operations["sailry/ui.nextProviderContexts"]
	if changed, err := next(ctx, []json.RawMessage{json.RawMessage(`"0"`)}); err != nil || string(changed) != string(body) {
		t.Fatalf("channel change %s %v", changed, err)
	}
}

func TestProviderHomepageRejectsUnsafeTargets(t *testing.T) {
	for _, raw := range []string{"", "http://example.test", "https:other", "https://user@example.test", "file:///tmp/page", "https://bad\\name.test"} {
		if _, err := providerHomepage(protocol.ConversationPresetsPreset{Homepage: &raw}); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestPluginProviderSignOut(t *testing.T) {
	preset := protocol.DefaultConversationPresetsPreset()
	preset.ID, preset.Offered = "account", true
	preset.Auth = protocol.ConversationPresetsAuth{Kind: "plugin", Data: protocol.ConversationPresetsAuthPluginPayload{Flow: "member"}}
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Digest, info.Summary.Enabled = "sample", strings.Repeat("a", 64), true
	info.Summary.Compatibility.Kind = "compatible"
	page := protocol.DefaultPluginDesktopSettings()
	page.Navigation.Label, page.AccountMenu, page.Entry = "Account", true, new("dev.sailry.platform/account.js")
	info.Extension = &protocol.PluginExtension{
		Actions:        []protocol.PluginAction{protocol.PluginActionProvideModels, protocol.PluginActionAuthenticateModels},
		ModelProviders: []protocol.ConversationPresetsPreset{preset}, SettingsPage: &page,
	}
	scope := protocol.DefaultPluginContext()
	scope.Package, scope.Surface.Kind = packageReference(info.Summary), "settings"
	channel := providerRouteFixture()
	channel.Authentication, channel.Enabled = protocol.AuthenticationPlugin, true
	channel.Preset = &protocol.ConversationPresetsPresetRef{Source: protocol.ConversationPresetsSource{Kind: "package", Data: protocol.ConversationPresetsSourcePackagePayload{Name: info.Summary.Name}}, ID: preset.ID}
	other := channel
	other.ID = protocol.NewProviderID()
	other.Preset = &protocol.ConversationPresetsPresetRef{Source: protocol.ConversationPresetsSource{Kind: "package", Data: protocol.ConversationPresetsSourcePackagePayload{Name: "unrelated"}}, ID: preset.ID}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins, snapshot.Providers = channel.Credential.Node, []protocol.PluginSummary{info.Summary}, []protocol.ConversationProvider{channel, other}
	transport := &conversationTestTransport{snapshot: snapshot}
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "put_provider" {
			return link.Response{}, false
		}
		update, _ := detail[protocol.CommandPutProviderPayload](req.Command.Data)
		saved := update.Provider
		saved.Revision++
		transport.snapshot.Providers[0] = saved
		transport.snapshot.Cursor++
		return link.Response{Output: protocol.Output{Kind: "provider", Data: saved}}, true
	}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, shell.Assemble(providerdesktop.Register))
	r := &Runtime{ctx: t.Context(), Preferences: &preferences.Store{Data: preferences.Default()}, App: app, controller: controller, packages: newPackageState(), busy: map[string]bool{}, uncertain: map[string]protocol.Request{}}
	r.packages.infos[info.Summary.Name] = info
	r.initPluginViews()
	defer r.closePluginViews()
	r.initProviders()
	r.authorizations.credentialKey = r.providerCredentialKey(snapshot.Providers)
	if !r.openPluginSettings(r, info) {
		t.Fatal("account page unavailable")
	}
	key := pluginMountKey{scope: pluginScopeIdentity(snapshot.Node, scope), role: "settings", name: scope.Package.Name}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	mount := &pluginMountedView{key: key, owner: r, info: info, scope: scope, locale: r.packageLocale(), ctx: ctx, cancel: cancel}
	r.pluginViews.mounts[key] = mount
	var native *pluginNativeState
	binding := r.pluginNativeResourceBinding(ctx, scope, "", nil, func(state *pluginNativeState) { native = state })
	signOut := binding.Operations["sailry/sdk.signOutProvider"]
	if signOut == nil {
		t.Fatal("missing native operation")
	}
	request := func(id string, rev uint64) error {
		_, err := signOut(ctx, []json.RawMessage{json.RawMessage(strconv.Quote(id)), json.RawMessage(strconv.Quote(strconv.FormatUint(rev, 10)))})
		return err
	}
	step := ui.NewSignal(0)
	var answer func(int)
	var action func()
	window := ui.NewTester(func() {
		c := ui.Current()
		kit.BindConfirmations(c, func(prompt kit.Confirmation, respond func(int)) {
			if !strings.Contains(prompt.Message, channel.Name) || prompt.Default != prompt.Cancel {
				t.Fatal("unsafe prompt")
			}
			answer = respond
		})
		binding.Post = func(apply func(*ui.Context)) bool { apply(c); return true }
		ui.Watch(step.Get, func(int, int) {
			r.mu.Lock()
			queued := r.queue
			r.queue = nil
			r.mu.Unlock()
			for _, apply := range queued {
				apply(c)
			}
			if action != nil {
				f := action
				action = nil
				f()
			}
			binding.Frame(c)
		})
		ui.Watch(func() *pluginProviderSignOut { step.Get(); return native.signOut }, func(*pluginProviderSignOut, *pluginProviderSignOut) { native.confirmProviderSignOut(c) })

	}, 640, 480)
	defer window.Close()
	action = func() {
		if request(channel.ID.String(), channel.Revision) == nil {
			t.Fatal("hidden page requested sign-out")
		}
		mount.appNavigation = app.BindAppNavigation(shell.AppActionScope{Node: snapshot.Node}, func() bool { return true }, nil)
		if request(other.ID.String(), other.Revision) == nil || request(channel.ID.String(), channel.Revision-1) == nil {
			t.Fatal("foreign or stale channel requested sign-out")
		}
	}
	step.Set(step.Peek() + 1)
	window.Frame()
	if answer != nil {
		t.Fatal("rejected sign-out opened prompt")
	}
	show := func() {
		t.Helper()
		answer = nil
		action = func() {
			if err := request(channel.ID.String(), channel.Revision); err != nil {
				t.Fatal(err)
			}
		}
		step.Set(step.Peek() + 1)
		window.Frame()
		if answer == nil {
			t.Fatal("expected native confirmation")
		}
	}
	show()
	answer(0)
	step.Set(step.Peek() + 1)
	window.Frame()
	show()
	r.authorizations.credentials[channel.Credential.ID] = protocol.Credential{Provider: channel.ID, Revoked: true}
	r.authorizations.credentialKey = "revoked"
	answer(1)
	step.Set(step.Peek() + 1)
	window.Frame()
	r.workers.Wait()
	if len(transport.requests) != 0 {
		t.Fatal("cancelled or stale confirmation mutated provider")
	}
	read := binding.Operations["sailry/ui.readProviderContexts"]
	if body, err := read(ctx, nil); err != nil || !strings.Contains(string(body), `"providers":[]`) {
		t.Fatalf("revoked account in projection: %s %v", body, err)
	}
	delete(r.authorizations.credentials, channel.Credential.ID)
	r.authorizations.credentialKey = r.providerCredentialKey(snapshot.Providers)
	show()
	answer(1)
	step.Set(step.Peek() + 1)
	window.Frame()
	r.workers.Wait()
	if len(transport.requests) != 1 || transport.requests[0].Command.Kind != "put_provider" {
		t.Fatal("unexpected disconnect command")
	}
	saved, _ := detail[protocol.CommandPutProviderPayload](transport.requests[0].Command.Data)
	if saved.DisconnectCredential == nil || *saved.DisconnectCredential != channel.Credential.ID || saved.ExpectedRevision != channel.Revision || saved.Provider.ID != channel.ID || saved.Provider.Credential != nil || len(saved.Provider.Models) != len(channel.Models) || !saved.Provider.Enabled {
		t.Fatal("disconnect should only unbind the credential")
	}
	step.Set(step.Peek() + 1)
	window.Frame()
	r.workers.Wait()
	if body, err := read(ctx, nil); err != nil || !strings.Contains(string(body), `"providers":[]`) {
		t.Fatalf("signed-out account in projection: %s %v", body, err)
	}
}
