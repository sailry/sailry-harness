package shell

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestModulePanelTabParkedStealCloseAndDrop(t *testing.T) {
	a, _ := panelLifecycleApp()
	tab := panel.Tab{Kind: panel.Kind("module:tasks"), ID: "local/42"}

	closed := 0
	a.OpenConversation(firstPanelChat)
	a.OpenModulePanelTab(tab, panel.ModuleTab{
		Title:   "#42",
		Icon:    icons.Tasks,
		OnClose: func() { closed++ },
	})
	if !a.PanelOpen || !slices.Equal(a.ConversationTabs(firstPanelChat), []panel.Tab{tab}) {
		t.Fatalf("expected module tab open on first chat, open=%v tabs=%v", a.PanelOpen, a.ConversationTabs(firstPanelChat))
	}

	// Switch to second conversation so first conversation's panel parks.
	a.OpenConversation(secondPanelChat)
	a.MountPanel()
	if a.PanelOpen || !a.HasPanelTab(tab) {
		t.Fatalf("expected parked module tab on first chat while second chat is closed, open=%v has=%v", a.PanelOpen, a.HasPanelTab(tab))
	}

	// Re-opening the same module tab on the second conversation steals it from
	// the parked first conversation and folds the first conversation's sole-tab panel.
	a.OpenModulePanelTab(tab, panel.ModuleTab{
		Title:   "#42 moved",
		Icon:    icons.Tasks,
		OnClose: func() { closed++ },
	})
	if closed != 0 {
		t.Fatalf("stealing module tab across panels must not fire OnClose, got %d", closed)
	}
	if len(a.ConversationTabs(firstPanelChat)) != 0 {
		t.Fatalf("expected stolen tab removed from parked first chat, got %v", a.ConversationTabs(firstPanelChat))
	}
	if !a.PanelOpen || !slices.Equal(a.ConversationTabs(secondPanelChat), []panel.Tab{tab}) {
		t.Fatalf("expected module tab active on second chat, open=%v tabs=%v", a.PanelOpen, a.ConversationTabs(secondPanelChat))
	}

	// Park on second chat by switching back to first, then close while parked.
	a.OpenConversation(firstPanelChat)
	a.MountPanel()
	if !a.CloseModulePanelTab(tab) {
		t.Fatal("expected CloseModulePanelTab to close parked tab")
	}
	if closed != 1 || a.HasPanelTab(tab) || a.Panel.IsModuleTab(tab) {
		t.Fatalf("expected parked close to fire OnClose once and purge tab, closed=%d has=%v isModule=%v", closed, a.HasPanelTab(tab), a.Panel.IsModuleTab(tab))
	}
	a.OpenConversation(secondPanelChat)
	a.MountPanel()
	if a.PanelOpen || len(a.Panel.Tabs) != 0 {
		t.Fatalf("expected sole-tab parked panel to fold on close, open=%v tabs=%v", a.PanelOpen, a.Panel.Tabs)
	}

	// DropPanel releases moduleTabs when no other owner holds the tab.
	dropped := 0
	a.OpenModulePanelTab(tab, panel.ModuleTab{
		Title:   "#42 drop",
		Icon:    icons.Tasks,
		OnClose: func() { dropped++ },
	})
	a.OpenConversation(firstPanelChat)
	a.MountPanel()
	a.DropPanel(secondPanelChat)
	if dropped != 1 || a.Panel.IsModuleTab(tab) {
		t.Fatalf("expected DropPanel to invoke OnClose once and release module tab, dropped=%d isModule=%v", dropped, a.Panel.IsModuleTab(tab))
	}
}

func TestPagePanelNotPersistedInPrefs(t *testing.T) {
	a, _ := panelLifecycleApp()
	if a.keepsPanel("page/work") {
		t.Fatal("keepsPanel must reject page/* owners")
	}
	a.panels.mounted = "page/work"
	a.PanelOpen = true
	a.park("page/other", &ConversationPanel{Open: true})
	prefs := a.Prefs()
	if prefs.PanelOf != "" || prefs.PanelOpen {
		t.Fatalf("expected mounted page/* panel excluded from Prefs, got PanelOf=%q PanelOpen=%v", prefs.PanelOf, prefs.PanelOpen)
	}
	if _, saved := prefs.Panels["page/other"]; saved {
		t.Fatalf("expected parked page/* panel excluded from Prefs.Panels, got %+v", prefs.Panels)
	}
}

func TestRenderOverviewLayoutSweepsOpenedLifecycleOnUnmount(t *testing.T) {
	a, _ := panelLifecycleApp()
	a.mainLayoutWidth = overviewPairFull
	var events []bool
	mounted := true
	o := &composer.Overview{
		Title:      "Contact Card",
		Icon:       icons.Bot,
		CustomBody: func(c *ui.Context, close func()) { ui.Text(c, "Body") },
		Opened:     func(open bool) { events = append(events, open) },
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		kit.SetPreferences(c, kit.Preferences{})
		a.sweepOverviews()
		if mounted {
			a.RenderOverviewButton(c, "docked-overview/test", o, HeaderButton)
			a.RenderOverviewLayout(c, "docked-overview/test", o, func(float32) {
				ui.Text(c, "Transcript")
			})
		}
	}, 1280, 720, "en")
	tt.Frame()
	if !slices.Equal(events, []bool{true}) {
		t.Fatalf("expected single Opened(true) when docked overview mounts, got %v", events)
	}
	mounted = false
	tt.Frame()
	tt.Frame()
	if !slices.Equal(events, []bool{true, false}) {
		t.Fatalf("expected sweepOverviews to emit Opened(false) on unmount, got %v", events)
	}
}

func TestCanHostModulePanel(t *testing.T) {
	const route Page = "example.com/studio"
	showDetails := false
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Studio", Icon: icons.FileText},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					var s WorkspaceSlots
					if showDetails {
						s.Details = func(*ui.Context) {}
					}
					return s
				},
			}
		},
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	if !a.CanHostModulePanel() {
		t.Fatal("ConversationPage should host module panel tabs")
	}

	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()
	if !a.CanHostModulePanel() {
		t.Fatal("native module page without WorkspaceSlots.Details should host module panel tabs")
	}

	showDetails = true
	a.syncNativeWorkspace()
	if a.CanHostModulePanel() {
		t.Fatal("native module page with WorkspaceSlots.Details must not host module panel tabs")
	}

	showDetails = false
	a.Navigate(HostPage)
	if a.CanHostModulePanel() {
		t.Fatal("HostPage must not host module panel tabs")
	}
}

func TestWideNativePanelDefaultsToHalfWorkspaceWidth(t *testing.T) {
	const route Page = "example.com/studio-wide"
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Studio", Icon: icons.FileText},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{
						PreferenceKey:   "studio-wide/panel",
						MinDetailsWidth: 360,
						WideDetails:     true,
						Navigation:      func(*ui.Context) {},
						PanelScope:      func() string { return "session-1" },
					}
				},
			}
		},
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()
	a.OpenModulePanelTab(panel.Tab{Kind: panel.Kind("module:preview"), ID: "img-1"}, panel.ModuleTab{
		Title: "img-1",
		Icon:  icons.FileText,
	})
	if !a.wideNativePanel() {
		t.Fatal("expected wideNativePanel active")
	}
	// On a 1600px window with 240px nav and 56px rail: room = 1304, 50% = 652.
	want := (float32(1600) - RailWidth - NavWidth) / 2
	got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, 1600, NavWidth)
	if got != want {
		t.Fatalf("expected 50%% default width %v, got %v", want, got)
	}
	// Custom dragged width is preserved.
	a.pluginWorkspacePrefs().Width = 520
	if got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, 1600, NavWidth); got != 520 {
		t.Fatalf("expected dragged width 520 preserved, got %v", got)
	}
}
