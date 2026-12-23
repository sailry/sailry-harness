package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func releaseWindow(t *testing.T, root *Runtime, width, height int, active func() *protocol.SessionID, project func() *plugins.Registry) *ui.Tester {
	bindPluginWindow(root, nil)
	if project != nil {
		root.App.Hooks.PackageDialogs = func(c *ui.Context) {
			ui.DynamicOn(func() *protocol.SessionID { root.App.Observe(); return active() }, func(id *protocol.SessionID) {
				if id == nil {
					return
				}
				root.holdPluginRegistry(project())
			})
		}
	}
	return mountFixtureWindow(t, root.App.View, width, height, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
}

// A session may consume plugin status, metrics and commands without drawing
// any toolbar slots. Keep the same script until the last such pane closes.
func TestPluginComposerRegistryFollowsSessionMount(t *testing.T) {
	root, source, bundle := contributionFixture(t)
	id := source.snapshot.Sessions[0].ID.String()
	cv := &viewmodel.Conversation{ID: id, Node: source.snapshot.Node.String()}
	comp := root.App.ComposerOn(cv.Node, id)
	panes := ui.NewSignal(2)
	bindPluginWindow(root, nil)
	root.App.Hooks.PackageDialogs = func(c *ui.Context) {
		for i := range 2 {
			ui.Show(func() bool { return panes.Get() > i }, func() {
				root.App.BindSession(id, func() {
					root.trackSession(id, cv)
					root.projectPluginComposer(c, cv, comp, &composer.Context{Readonly: true, Child: true})
				})
			})
		}
	}
	for range cap(source.bundle) {
		source.bundle <- bundle
	}
	window := mountFixtureWindow(t, root.App.View, 640, 400, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	window.Frame()
	notifyWindow(root.App)
	window.Frame()
	root.workers.Wait()
	notifyWindow(root.App)
	window.Frame()
	key := pluginMountKey{scope: pluginScopeIdentity(source.snapshot.Node, composerPluginScope(root, cv, comp)), role: "contribution", name: source.snapshot.Plugins[0].Name}
	mounted := root.pluginViews.mounts[key]
	if mounted == nil || mounted.mounted == nil {
		t.Fatalf("missing mounted contribution, generation %d", root.pluginViews.generation)
	}
	for i := range 60 {
		if i == 30 {
			panes.Set(1)
		}
		if i%2 == 0 {
			root.App.NotifySessionOn(cv.Node, id)
		} else {
			notifyWindow(root.App)
		}
		window.Frame()
		if root.pluginViews.mounts[key] != mounted || mounted.ctx.Err() != nil || root.pluginViews.generation != 1 {
			t.Fatalf("remounted live composer plugin on update %d", i)
		}
	}
	panes.Set(0)
	notifyWindow(root.App)
	window.Frame()
	// Let the shell finish its posted after-frame cleanup without
	// superseding it with another notification.
	window.Frame()
	if mounted.ctx.Err() == nil || len(root.pluginViews.mounts) != 0 || len(root.pluginViews.registries) != 0 || len(source.bundle) != cap(source.bundle)-1 {
		t.Fatalf("mounts=%d registries=%d reads=%d", len(root.pluginViews.mounts), len(root.pluginViews.registries), cap(source.bundle)-len(source.bundle))
	}
}
