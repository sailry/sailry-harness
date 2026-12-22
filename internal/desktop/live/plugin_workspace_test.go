package live

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	desktopplugins "github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginWorkspaceSlots(t *testing.T) {
	// Start consumes the fixture snapshot synchronously. Keep rendering
	// outside synctest: MyGo's raster workers live for the whole process.
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Digest, info.Summary.Enabled = "workspace-fixture", strings.Repeat("a", 64), true
	info.Summary.Compatibility.Kind = "compatible"
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins = protocol.NodeID{1}, []protocol.PluginSummary{info.Summary}
	root := pluginWindowFixture(t, &pluginViewTestNode{snapshot: snapshot})
	scope := protocol.DefaultPluginContext()
	scope.Package, scope.Surface.Kind = packageReference(info.Summary), "workspace"
	key := pluginMountKey{scope: pluginScopeIdentity(snapshot.Node, scope), role: "navigation", name: info.Summary.Name}
	root.pluginViews.navigation["fixture"] = pluginNavigationEntry{owner: root, info: info, scope: scope}
	calls := map[string]int{}
	makeMount := func(generation uint64, label string) *pluginMountedView {
		ctx, cancel := context.WithCancel(root.ctx)
		mounted := &pluginMountedView{key: key, owner: root, info: info, scope: scope, locale: root.packageLocale(), generation: generation, ctx: ctx, cancel: cancel}
		mounted.navigation = func(view *ui.Context) error {
			calls[label+" navigation"]++
			ui.Button(label + " navigation").Key("resource")
			return nil
		}
		mounted.details = func(view *ui.Context) error {
			calls[label+" details"]++
			ui.Text(label + " details").Key("detail")
			return nil
		}
		mounted.detailsHeading = func() func(*ui.Context) error {
			return func(*ui.Context) error {
				calls[label+" heading"]++
				ui.Text(label + " heading")
				return nil
			}
		}
		mounted.workspaceLayout = func() desktopplugins.WorkspaceLayout {
			return desktopplugins.WorkspaceLayout{ID: "workspace", MinNavigationWidth: 200, MinDetailsWidth: 260, DefaultDetailsWidth: 400}
		}
		return mounted
	}
	mounted := makeMount(1, "First")
	root.pluginViews.mounts[key] = mounted
	root.App.SetPluginFeatures([]shell.Feature{{ID: "fixture", Label: "Fixture workspace", Icon: icons.Puzzle, DefaultPinned: true}})
	root.App.Hooks.PluginPage = func(view *ui.Context, _ string) {
		ui.Text("Workspace content")
		ui.DynamicOn(func() *pluginMountedView { root.App.Observe(); return root.pluginViews.mounts[key] }, root.showPluginDetails)
	}
	tester := ui.NewTesterWith(func() {
		view := ui.Current()
		root.App.View(view)
		ui.AfterFrame(func() {
			for label, count := range calls {
				if count != 1 {
					t.Fatalf("%s rendered %d times in one frame", label, count)
				}
			}
		})
	}, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	defer tester.Close()
	tester.Frame()
	if err := tester.Click("Fixture workspace"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tester.Frame()
	}
	for range 8 {
		root.App.Notify()
		tester.Frame()
	}
	if calls["First navigation"] != 1 || calls["First details"] != 1 || calls["First heading"] != 1 || !tester.HasText("First heading") {
		t.Fatalf("workspace slots were not drawn: %v", calls)
	}
	button, shown := tester.AccessByRole(ui.RoleButton, "First navigation")
	if !shown || button.Bounds.X < shell.RailWidth || button.Bounds.X >= shell.RailWidth+shell.NavWidth {
		t.Fatalf("navigation is outside the application sidebar: %+v", button)
	}
	tester.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	for range 3 {
		tester.Frame()
	}
	if button, shown = tester.AccessByRole(ui.RoleButton, "First navigation"); !shown || !button.Focused {
		t.Fatal("navigation keys did not retain focus across snapshots")
	}
	// The left column still holds the preceding mount's closure until
	// the page projects its replacement. It must not invoke that closure.
	clear(calls)
	mounted.cancel()
	root.pluginViews.mounts[key] = makeMount(2, "Second")
	root.App.Notify()
	tester.Frame()
	if calls["First navigation"] != 0 || calls["First details"] != 0 {
		t.Fatalf("retired mount was drawn: %v", calls)
	}
	tester.Frame()
	if calls["Second navigation"] != 1 || calls["Second details"] != 1 || calls["Second heading"] != 1 || !tester.HasText("Second heading") || tester.HasText("First heading") {
		t.Fatalf("replacement slots were not projected on the next frame: %v", calls)
	}
	clear(calls)
	root.App.Navigate(shell.ConversationPage)
	root.App.Notify()
	tester.Frame()
	if calls["Second navigation"] != 0 || calls["Second details"] != 0 {
		t.Fatal("the conversation invoked a retained plugin slot")
	}
	for _, sites := range [][]string{tester.Untracked(), tester.OwnedWrites(), tester.StoreWrites(), tester.StaticEffects()} {
		if len(sites) != 0 {
			t.Errorf("unexpected signal diagnostics while replacing workspace slots: %v", sites)
		}
	}
}
