package shell

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestNativeWorkspaceSlots(t *testing.T) {
	const route Page = "example.com/ssh"
	const key = "plugin:fixture/ssh/ssh-workspace"
	const details = "Fixture Assistant"
	active, closes := false, 0
	headerMounts := 0
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Fixture SSH", Icon: icons.Terminal, DefaultPinned: true},
		Render: func(c *ui.Context, _ *App) { ui.Button("Fixture PTY") },
		Workspace: func(*App) WorkspaceSlots {
			slots := WorkspaceSlots{
				PreferenceKey: key, MinNavigationWidth: 280, MinDetailsWidth: 320,
				DetailsLabel: details, Title: func(c *ui.Context) { ui.Button("Fixture tab") },
				Header: func(c *ui.Context) { ui.Text("Fixture actions") },
				Close:  func(*ui.Context) { closes++ },
			}
			if active {
				slots.Tabs = func(c *ui.Context) { ui.Button("Fixture document") }
				slots.Navigation = func(c *ui.Context) { ui.Text("Fixture files") }
				slots.Details = func(c *ui.Context) { ui.Text("Fixture session") }
				slots.DetailsHeader = func(c *ui.Context) {
					headerMounts++
					ui.Text("Fixture session heading")
				}
			}
			return slots
		},
	}
	base := New(preview.Load())
	base.Navigate(route)
	if base.NativePageEnabled(route) || base.Page != ConversationPage {
		t.Fatal("a native workspace is reachable without its module")
	}
	a := New(preview.Load(), page)
	prefs := a.Prefs()
	prefs.PluginWorkspaces = map[string]PluginWorkspacePrefs{key: {Width: 360, Folded: true}}
	a.SetPrefs(prefs)
	a.Navigate(route)
	tester := uitest.New(a.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(tester.Close)
	still(tester)
	tab, hasTab := headerButton(tester, "Fixture tab")
	actions, hasActions := tester.Find("Fixture actions")
	if a.HasNavigation() || a.hasDetails() || !hasActions || !hasTab || actions.Y+actions.H > HeaderHeight || actions.X < tab.Bounds.X+tab.Bounds.W {
		t.Fatal("the landing page did not show the header without resource columns")
	}
	active = true
	a.Notify()
	still(tester)
	files, shown := tester.Find("Fixture files")
	main, mainShown := tester.Find("Fixture PTY")
	if !shown || !mainShown || !a.NavShown() || files.X < RailWidth || main.X < RailWidth+280+cardGap+1 || sessionsShown(tester) {
		t.Fatalf("resource navigation %v and terminal %v did not share the shell columns", files, main)
	}
	if tester.HasText("Fixture session") || a.pluginWorkspacePrefs().Width != 360 {
		t.Fatal("the legacy workspace width and folded state were not restored")
	}
	clickButton(t, tester, details)
	settle(tester)
	panel, panelShown := tester.Find("Fixture session")
	heading, headingShown := tester.Find("Fixture session heading")
	if !panelShown || !headingShown || panel.X != 1280-cardGap-360+1 || heading.X != 1280-cardGap-360+1+14 || !inPanelStrip(heading, 1280-cardGap-360) || panel.Y != HeaderHeight+1+panelStripHeight {
		t.Fatalf("details %v and header %v were not drawn in their shell slots", panel, heading)
	}
	// A terminal update must not discard an open history picker in the header.
	before := headerMounts
	a.Notify()
	still(tester)
	if headerMounts != before || !tester.HasText("Fixture session heading") {
		t.Fatalf("window refresh replaced the details header: mounts %d -> %d", before, headerMounts)
	}
	tester.Key(ui.Cmd, ui.KeyB)
	settle(tester)
	if a.NavShown() || tester.HasText("Fixture files") {
		t.Fatal("the shell navigation shortcut did not fold the files")
	}
	clickButton(t, tester, i18n.In("en", "sidebar_toggle"))
	settle(tester)
	if !a.NavShown() || !tester.HasText("Fixture files") {
		t.Fatal("the shell navigation toggle did not restore the files")
	}
	if _, ok := headerButton(tester, "Fixture document"); !ok {
		t.Fatal("the workspace document was not in the Shell tab strip")
	}
	if _, ok := headerButton(tester, "Fixture tab"); !ok {
		t.Fatal("the workspace title did not stay in the Shell strip")
	}
	clickButton(t, tester, "Fixture PTY")
	tester.Key(ui.Cmd, ui.KeyW)
	tester.Frame()
	if closes != 1 || a.Page != route {
		t.Fatal("Close Tab in the terminal did not stay in the native workspace")
	}
	clickButton(t, tester, "Fixture tab")
	a.Do(CloseFocused.ID)
	tester.Frame()
	if closes != 2 || a.Page != route {
		t.Fatal("Close Tab from the title did not invoke the native workspace action")
	}
	a.Do(CloseFocused.ID)
	tester.Frame()
	if closes != 3 || a.Page != route {
		t.Fatal("consecutive Close Tab after closing a header tab did not keep focus in the workspace")
	}
	clickButton(t, tester, "Fixture document")
	a.Do(CloseFocused.ID)
	tester.Frame()
	if closes != 4 || a.Page != route {
		t.Fatal("Close Tab from the window strip missed the workspace action")
	}
	clickButton(t, tester, "Fixture document")
	tester.Key(ui.Cmd, ui.KeyW)
	tester.Frame()
	if closes != 5 || a.Page != route {
		t.Fatal("the tab shortcut missed the workspace action")
	}
	a.Navigate(ConversationPage)
	a.Notify()
	still(tester)
	if tester.HasText("Fixture document") || tester.HasText("Fixture files") || tester.HasText("Fixture session") || tester.HasText("Fixture tab") {
		t.Fatal("leaving the native route kept its slots")
	}
}

func TestNativeWorkspaceHideDetailsToggle(t *testing.T) {
	const route Page = "example.com/custom-header"
	var slots WorkspaceSlots
	a := New(preview.Load(), NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Fixture workspace", Icon: icons.Terminal},
		Render:    func(*ui.Context, *App) {},
		Workspace: func(*App) WorkspaceSlots { return slots },
	})
	a.Navigate(route)
	tester := uitest.New(a.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(tester.Close)
	details := i18n.In("en", "details")
	still(tester)
	if toggle, ok := headerButton(tester, details); !ok || !toggle.Disabled {
		t.Fatal("a workspace without details did not keep the default disabled toggle")
	}

	slots.HideDetailsToggle = true
	a.Notify()
	still(tester)
	if buttons(tester, details) != 0 {
		t.Fatal("the details toggle was still rendered for an opted-in workspace without details")
	}

	slots.Details = func(c *ui.Context) { ui.Text("Fixture details body") }
	slots.DetailsHeader = func(c *ui.Context) { ui.Text("Fixture details heading") }
	a.RevealDetails()
	a.Notify()
	still(tester)
	if buttons(tester, details) != 0 {
		t.Fatal("the details toggle was still rendered with the details panel open")
	}
	if !tester.HasText("Fixture details body") || !tester.HasText("Fixture details heading") {
		t.Fatal("hiding the toggle hid the details panel or its header")
	}

	slots.HideDetailsToggle = false
	a.Notify()
	still(tester)
	if toggle, ok := headerButton(tester, details); !ok || toggle.Disabled {
		t.Fatal("clearing the opt-in did not restore the enabled details toggle")
	}
}

func TestNativeWindowBindingBelongsToOneWindow(t *testing.T) {
	const route Page = "example.com/bound-workspace"
	type windowID struct{}
	type instance struct {
		visible func() bool
		synced  int
		closed  int
	}
	instances := map[string]*instance{}
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Fixture workspace", Icon: icons.Terminal},
		BindWindow: func(window WindowContext) WindowBinding {
			id, _ := window.Context.Value(windowID{}).(string)
			view := &instance{visible: window.Visible}
			instances[id] = view
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{PreferenceKey: id, Navigation: func(*ui.Context) {}}
				},
				Sync:  func() { view.synced++ },
				Close: func() { view.closed++ },
			}
		},
	}
	fixture := New(preview.Load(), page)
	fixture.BindWindow(t.Context())
	if len(instances) != 0 {
		t.Fatal("preview acquired a live window binding")
	}
	open := func(id string) *App {
		app := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
		app.BindWindow(context.WithValue(t.Context(), windowID{}, id))
		return app
	}
	first, second := open("first"), open("second")
	first.Navigate(route)
	first.SyncNativePages()
	first.syncNativeWorkspace()
	if !instances["first"].visible() || instances["second"].visible() || !first.HasNavigation() || first.pluginWorkspace != "first" {
		t.Fatal("the binding did not project only the active window's workspace")
	}
	if instances["first"].synced != 1 || instances["second"].synced != 0 {
		t.Fatal("sync reached a different window")
	}
	first.CloseWindowBindings()
	first.CloseWindowBindings()
	if instances["first"].closed != 1 || instances["first"].visible() || first.HasNavigation() || instances["second"].closed != 0 {
		t.Fatal("closing one binding did not release only that window's callbacks and slots")
	}
	second.CloseWindowBindings()
}

func TestWelcomeNavigateSubview(t *testing.T) {
	const route Page = "example.com/studio"
	var active string
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Studio", Icon: icons.Terminal},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{Render: func(*ui.Context) {}, OpenSubview: func(id string) bool {
				if id != "library" {
					return false
				}
				active = id
				return true
			}}
		},
	}
	app := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	app.BindWindow(t.Context())
	t.Cleanup(app.CloseWindowBindings)
	previous := app.Page
	if app.navigateWelcome(string(route)+"#unknown") || app.Page != previous || active != "" {
		t.Fatal("unknown destination changed the current page")
	}
	if !app.navigateWelcome(string(route)+"#library") || app.Page != route || active != "library" {
		t.Fatal("registered shortcut did not open its subview")
	}
}

// A page opened from a conversation sidebar row keeps that sidebar, in place
// of its own navigation, and the rail's conversation entry, until another
// page is shown.
func TestSidebarSectionRowKeepsTheConversationSidebar(t *testing.T) {
	const route Page = "example.com/bots"
	opened := 0
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Fixture work", Icon: icons.Terminal, DefaultPinned: true},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(c *ui.Context) { ui.Text("Fixture bot chat") },
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{PreferenceKey: "bots", Navigation: func(c *ui.Context) { ui.Text("Fixture work nav") }}
				},
				SidebarSections: func(*ui.Context) []SidebarSection {
					return []SidebarSection{{Key: "bots", Title: "Fixture bots", Rows: []SidebarSectionRow{
						{Key: "bot", Title: "Fixture bot", Open: func() { opened++ }},
					}}}
				},
			}
		},
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	tester := uitest.New(func(c *ui.Context) { a.SyncNativePages(); a.View(c) }, 1280, 820, 1, "en", opaque)
	t.Cleanup(tester.Close)
	still(tester)
	clickButton(t, tester, "Fixture bot")
	still(tester)
	if opened != 1 || a.Page != route || !tester.HasText("Fixture bot chat") {
		t.Fatal("the section row did not open its page")
	}
	if tester.HasText("Fixture work nav") || !tester.HasText("Fixture bots") || a.feature() != string(ConversationPage) {
		t.Fatal("the row's page replaced the conversation sidebar or left the rail's conversation entry")
	}
	a.Navigate(route)
	a.Notify()
	still(tester)
	if !tester.HasText("Fixture work nav") || a.feature() != string(route) {
		t.Fatal("opening the page itself did not show its own navigation")
	}
}

func TestSidebarOnlyRouteIgnoresFormerRailPin(t *testing.T) {
	const route Page = "fixture/contacts"
	var window WindowContext
	page := NativePage{Page: route, HideRail: true, Feature: Feature{ID: string(route), DefaultPinned: true}, BindWindow: func(ctx WindowContext) WindowBinding {
		window = ctx
		return WindowBinding{Render: func(c *ui.Context) { ui.Text("Main destination") }, SidebarSections: func(*ui.Context) []SidebarSection {
			return []SidebarSection{{Key: "destinations", Top: true, Rows: []SidebarSectionRow{{Key: "destination", Title: "Open destination"}}}}
		}}
	}}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.SetFeaturePreferences([]string{string(route)}, map[string]bool{string(route): true})
	a.BindWindow(t.Context())
	if _, listed := a.lookupFeature(string(route)); listed || !window.SidebarVisible() || window.Visible() {
		t.Fatal("initial sidebar-only route availability")
	}
	tt := ui.NewTesterWith(func() { a.View(ui.Current()) }, 1280, 820, opaque)
	t.Cleanup(tt.Close)
	still(tt)
	clickButton(t, tt, "Open destination")
	still(tt)
	if !a.NavShown() || !tt.HasText("Open destination") || !tt.HasText("Main destination") {
		t.Fatal("opening a native destination removed its shared sidebar")
	}
	a.Navigate(route)
	a.Notify()
	if !window.Visible() || !window.SidebarVisible() || !a.sidebarShown() || a.feature() != string(ConversationPage) {
		t.Fatal("direct route did not retain the conversation sidebar")
	}
	a.Navigate(SettingsPage)
	a.Notify()
	if window.SidebarVisible() || window.Visible() {
		t.Fatal("hidden sidebar retained its subscriptions")
	}
}

func TestNativeProjectRowDecorationAndMenuShareWindowAndProject(t *testing.T) {
	const route Page = "fixture/overview"
	var selected string
	page := NativePage{Page: route, HideRail: true, Feature: Feature{ID: string(route)}, BindWindow: func(WindowContext) WindowBinding {
		return WindowBinding{Render: func(*ui.Context) {}, ProjectRowBadge: func(c *ui.Context, p *viewmodel.Project) string {
			ui.Text("Status of " + p.Name)
			return "On track"
		},
			ProjectMenuEntry: func(_ *ui.Context, p *viewmodel.Project) SidebarMenuEntry {
				return SidebarMenuEntry{Label: "Configure project", Run: func() { selected = p.Host + "/" + p.ID }}
			}}
	}}
	project := &viewmodel.Project{ID: "project", Host: "host", Name: "Fixture project"}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}, Projects: []*viewmodel.Project{project}}, page)
	a.BindWindow(t.Context())
	tt := uitest.New(a.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(tt.Close)
	still(tt)
	if !tt.HasText("Status of Fixture project") {
		t.Fatal("missing project decoration")
	}
	row := visibleSidebarRow(t, tt, project.Name)
	if row.Description != "On track" {
		t.Fatalf("project row description = %q", row.Description)
	}
	b := row.Bounds
	tt.RightClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	if err := tt.ChooseMenuItem("Configure project"); err != nil {
		t.Fatal(err)
	}
	if selected != "host/project" || a.Page != route || !a.sidebarShown() {
		t.Fatalf("selected %q on %q", selected, a.Page)
	}
}

func TestNativeWorkspaceHeaderFollowsBindingAndTabShape(t *testing.T) {
	const route Page = "example.com/dynamic"
	owner, withTabs := "first", false
	var mounts int
	var clicked string
	label := ui.NewSignal("Initial")
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Fixture", Icon: icons.Terminal},
		Render: func(c *ui.Context, _ *App) { ui.Text("Body") },
		Workspace: func(*App) WorkspaceSlots {
			binding := owner
			slots := WorkspaceSlots{
				HeaderKey: binding,
				Title:     func(*ui.Context) { ui.Text(label.Get) },
				Header: func(*ui.Context) {
					mounts++
					ui.Button("Action").OnClick(func() { clicked = binding })
				},
				Close: func(*ui.Context) {},
			}
			if withTabs {
				slots.Tabs = func(*ui.Context) { ui.Button("Document") }
			}
			return slots
		},
	}
	a := New(preview.Load(), page)
	a.Navigate(route)
	tt := uitest.Fast(a.View, 1280, 820, "en")
	t.Cleanup(tt.Close)
	still(tt)
	defer uitest.CheckSignals(t, tt)
	b, ok := headerButton(tt, "Action")
	if !ok {
		t.Fatal("missing header action")
	}
	point := b.Bounds.Center()
	tt.Press(point, 0)
	tt.Frame()
	for range 4 {
		a.Notify()
		tt.Frame()
	}
	tt.Release(point)
	tt.Frame()
	if clicked != "first" || mounts != 1 {
		t.Fatalf("unchanged binding lost press: clicked=%q mounts=%d", clicked, mounts)
	}
	label.Set("Update")
	tt.Frame()
	if !tt.HasText("Update") || mounts != 1 {
		t.Fatal("bound action stopped updating")
	}
	withTabs = true
	a.Notify()
	tt.Frame()
	if _, ok := headerButton(tt, "Document"); !ok {
		t.Fatal("new tabs not shown")
	}
	owner = "second"
	a.Notify()
	tt.Frame()
	clickButton(t, tt, "Action")
	if clicked != "second" {
		t.Fatal("stale action after rebinding")
	}
	owner = ""
	a.Notify()
	tt.Frame()
	before := mounts
	a.Notify()
	tt.Frame()
	if mounts == before {
		t.Fatal("unkeyed snapshot failed to refresh")
	}
}

func TestNativeFeatureHeaderSurvivesNotifications(t *testing.T) {
	const route Page = "fixture:feature"
	var custom bool
	page := NativePage{Page: route, Feature: Feature{ID: string(route), Label: "search", Icon: icons.Terminal},
		Render: func(c *ui.Context, _ *App) { ui.Text("Body") },
		Workspace: func(*App) WorkspaceSlots {
			if custom {
				return WorkspaceSlots{Title: func(*ui.Context) { ui.Text("Custom title") }}
			}
			return WorkspaceSlots{}
		}}
	a := New(preview.Load(), page)
	a.Navigate(route)
	tt := uitest.Fast(a.View, 1280, 820, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	still(tt)
	start := len(tt.Remakes())
	for range 4 {
		a.Notify()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && strings.Contains(r.At, "/shell/header.go:") {
			t.Fatalf("rebuilt native feature title: %+v", r)
		}
	}
	custom = true
	a.Notify()
	tt.Frame()
	if !tt.HasText("Custom title") {
		t.Fatal("workspace title was not installed")
	}
	custom = false
	a.Notify()
	tt.Frame()
	if tt.HasText("Custom title") || !tt.HasText(i18n.In("en", "search")) {
		t.Fatal(tt.Texts())
	}
}
