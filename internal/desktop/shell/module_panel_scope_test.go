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
