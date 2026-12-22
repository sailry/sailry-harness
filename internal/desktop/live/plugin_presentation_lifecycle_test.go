package live

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginRegistryWaitsForWorktree(t *testing.T) {
	session := protocol.DefaultSession()
	session.ID, session.Worktree = protocol.SessionID{1}, protocol.WorktreeID{2}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Sessions = protocol.NodeID{1}, []protocol.Session{session}
	source := &pluginViewTestNode{snapshot: snapshot, updates: make(chan protocol.Update, 1)}
	root := pluginWindowFixture(t, source)
	scope := protocol.DefaultPluginContext()
	scope.Surface.Kind, scope.Session, scope.Worktree = "composer", &session.ID, &session.Worktree
	queued := func() int {
		root.mu.Lock()
		defer root.mu.Unlock()
		return len(root.queue)
	}
	before := queued()
	var comp composer.State
	var projected composer.Context
	for range 3 {
		registry := root.pluginRegistry(scope)
		root.projectPluginStatus(&comp, &projected, scope, registry)
		if registry != nil || len(root.pluginViews.registries) != 0 || len(root.pluginStatus) != 0 || queued() != before {
			t.Fatal("a missing worktree must not allocate a registry, watch status or schedule another projection")
		}
	}
	snapshot.Cursor++
	snapshot.Worktrees = []protocol.Worktree{{ID: session.Worktree}}
	applied := make(chan struct{}, 1)
	defer root.controller.OnChange(func() {
		if root.snapshot().Cursor == snapshot.Cursor {
			select {
			case applied <- struct{}{}:
			default:
			}
		}
	})()
	source.updates <- protocol.Update{Kind: "snapshot", Data: snapshot}
	select {
	case <-applied:
	case <-time.After(2 * time.Second):
		t.Fatal("the worktree did not arrive")
	}
	registry := root.pluginRegistry(scope)
	if registry == nil || root.pluginRegistry(scope) != registry || queued() != before+1 {
		t.Fatal("the arriving worktree did not create a single reusable registry")
	}
	root.projectPluginStatus(&comp, &projected, scope, registry)
	feed := root.registryOwner(registry).status
	root.projectPluginStatus(&comp, &projected, scope, registry)
	if feed == nil || root.registryOwner(registry).status != feed || len(root.pluginStatus) != 1 {
		t.Fatal("the ready worktree did not retain its status subscription")
	}
}

func checkPluginPagePresentationLifecycle(t *testing.T, fixture func(testing.TB, *pluginViewTestNode) *Runtime) {
	t.Helper()
	const entry = "dev.sailry.platform/desktop/main.js"
	makePlugin := func(name, digest string) protocol.PluginInfo {
		info := protocol.DefaultPluginInfo()
		info.Summary.Name, info.Summary.Digest, info.Summary.Revision, info.Summary.Enabled = name, strings.Repeat(digest, 64), 1, true
		info.Summary.Compatibility.Kind = "compatible"
		extension := protocol.DefaultPluginExtension()
		extension.Scope = protocol.PluginScopeHost
		extension.Actions = []protocol.PluginAction{protocol.PluginActionReadFiles}
		desktop := protocol.DefaultPluginDesktopManifest()
		desktop.Entry = new(entry)
		desktop.Navigation = &protocol.PluginDesktopNavigation{Label: name}
		desktop.NavigationOptions.Pinned = true
		desktop.NavigationOptions.Target = protocol.PluginDesktopNavigationTargetWorktree
		extension.Desktop, info.Extension = &desktop, &extension
		return info
	}
	one, two := makePlugin("Lifecycle One", "a"), makePlugin("Lifecycle Two", "b")
	node, tree := protocol.NodeID{1}, protocol.WorktreeID{2}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins = node, []protocol.PluginSummary{one.Summary, two.Summary}
	snapshot.Worktrees = []protocol.Worktree{{ID: tree}}
	source := &pluginViewTestNode{snapshot: snapshot, bundle: make(chan link.Response, 1), reads: make(chan protocol.Request, 1),
		updates: make(chan protocol.Update, 1), files: make(chan *pluginViewTestSubscription, 1)}
	root := fixture(t, source)
	root.workspace = &workspaceState{selected: tree}
	root.packages.infos[one.Summary.Name] = one
	root.packages.infos[two.Summary.Name] = two
	bindPluginWindow(root, nil)
	window := ui.NewTesterWith(func() { root.App.View(ui.Current()) }, 960, 620, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer window.Close()
	window.SetLocale("en")
	finishMount := func(info protocol.PluginInfo) (*pluginMountedView, *pluginViewTestSubscription) {
		t.Helper()
		window.Frame()
		select {
		case request := <-source.reads:
			read, ok := detail[protocol.CommandReadPluginViewPayload](request.Command.Data)
			if !ok || read.Package != packageReference(info.Summary) {
				t.Fatalf("wrong view request: %+v", request.Command)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("selected page never requested its view")
		}
		label, err := json.Marshal(info.Summary.Name + " contents")
		if err != nil {
			t.Fatal(err)
		}
		source.bundle <- link.Response{Output: protocol.Output{Kind: "plugin_view", Data: protocol.PluginDesktopBundle{
			Package: packageReference(info.Summary), Entry: entry, Files: map[string]string{entry: `
import {View, div} from "gpui-kit";
import {next_change} from "sailry";
export default class extends View {
  init(){next_change("");}
  render(){return div().child(` + string(label) + `);}
}`},
		}}}
		root.workers.Wait()
		window.Frame()
		if !window.HasText(info.Summary.Name+" contents") || len(root.pluginViews.mounts) != 1 {
			t.Fatalf("selected page did not own exactly one rendered view: %v", window.Texts())
		}
		var mounted *pluginMountedView
		for _, mounted = range root.pluginViews.mounts {
		}
		select {
		case stream := <-source.files:
			return mounted, stream
		case <-time.After(2 * time.Second):
			t.Fatal("plugin never acquired its file observer")
		}
		return nil, nil
	}
	open := func(info protocol.PluginInfo) (*pluginMountedView, *pluginViewTestSubscription) {
		t.Helper()
		if err := window.Click(info.Summary.Name); err != nil {
			t.Fatal(err)
		}
		return finishMount(info)
	}
	checkClosed := func(mounted *pluginMountedView, stream *pluginViewTestSubscription) {
		t.Helper()
		if mounted.ctx.Err() == nil || mounted.runtime != nil || mounted.mounted != nil || mounted.host != nil || mounted.bundle != nil || len(mounted.components) != 0 {
			t.Fatal("retired page retained its execution or presentation")
		}
		select {
		case <-stream.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("retired page retained its file observer")
		}
	}
	window.Frame()
	for range 3 {
		first, firstObserver := open(one)
		originalHost, originalRuntime, originalView := first.host, first.runtime, first.mounted
		for range 3 {
			root.App.Notify()
			window.Frame()
		}
		if first.host != originalHost || first.runtime != originalRuntime || first.mounted != originalView || first.visits != 1 || first.ctx.Err() != nil || len(source.reads) != 0 {
			t.Fatal("ordinary notifications replaced a mounted plugin page")
		}
		late := false
		if !first.host.Native().Post(func(*ui.Context) { late = true }) {
			t.Fatal("active view rejected a native post")
		}
		if !root.App.ClosePage() {
			t.Fatal("the plugin page could not close")
		}
		root.App.Notify()
		window.Frame()
		checkClosed(first, firstObserver)
		if late || len(root.pluginViews.mounts) != 0 {
			t.Fatal("closing the page delivered a stale native post or kept a mount")
		}
		first, firstObserver = open(one)
		second, secondObserver := open(two)
		checkClosed(first, firstObserver)
		if !root.App.ClosePage() {
			t.Fatal("the second plugin page could not close")
		}
		root.App.Notify()
		window.Frame()
		checkClosed(second, secondObserver)
	}
	publish := func(info protocol.PluginInfo) {
		t.Helper()
		snapshot.Cursor++
		snapshot.Plugins = []protocol.PluginSummary{info.Summary, two.Summary}
		root.packages.infos[info.Summary.Name] = info
		cursor := snapshot.Cursor
		applied := make(chan struct{}, 1)
		defer root.controller.OnChange(func() {
			if root.snapshot().Cursor == cursor {
				select {
				case applied <- struct{}{}:
				default:
				}
			}
		})()
		source.updates <- protocol.Update{Kind: "snapshot", Data: snapshot}
		select {
		case <-applied:
			root.App.Notify()
		case <-time.After(2 * time.Second):
			t.Fatal("Client did not project the package update")
		}
	}
	first, firstObserver := open(one)
	updated := one
	updated.Summary.Revision++
	updated.Summary.Digest = strings.Repeat("c", 64)
	publish(updated)
	replacement, replacementObserver := finishMount(updated)
	checkClosed(first, firstObserver)
	if replacement == first || replacement.generation == first.generation {
		t.Fatal("new package version reused the retired view")
	}
	updated.Summary.Revision++
	updated.Summary.Enabled = false
	publish(updated)
	window.Frame()
	checkClosed(replacement, replacementObserver)
	if len(root.pluginViews.mounts) != 0 {
		t.Fatal("disabled package retained its view")
	}
}

func TestPluginPageMountWithoutModules(t *testing.T) {
	checkPluginPagePresentationLifecycle(t, func(t testing.TB, source *pluginViewTestNode) *Runtime { return pluginWindowFixture(t, source) })
}
