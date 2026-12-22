package live

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginWorkspaceRetainsUnchangedPresentation(t *testing.T) {
	const entry = "dev.sailry.platform/desktop/main.js"
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Digest, info.Summary.Revision, info.Summary.Enabled = "Refresh", strings.Repeat("a", 64), 1, true
	info.Summary.Compatibility.Kind = "compatible"
	extension := protocol.DefaultPluginExtension()
	extension.Scope = protocol.PluginScopeHost
	desktop := protocol.DefaultPluginDesktopManifest()
	desktop.Entry = new(entry)
	desktop.Navigation = &protocol.PluginDesktopNavigation{Label: "Refresh"}
	desktop.NavigationOptions.Pinned = true
	desktop.NavigationOptions.Target = protocol.PluginDesktopNavigationTargetWorktree
	extension.Desktop, info.Extension = &desktop, &extension
	node, tree := protocol.NodeID{1}, protocol.WorktreeID{2}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins = node, []protocol.PluginSummary{info.Summary}
	snapshot.Worktrees = []protocol.Worktree{{ID: tree}}
	source := &pluginViewTestNode{snapshot: snapshot, bundle: make(chan link.Response, 1)}
	root := pluginWindowFixture(t, source)
	root.workspace = &workspaceState{selected: tree}
	root.packages.infos[info.Summary.Name] = info
	bindPluginWindow(root, nil)
	window := ui.NewTesterWith(func() { root.App.View(ui.Current()) }, 960, 620, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer window.Close()
	window.SetLocale("en")
	window.Frame()
	if err := window.Click("Refresh"); err != nil {
		t.Fatal(err)
	}
	window.Frame()
	source.bundle <- link.Response{Output: protocol.Output{Kind: "plugin_view", Data: protocol.PluginDesktopBundle{
		Package: packageReference(info.Summary), Entry: entry, Files: map[string]string{entry: `
import {View,div} from "gpui-kit";
import {Button} from "gpui-component";
import {Workspace} from "sailry/ui";
export default class extends View {
  render() {
    const n = this.hidden || 0, value = this.value || 0;
    const notify = new Button("notify").label("Notify").on_click((_,cx)=>{this.hidden=n+1;cx.notify();});
    const show = new Button("show").label("Reveal").on_click((_,cx)=>{this.value=value===n?0:n;cx.notify();});
    const structure = new Button("structure").label("Reflow").on_click((_,cx)=>{this.horizontal=!this.horizontal;cx.notify();});
    const side = new Button("side").label("Inspect").on_click((_,cx)=>{this.side=n+value;cx.notify();});
    const head = this.horizontal ? div().h_flex() : div().v_flex();
    const body=div().v_flex().child(head.child(notify).child(show).child(structure)).child("Result "+value).child("Viewport "+window.viewport_size().width);
    for(let i=0;i<60;i++) body.child(div().child("Row "+i));
    return Workspace.new("project",{navigation:"resource",has_details:true})
      .child(body).child(div().v_flex().child(side).child("Details "+(this.side||0))).child(div().child("Navigation"));
  }
}`},
	}}}
	root.workers.Wait()
	for range 5 {
		window.Frame()
	}
	if !window.HasText("Notify") || !window.HasText("Navigation") || !window.HasText("Details 0") {
		t.Fatalf("workspace did not mount all columns: %q", window.Texts())
	}
	click := func(label string) {
		t.Helper()
		window.Advance(50 * time.Millisecond)
		if err := window.Click(label); err != nil {
			t.Fatal(err)
		}
		window.Frame()
		window.Frame()
	}
	assertRetained := func(start int) {
		t.Helper()
		for _, rec := range window.Remakes()[start:] {
			if rec.Remade() && (strings.Contains(rec.At, "plugins/render.go") || strings.Contains(rec.At, "plugin_views_navigation.go")) {
				t.Fatalf("a plugin branch was replaced without a layout change: %+v", rec)
			}
		}
	}
	start := len(window.Remakes())
	for i := range 6 {
		window.Resize(float32(961+i), 620)
		window.Frame()
	}
	if !window.HasText("Viewport 966") {
		t.Fatalf("the script did not see the resized viewport: %v", window.Texts())
	}
	assertRetained(start)
	start = len(window.Remakes())
	for range 6 {
		click("Notify")
	}
	assertRetained(start)
	start = len(window.Remakes())
	click("Reveal")
	if !window.HasText("Result 6") {
		t.Fatal("the retained button dispatched a stale handler")
	}
	click("Reveal")
	if !window.HasText("Result 0") {
		t.Fatal("a text leaf did not return to its initial value")
	}
	click("Reveal")
	assertRetained(start)
	start = len(window.Remakes())
	click("Reflow")
	if !window.HasText("Result 6") {
		t.Fatal("the reflow lost the most recent value")
	}
	for _, rec := range window.Remakes()[start:] {
		if rec.Remade() && strings.Contains(rec.At, "plugin_views_navigation.go") {
			t.Fatalf("body change replaced a sibling column: %+v", rec)
		}
	}
	start = len(window.Remakes())
	for range 3 {
		click("Notify")
	}
	click("Inspect")
	assertRetained(start)
	if !window.HasText("Details 15") {
		t.Fatalf("stale details handler or missing slot update: %v", window.Texts())
	}
}
