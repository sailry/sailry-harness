package live

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginDesktopPanelSharedAcrossConversationAndModulePages(t *testing.T) {
	info := protocol.DefaultPluginInfo()
	info.Summary.Name = "panel-fixture"
	info.Summary.Digest = strings.Repeat("a", 64)
	info.Summary.Enabled = true
	info.Summary.Compatibility.Kind = "compatible"
	entry := "panel.js"
	info.Extension = &protocol.PluginExtension{
		Scope: protocol.PluginScopeDesktop,
		Desktop: &protocol.PluginDesktopManifest{
			Entry:             &entry,
			Resources:         []string{entry},
			Panel:             &protocol.PluginDesktopNavigation{Label: "Fixture Panel"},
			NavigationOptions: protocol.DefaultPluginDesktopNavigationOptions(),
		},
	}

	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	snapshot.Plugins = []protocol.PluginSummary{info.Summary}
	source := &pluginViewTestNode{snapshot: snapshot, updates: make(chan protocol.Update, 2)}
	root := pluginViewFixture(t, source)
	root.packages.infos[info.Summary.Name] = info

	// Install a baseline static resource to verify dynamic plugin resources merge cleanly without clobbering it.
	baseResource := panel.Resource{Kind: panel.Files, Label: "files", Order: 30}
	root.App.Panel.SetResources([]panel.Resource{baseResource})

	bindPluginWindow(root, nil)
	tt := uitest.New(root.App.View, 1024, 720, 1, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.Frame()

	kind := panel.Kind(pluginPanelPrefix + snapshot.Node.String() + "/" + info.Summary.Name)
	list := root.App.Panel.ResourceList()
	if !slices.ContainsFunc(list, func(r panel.Resource) bool { return r.Kind == panel.Files }) {
		t.Fatalf("expected static Files resource preserved, got %+v", list)
	}
	if !slices.ContainsFunc(list, func(r panel.Resource) bool { return r.Kind == kind && r.Label == "Fixture Panel" }) {
		t.Fatalf("expected dynamic plugin panel resource %q, got %+v", kind, list)
	}

	// Offered on ConversationPage.
	root.App.Navigate(shell.ConversationPage)
	tt.Frame()
	if !root.App.Panel.Offers(kind) {
		t.Fatalf("expected %s offered on ConversationPage", kind)
	}

	// Opening via openPluginPanel activates the panel tab and mounts the plugin panel view.
	if !root.openPluginPanel(packageReference(info.Summary)) {
		t.Fatal("expected openPluginPanel to return true")
	}
	if !root.App.PanelOpen || root.App.Panel.Active.Kind != kind {
		t.Fatalf("expected panel open with active %s, got open=%v active=%+v", kind, root.App.PanelOpen, root.App.Panel.Active)
	}
	tt.Frame()
	if !root.pluginPanelRetained(&pluginMountedView{owner: root, scope: protocol.PluginContext{Package: packageReference(info.Summary)}}) {
		t.Fatal("expected pluginPanelRetained to return true while tab is open")
	}

	// Also verify the plugin panel is offered on a scoped module panel page.
	const modPage shell.Page = "page:custom-module"
	modApp := shell.NewLiveWithAssembly(root.App.Data, shell.Assembly{
		EnableProjects: true,
		WorkspacePages: []shell.NativePage{{
			Page: modPage, Feature: shell.Feature{ID: string(modPage), Label: "Custom Module"},
			BindWindow: func(shell.WindowContext) shell.WindowBinding {
				return shell.WindowBinding{
					Render: func(*ui.Context) {},
					Slots: func() shell.WorkspaceSlots {
						return shell.WorkspaceSlots{PanelScope: func() string { return "room:r1" }}
					},
				}
			},
		}},
	})
	modApp.BindWindow(t.Context())
	savedApp := root.App
	root.App = modApp
	modApp.Panel.SetResources([]panel.Resource{baseResource})
	modApp.Navigate(modPage)
	modApp.Hooks.BeforeFrame = func(c *ui.Context) { root.projectPluginViews(c) }
	modTester := uitest.New(modApp.View, 1024, 720, 1, "en", uitest.Quiet)
	t.Cleanup(modTester.Close)
	modApp.Notify()
	modTester.Frame()
	modApp.Notify()
	modTester.Frame()
	if !modApp.Panel.Offers(kind) {
		t.Fatalf("expected %s offered on scoped module page %q", kind, modPage)
	}
	root.App = savedApp

	// Disabling the plugin removes the dynamic resource and closes its tab cleanly.
	disabled := info
	disabled.Summary.Enabled = false
	root.packages.infos[info.Summary.Name] = disabled
	snapshot.Plugins = []protocol.PluginSummary{disabled.Summary}
	source.updates <- protocol.Update{Kind: "snapshot", Data: snapshot}
	// Wait briefly for client subscription to deliver the updated snapshot.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		root.App.Notify()
		tt.Frame()
		if !root.App.Panel.RegisteredResource(kind) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if root.App.Panel.RegisteredResource(kind) {
		t.Fatalf("expected disabled plugin panel resource %s removed", kind)
	}
	if slices.ContainsFunc(root.App.Panel.Tabs, func(tab panel.Tab) bool { return tab.Kind == kind }) {
		t.Fatalf("expected disabled plugin panel tab closed, got %+v", root.App.Panel.Tabs)
	}
	if !root.App.Panel.RegisteredResource(panel.Files) {
		t.Fatal("expected static Files resource to remain after dynamic resource removal")
	}
}
