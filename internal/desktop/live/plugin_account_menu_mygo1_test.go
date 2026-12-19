//go:build mygo1

package live

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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
	r := pluginWindowFixture(t, source)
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
	bindPluginWindow(r, nil)
	tester := ui.NewTester(func() { r.App.View(ui.Current()) }, 800, 560)
	defer tester.Close()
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
	tester.Resize(800, 240)
	tester.Frame()
	tester.MoveTo(ui.Point{X: 130, Y: 120})
	tester.Scroll(ui.Point{X: 130, Y: 120}, 0, 600)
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
