package live

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginAccountSettings(t *testing.T) {
	const path = "dev.sailry.platform/account.js"
	var extension protocol.PluginExtension
	if err := json.Unmarshal([]byte(`{
		"api_version":"v1","scope":"host",
		"desktop":{"resources":["dev.sailry.platform/account.js"]},
		"settings_page":{"account_menu":true,"navigation":{"label":"Member account","icon":"phosphor:user-circle"},
			"placement":{"group":"app","order":50},"full_width":true,"entry":"dev.sailry.platform/account.js"}
	}`), &extension); err != nil {
		t.Fatal(err)
	}
	info := protocol.DefaultPluginInfo()
	info.Extension = &extension
	info.Summary.Name, info.Summary.Digest = "example-account", strings.Repeat("a", 64)
	info.Summary.Compatibility.Kind = "compatible"
	if hasPluginSettingsContent(info) {
		t.Fatal("disabled account retained its settings entry")
	}
	info.Summary.Enabled = true
	fix := func(node protocol.NodeID, item protocol.PluginInfo) (*Runtime, *pluginViewTestNode) {
		snapshot := protocol.DefaultSnapshot()
		snapshot.Node, snapshot.Plugins = node, []protocol.PluginSummary{item.Summary}
		source := &pluginViewTestNode{snapshot: snapshot, reads: make(chan protocol.Request, 4), bundle: make(chan link.Response, 4)}
		r := pluginWindowFixture(t, source)
		r.packages.infos[item.Summary.Name] = item
		return r, source
	}
	root, local := fix(protocol.NodeID{1}, info)
	foreign := info
	foreign.Summary.Digest = strings.Repeat("b", 64)
	remote, other := fix(protocol.NodeID{2}, foreign)
	remote.App, remote.parent = root.App, root
	target := remote.controller.Target().String()
	root.bindings = map[string]*Runtime{target: remote}
	root.App.Settings.ManagedNode = target
	root.projectPluginViews(nil)
	pages := root.App.Settings.PluginPages()
	if len(pages) != 1 || pages[0].Group != "settings_group_app" || pages[0].Order != 50 || pages[0].Label != "Member account" || len(root.pluginViews.navigation) != 0 {
		t.Fatalf("unexpected account navigation: %+v", pages)
	}
	if root.openPluginSettings(remote, foreign) || !root.openPluginSettings(root, info) || root.App.Page != shell.SettingsPage || root.App.Settings.ManagedNode != target {
		t.Fatal("account navigation changed the selected host or loaded a remote account")
	}
	local.bundle <- link.Response{Output: protocol.Output{Kind: "plugin_view", Data: protocol.PluginDesktopBundle{
		Package: packageReference(info.Summary), Entry: path,
		Files: map[string]string{path: `import {View,div} from "gpui-kit";
			export default class extends View {render(){return div().child("Local usage");}}`},
	}}}
	bindPluginWindow(root, nil)
	tester := ui.NewTester(func() { root.App.View(ui.Current()) }, 960, 600)
	defer tester.Close()
	tester.SetLocale("en")
	tester.Frame()
	root.workers.Wait()
	tester.Frame()
	if !tester.HasText("Local usage") || len(other.reads) != 0 || len(local.reads) != 1 {
		t.Fatalf("account view did not render from its local owner: %v", tester.Texts())
	}
	if _, ok := tester.AccessByRole(ui.RoleButton, "Member account"); !ok {
		t.Fatal("account missing from settings sidebar")
	}
	// An unrelated controller delivery may reproject the entire plugin
	// catalog without changing the open account or its execution scope.
	before := len(tester.Remakes())
	for _, managed := range []string{target, "", "", target, target} {
		root.App.Settings.ManagedNode = managed
		root.delivered++
		root.App.Notify()
		tester.Frame()
	}
	for _, rec := range tester.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "/settings/settings.go:") {
			t.Fatalf("unrelated delivery remounted the plugin settings page: %+v", rec)
		}
	}
	if !tester.HasText("Local usage") || len(local.reads) != 1 || len(other.reads) != 0 {
		t.Fatal("account page reloaded or lost its local owner")
	}
	request := <-local.reads
	payload, ok := detail[protocol.CommandReadPluginViewPayload](request.Command.Data)
	if !ok || payload.Surface.Kind != "settings" || payload.Package != packageReference(info.Summary) {
		t.Fatal("account view requested a different surface or package")
	}
}
