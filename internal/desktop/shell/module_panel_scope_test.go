package shell

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// A page's scopes keep their own module panels: a tab opened in one view
// does not show beside another, and comes back with its view.
func TestModulePanelTabsBelongToTheirPageScope(t *testing.T) {
	const route Page = "example.com/desk"
	scope := "records"
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Desk", Icon: icons.Terminal},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{PanelScope: func() string { return scope }}
				},
			}
		},
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()

	record := panel.Tab{Kind: panel.Kind("module:record"), ID: "task/1"}
	a.OpenModulePanelTab(record, panel.ModuleTab{Title: "#1"})
	if !a.PanelOpen || !slices.Equal(a.Panel.Tabs, []panel.Tab{record}) {
		t.Fatalf("records scope: open=%v tabs=%v", a.PanelOpen, a.Panel.Tabs)
	}

	scope = "chat/bot"
	a.MountPanel()
	if slices.Contains(a.Panel.Tabs, record) {
		t.Fatalf("a chat shows the Records tab: %v", a.Panel.Tabs)
	}
	detail := panel.Tab{Kind: panel.Kind("module:task"), ID: "task/2"}
	a.OpenModulePanelTab(detail, panel.ModuleTab{Title: "#2"})
	if !slices.Equal(a.Panel.Tabs, []panel.Tab{detail}) {
		t.Fatalf("chat scope tabs = %v", a.Panel.Tabs)
	}

	scope = "records"
	a.MountPanel()
	if !a.PanelOpen || !slices.Equal(a.Panel.Tabs, []panel.Tab{record}) {
		t.Fatalf("Records did not get its own panel back: open=%v tabs=%v", a.PanelOpen, a.Panel.Tabs)
	}
}

func TestSharedResourceOpensInCapturedModulePanel(t *testing.T) {
	const route Page = "example.com/review"
	scope := "review/first"
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Review", Icon: icons.Terminal},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{Render: func(*ui.Context) {}, Slots: func() WorkspaceSlots {
				return WorkspaceSlots{PanelScope: func() string { return scope }}
			}}
		},
	})
	a.BindWindow(t.Context())
	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()
	host := a.CapturePanelHost(scope)
	tab := panel.Tab{Kind: panel.Artifact, ID: "review/preview"}
	show := func(p *panel.State) { p.Show(tab) }
	if host == (PanelHost{}) || !a.OpenScopedPanel(host, show) || a.Page != route || !a.PanelOpen || a.Panel.Active != tab {
		t.Fatalf("shared tab did not open on its host: page=%q open=%v active=%v", a.Page, a.PanelOpen, a.Panel.Active)
	}
	scope = "review/second"
	a.MountPanel()
	if a.OpenScopedPanel(host, show) || slices.Contains(a.Panel.Tabs, tab) {
		t.Fatalf("stale host opened in a different scope: %v", a.Panel.Tabs)
	}
	a.TakePanelTab(tab)
	a.DropPanelTab(tab)
	scope = "review/first"
	a.MountPanel()
	if a.HasPanelTab(tab) {
		t.Fatalf("the retired shared tab returned: %v", a.Panel.Tabs)
	}
}

func TestScopedModulePanelOpensLauncherWithoutTabs(t *testing.T) {
	const route Page = "page:code-assistant"
	scope := "chat/local/bot:general"
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Assistant", Icon: icons.Terminal},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{PanelScope: func() string { return scope }}
				},
			}
		},
	})
	a.BindWindow(t.Context())
	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()
	a.MountPanel()
	a.syncPanel()

	if !a.hasDetails() || !a.hasNativePanel() {
		t.Fatalf("scoped module page did not enable details toggle: hasDetails=%v hasNativePanel=%v", a.hasDetails(), a.hasNativePanel())
	}
	if a.Panel.HasProject || a.Panel.Worktree || a.Panel.Session {
		t.Fatalf("scoped module page leaked conversation state: HasProject=%v Worktree=%v Session=%v", a.Panel.HasProject, a.Panel.Worktree, a.Panel.Session)
	}
	if want := "page/" + string(route) + "#" + scope; a.Panel.Scope != want {
		t.Fatalf("Panel.Scope = %q, want %q", a.Panel.Scope, want)
	}
	a.togglePanel()
	if !a.PanelOpen || !a.nativePanelActive() {
		t.Fatalf("toggling empty scoped panel did not activate launcher: PanelOpen=%v active=%v", a.PanelOpen, a.nativePanelActive())
	}
	a.togglePanel()
	if a.PanelOpen || a.nativePanelActive() {
		t.Fatalf("second toggle did not fold scoped panel: PanelOpen=%v active=%v", a.PanelOpen, a.nativePanelActive())
	}
	host := a.CaptureActiveModulePanelHost()
	if host == (PanelHost{}) || !a.ShowsPanelHost(host) {
		t.Fatalf("CaptureActiveModulePanelHost failed on module panel page: %+v", host)
	}
	pr := panel.NewProjects(&viewmodel.Workspace{}).Of("proj-1")
	a.SetModulePanelProject(host, pr)
	if a.modulePanelProject() != pr {
		t.Fatal("SetModulePanelProject did not retain project for module panel host")
	}
}
