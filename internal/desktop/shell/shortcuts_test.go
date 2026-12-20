package shell

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/identity"
)

// settle lets the columns' motion end.
func settle(tt *ui.Tester) {
	tt.Advance(time.Second)
	tt.Frame()
}

func TestHeaderCloseIgnoresKeyRepeat(t *testing.T) {
	var a App
	closed := 0
	tt := ui.NewTester(func() {
		row := ui.Row()
		a.headerShortcut(ui.Current(), row, &a.panelHeaderPane, func(*ui.Context) { closed++ })
		row.Children(func() { ui.ButtonBase().Label("Tab").Style(style.Size(80, 32)).AutoFocus() })
	}, 320, 200)
	defer tt.Close()
	tt.Frame()
	tt.KeyPress(ui.Cmd, ui.KeyW)
	tt.KeyRepeat(ui.Cmd, ui.KeyW)
	tt.KeyRelease(ui.Cmd, ui.KeyW)
	if closed != 1 {
		t.Fatalf("holding the header shortcut closed %d tabs", closed)
	}
}

// TestCloseShortcut groups the cases of one behavior; each keeps its own fixture.
func TestCloseShortcut(t *testing.T) {
	t.Run("CloseTabInFocusedPanel", testCloseTabInFocusedPanel)
	t.Run("CloseTabFromPanelHeaderTabClick", testCloseTabFromPanelHeaderTabClick)
	t.Run("CloseFocusedPage", testCloseFocusedPage)
	t.Run("CloseWithNothingClosableFocused", testCloseWithNothingClosableFocused)
	t.Run("ConversationHeaderAndKeys", headerParity)
}

// ⌘W in the focused panel closes its active tab, then the panel with its
// last tab, and the focus goes back to the conversation; the window
// stays.
func testCloseTabInFocusedPanel(t *testing.T) {
	a, tt := newTester(t)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyG)
	settle(tt)
	if len(a.Panel.Tabs) != 2 || a.Panel.Active.Kind != panel.Changes {
		t.Fatalf("tabs %v, active %q", a.Panel.Tabs, a.Panel.Active)
	}
	clickTree(t, tt, "README.md") // inside the panel
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(a.Panel.Tabs) != 1 || a.Panel.Active.Kind != panel.Files || !a.PanelOpen {
		t.Fatalf("⌘W closed more than the tab: tabs %v, open %v", a.Panel.Tabs, a.PanelOpen)
	}
	tt.Key(ui.Cmd, ui.KeyW)
	settle(tt)
	if len(a.Panel.Tabs) != 0 || a.PanelOpen {
		t.Fatalf("the last tab left tabs %v, open %v", a.Panel.Tabs, a.PanelOpen)
	}
	// The focus is back in the conversation, where ⌘W closes its tab, not
	// the panel.
	tt.Key(ui.Cmd, ui.KeyD)
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if !a.PanelOpen {
		t.Error("⌘W closed the panel from the conversation")
	}
}

// Clicking a tab in the right-panel header (without clicking the panel body
// below) must let native-menu Close Tab (⌘W -> Do("close")) close it directly,
// both on ConversationPage and on native module panel pages.
func testCloseTabFromPanelHeaderTabClick(t *testing.T) {
	a, tt := newTester(t)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyG)
	settle(tt)
	if len(a.Panel.Tabs) != 2 || a.Panel.Active.Kind != panel.Changes {
		t.Fatalf("tabs %v, active %q", a.Panel.Tabs, a.Panel.Active)
	}
	// Focus the composer first so focus is outside the panel, then click the
	// Files tab in the header and immediately dispatch native-menu Close Tab.
	click(t, tt, i18n.In("en", "composer"))
	filesTab, ok := panelStripButton(t, tt, i18n.In("en", "files"))
	if !ok {
		filesTab, ok = panelStripButton(t, tt, "README.md")
	}
	if !ok {
		t.Fatalf("missing Files tab in panel header; tabs=%v", a.Panel.Tabs)
	}
	tt.ClickAt(ui.Point{X: filesTab.Bounds.X + filesTab.Bounds.W/2, Y: filesTab.Bounds.Y + filesTab.Bounds.H/2})
	tt.Frame()
	if a.Panel.Active.Kind != panel.Files {
		t.Fatalf("clicking Files tab left active %v", a.Panel.Active)
	}
	a.Do(CloseFocused.ID)
	tt.Frame()
	if len(a.Panel.Tabs) != 1 || a.Panel.Active.Kind != panel.Changes || !a.PanelOpen {
		t.Fatalf("Close Tab after clicking header tab left tabs %v, open %v", a.Panel.Tabs, a.PanelOpen)
	}
	a.Do(CloseFocused.ID)
	settle(tt)
	if len(a.Panel.Tabs) != 0 || a.PanelOpen {
		t.Fatalf("second Close Tab left tabs %v, open %v", a.Panel.Tabs, a.PanelOpen)
	}

	// Native module page with scoped right panel tabs (e.g. Bot page).
	const modRoute Page = "page:assistant-tab-close"
	scope := "group:dev"
	modApp := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, NativePage{
		Page:    modRoute,
		Feature: Feature{ID: string(modRoute), Label: "Bots"},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(c *ui.Context) {
					ui.ButtonBase().Key("main-btn").Label("Main area").Style(style.Size(120, 32))
				},
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{PanelScope: func() string { return scope }}
				},
			}
		},
	})
	modApp.BindWindow(t.Context())
	modApp.Navigate(modRoute)
	modTester := uitest.New(modApp.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(modTester.Close)
	modTester.Frame()
	tab1 := panel.Tab{Kind: panel.Kind("module:task-session"), ID: "t1"}
	tab2 := panel.Tab{Kind: panel.Kind("module:task-session"), ID: "t2"}
	modApp.OpenModulePanelTab(tab1, panel.ModuleTab{Title: "Task Alpha"})
	modApp.OpenModulePanelTab(tab2, panel.ModuleTab{Title: "Task Beta"})
	modApp.Notify()
	modTester.Frame()
	settle(modTester)

	clickButton(t, modTester, "Main area")
	alphaTab, ok := panelStripButton(t, modTester, "Task Alpha")
	if !ok {
		t.Fatal("missing Task Alpha tab in module panel header")
	}
	modTester.ClickAt(ui.Point{X: alphaTab.Bounds.X + alphaTab.Bounds.W/2, Y: alphaTab.Bounds.Y + alphaTab.Bounds.H/2})
	modTester.Frame()
	if modApp.Panel.Active != tab1 {
		t.Fatalf("clicking Task Alpha left active %v", modApp.Panel.Active)
	}
	modApp.Do(CloseFocused.ID)
	modTester.Frame()
	if len(modApp.Panel.Tabs) != 1 || modApp.Panel.Active != tab2 || !modApp.PanelOpen {
		t.Fatalf("Close Tab on module panel header left tabs %v, open %v", modApp.Panel.Tabs, modApp.PanelOpen)
	}
	modApp.Do(CloseFocused.ID)
	settle(modTester)
	if len(modApp.Panel.Tabs) != 0 || modApp.PanelOpen {
		t.Fatalf("second Close Tab on module panel left tabs %v, open %v", modApp.Panel.Tabs, modApp.PanelOpen)
	}
}

// ⌘W in a focused Files or Git page closes its shown document first. The
// focus stays in the page, where the next close returns to the conversation.
func testCloseFocusedPage(t *testing.T) {
	for _, f := range []struct {
		label, inside string
		page          Page
	}{{"files", "A native desktop Agent workspace.", FilesPage}, {"git", "New text", GitPage}} {
		a, tt := newTester(t)
		clickButton(t, tt, i18n.In("en", f.label))
		settle(tt)
		project := a.project()
		if project == nil {
			t.Fatal("the resource page has no project")
		}
		opened := func() []string {
			if f.page == FilesPage {
				return project.Files.Open()
			}
			return project.Git.Open()
		}
		if len(opened()) != 1 {
			t.Fatalf("%s: the fixture has %d open documents, want 1", f.label, len(opened()))
		}
		// The rail's button has the focus: the page does not close.
		tt.Key(ui.Cmd, ui.KeyW)
		tt.Frame()
		if a.Page != f.page || len(opened()) != 1 {
			t.Fatalf("%s: ⌘W from the rail closed the page", f.label)
		}
		if f.page == GitPage {
			info, ok := tt.AccessNamed(f.inside)
			if !ok {
				t.Fatal("the Git page has no diff document")
			}
			tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		} else {
			click(t, tt, f.inside)
		}
		tt.Key(ui.Cmd, ui.KeyW)
		settle(tt)
		if a.Page != f.page || len(opened()) != 0 {
			t.Fatalf("%s: the first close left page %q and documents %v", f.label, a.Page, opened())
		}
		tt.Key(ui.Cmd, ui.KeyW)
		tt.Frame()
		if a.Page != ConversationPage {
			t.Errorf("%s: ⌘W left page %q", f.label, a.Page)
		}
	}
}

// ⌘W with nothing closable focused does nothing: the composer of the
// conversation has the focus while the panel shows a tab.
func testCloseWithNothingClosableFocused(t *testing.T) {
	a, tt := newTester(t)
	tt.Key(ui.Cmd, ui.KeyP)
	settle(tt)
	click(t, tt, i18n.In("en", "composer"))
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(a.Panel.Tabs) != 1 || !a.PanelOpen || a.Page != ConversationPage {
		t.Errorf("⌘W in the composer changed tabs %v, open %v, page %q", a.Panel.Tabs, a.PanelOpen, a.Page)
	}
	// Settings is a page ⌘W does not close.
	clickButton(t, tt, i18n.In("en", "settings"))
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if a.Page != SettingsPage {
		t.Errorf("⌘W closed Settings to page %q", a.Page)
	}
}

// Escape closes the popover on top only: the page under it, the panel and
// the search stay.
func TestEscapeClosesOnlyPopover(t *testing.T) {
	a, tt := newTester(t)
	clickButton(t, tt, i18n.In("en", "files"))
	settle(tt)
	click(t, tt, "A native desktop Agent workspace.")
	clickButton(t, tt, i18n.In("en", "features_all"))
	if !a.more {
		t.Fatal("More did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.more || a.Page != FilesPage {
		t.Fatalf("Escape left More %v, page %q", a.more, a.Page)
	}

	a, tt = newTester(t)
	tt.Key(ui.Cmd, ui.KeyP)
	settle(tt)
	click(t, tt, "README.md")
	tt.Frame()
	click(t, tt, "A native desktop Agent workspace.")
	clickButton(t, tt, i18n.In("en", "features_all"))
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.more || !a.PanelOpen || len(a.Panel.Tabs) != 1 {
		t.Fatalf("Escape left More %v, panel %v, tabs %v", a.more, a.PanelOpen, a.Panel.Tabs)
	}

	// Under the search, the search's own Escape clears the query first,
	// then closes the search alone.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("zz")
	tt.Key(0, ui.KeyEscape)
	if !a.search.open || a.search.query != "" {
		t.Fatalf("Escape left search %v, query %q", a.search.open, a.search.query)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.search.open || !a.PanelOpen {
		t.Errorf("Escape left search %v, panel %v", a.search.open, a.PanelOpen)
	}
}

// A text input keeps its editing keys: ⌘A selects its text and ⌘Z undoes,
// whatever the window binds.
func TestInputKeepsEditingKeys(t *testing.T) {
	a, tt := newTester(t)
	label := i18n.In("en", "composer")
	click(t, tt, label)
	tt.Type("hello")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("x")
	comp := a.Composer(a.Sidebar.Selected)
	if comp.Draft != "x" {
		t.Fatalf("⌘A did not select the draft: %q", comp.Draft)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || field.Value != "hello" || comp.Draft != "hello" {
		t.Errorf("⌘Z did not undo: draft %q, editor %q, focused %v", comp.Draft, field.Value, tt.Focused(label))
	}
}

// The native menu has the reference's menus, items and keys, localized,
// and its commands run scoped as their keys are.
func TestMenu(t *testing.T) {
	a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	product := identity.OfficialDesktop()
	a.Website, a.Feedback = product.Website, product.Feedback
	var sent []string
	menu := a.Menu("en", func(id string) { sent = append(sent, id) })
	type entry struct{ label, key string }
	cmd := func(mods ui.Modifiers, key ui.Key) string { return Accelerator(mods, key) }
	want := map[string][]entry{
		"Sailry": {{"About Sailry", ""}, {"Settings", cmd(ui.Cmd, ui.KeyComma)}, {"Services", ""},
			{"Hide Sailry", cmd(ui.Super, ui.KeyH)}, {"Hide Others", cmd(ui.Super|ui.Alt, ui.KeyH)}, {"Show All", ""},
			{"Quit Sailry", cmd(ui.Cmd, ui.KeyQ)}},
		"File": {{"New Conversation", cmd(ui.Cmd, ui.KeyN)}, {"New Project", cmd(ui.Cmd|ui.Alt, ui.KeyN)},
			{"Open Folder", cmd(ui.Cmd, ui.KeyO)}, {"Save", cmd(ui.Cmd, ui.KeyS)},
			{"Close Tab", cmd(ui.Cmd, ui.KeyW)}, {"Close Window", cmd(ui.Super|ui.Shift, ui.KeyW)}},
		"Edit": {{"Undo", cmd(ui.Cmd, ui.KeyZ)}, {"Redo", cmd(ui.Cmd|ui.Shift, ui.KeyZ)}, {"Cut", cmd(ui.Cmd, ui.KeyX)},
			{"Copy", cmd(ui.Cmd, ui.KeyC)}, {"Paste", cmd(ui.Cmd, ui.KeyV)}, {"Select All", cmd(ui.Cmd, ui.KeyA)}},
		"View": {{"Search", cmd(ui.Cmd, ui.KeyK)}, {"Find in Conversation", cmd(ui.Cmd, ui.KeyF)},
			{"Toggle Sidebar", cmd(ui.Cmd, ui.KeyB)}, {"Toggle Details", cmd(ui.Cmd, ui.KeyD)},
			{"Toggle Full Screen", cmd(ui.Ctrl|ui.Super, ui.KeyF)},
			{"Projects", ""}, {"Activity board", ""}, {"Files", ""}, {"Git", ""}, {"Bots", ""}, {"Scheduled tasks", ""}, {"Reminders", ""}, {"Usage", ""}, {"Market", ""}},
		"Window": {{"Minimize", cmd(ui.Super, ui.KeyM)}, {"Zoom", ""}, {"Bring All to Front", ""}},
		"Help":   {{"Website", ""}, {"Feedback", ""}, {"Logs", ""}, {"Welcome to Sailry", ""}},
	}
	var names []string
	for _, m := range menu {
		names = append(names, m.Label)
		var got []entry
		for _, it := range m.Submenu {
			if it.Type != mygo.MenuItemSeparator {
				got = append(got, entry{it.Label, it.Accelerator})
			}
		}
		if !slices.Equal(got, want[m.Label]) {
			t.Errorf("%s: %q, want %q", m.Label, got, want[m.Label])
		}
	}
	if !slices.Equal(names, []string{"Sailry", "File", "Edit", "View", "Window", "Help"}) {
		t.Errorf("menus %q", names)
	}
	// The items show the keys of now: a rebound one moves with the next
	// frame, one turned off shows none, and a menu built later starts there.
	t.Run("rebound keys", func(t *testing.T) {
		a, tt := newTester(t)
		menu := a.Menu("en", func(string) {})
		keys := func(menu []*mygo.MenuItem) map[string]string {
			out := map[string]string{}
			for _, m := range menu {
				for _, it := range m.Submenu {
					out[it.ID] = it.Accelerator
				}
			}
			return out
		}
		a.Settings.Keys.Record("conversation.new")
		a.Settings.Keys.Take(settings.Chord{Mods: ui.Cmd | ui.Shift, Key: ui.KeyN})
		a.Settings.Keys.Record("sidebar.toggle")
		a.Settings.Keys.Clear()
		a.Notify()
		tt.Frame()
		for _, menu := range [][]*mygo.MenuItem{menu, a.Menu("en", func(string) {})} {
			got := keys(menu)
			if got["conversation.new"] != cmd(ui.Cmd|ui.Shift, ui.KeyN) || got["sidebar.toggle"] != "" || got["app.search"] != cmd(ui.Cmd, ui.KeyK) || got[CloseFocused.ID] != cmd(ui.Cmd, ui.KeyW) {
				t.Errorf("menu keys after rebinding: %q", got)
			}
		}
		a.Settings.Keys.Record("conversation.new")
		a.Settings.Keys.Reset()
		a.Notify()
		tt.Frame()
		if got := keys(a.Menu("en", func(string) {})); got["conversation.new"] != cmd(ui.Cmd, ui.KeyN) {
			t.Errorf("a key reset to its default shows %q", got["conversation.new"])
		}
	})
	// Every entry but the features' names (Git) is translated in Chinese.
	zh := a.Menu("zh-CN", nil)
	for i, m := range menu {
		for j, it := range m.Submenu {
			if it.ID == "page:settings_plugins" && zh[i].Submenu[j].Label != "市场" {
				t.Errorf("module market menu label = %q", zh[i].Submenu[j].Label)
			}
			if it.Label != "" && i > 0 && !strings.HasPrefix(it.ID, "page:") && zh[i].Submenu[j].Label == it.Label {
				t.Errorf("%q is not translated", it.Label)
			}
		}
	}
	// The app's items send their command; Logs is disabled.
	for _, it := range menu[1].Submenu {
		if it.Click != nil {
			it.Click(it, nil)
		}
	}
	if !slices.Equal(sent, []string{"conversation.new", "project.new", "folder.open", "close"}) {
		t.Errorf("File sent %q", sent)
	}
	if logs := menu[5].Submenu[2]; logs.ID != "help.logs" || !logs.Disabled || logs.Click != nil {
		t.Errorf("Logs in preview: %+v", logs)
	}
	a.Hooks.OpenLogs = func() { t.Error("preview opened the real log folder") }
	if logs := a.Menu("en", a.Do)[5].Submenu[2]; !logs.Disabled || logs.Click != nil {
		t.Errorf("Logs in preview with a live hook: %+v", logs)
	}
	// A live window opens an available folder; the guide remains available.
	opened := 0
	logged := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	logged.Preview = false
	logged.Website, logged.Feedback = product.Website, product.Feedback
	if logs := logged.Menu("en", logged.Do)[5].Submenu[2]; !logs.Disabled || logs.Click != nil {
		t.Errorf("Logs without a live folder: %+v", logs)
	}
	logged.Hooks.OpenLogs = func() { opened++ }
	help := logged.Menu("en", logged.Do)[5].Submenu
	if logs := help[2]; logs.Disabled || logs.Click == nil {
		t.Error("Logs is disabled with a log folder")
	} else {
		logs.Click(logs, nil)
		logged.run(nil, "help.logs")
		if opened != 1 || !slices.Equal(logged.sent, []string{"help.logs"}) {
			t.Errorf("Logs opened %d times after sending %q", opened, logged.sent)
		}
	}
	logged.sent = nil
	if guide := help[4]; guide.ID != "app.welcome" || guide.Disabled || guide.Click == nil {
		t.Errorf("Welcome guide: %+v", guide)
	} else {
		guide.Click(guide, nil)
		if !slices.Equal(logged.sent, []string{"app.welcome"}) {
			t.Fatalf("Welcome guide sent %q", logged.sent)
		}
		logged.run(nil, logged.sent[0])
		if !logged.Welcome.Open {
			t.Error("the Help item did not open the welcome guide")
		}
	}
	// Find in Conversation sends its command, as ⌘F.
	if find := menu[3].Submenu[1]; find.Disabled || find.ID != "conversation.find" {
		t.Errorf("Find in Conversation %+v", find)
	}
}

// Close Tab of the menu closes what ⌘W closes where the focus is, and
// the window's commands wait while a dialog shows.
func TestMenuCommandsScoped(t *testing.T) {
	a, tt := newTester(t)
	tt.Key(ui.Cmd, ui.KeyP)
	settle(tt)
	a.Do(CloseFocused.ID) // the focus is nowhere
	tt.Frame()
	if len(a.Panel.Tabs) != 1 {
		t.Fatalf("Close Tab without focus closed tabs: %v", a.Panel.Tabs)
	}
	click(t, tt, "README.md")
	tt.Frame()
	click(t, tt, "A native desktop Agent workspace.")
	a.Do(CloseFocused.ID)
	settle(tt)
	a.Do(CloseFocused.ID)
	settle(tt)
	if len(a.Panel.Tabs) != 0 || a.PanelOpen {
		t.Fatalf("Close Tab in the panel left %v, open %v", a.Panel.Tabs, a.PanelOpen)
	}
	a.Do("page:files")
	tt.Frame()
	tt.Frame()
	click(t, tt, "README.md")
	tt.Frame()
	click(t, tt, "A native desktop Agent workspace.")
	project := a.project()
	if project == nil {
		t.Fatal("the Files page has no project")
	}
	a.Do(CloseFocused.ID)
	settle(tt)
	if a.Page != FilesPage || len(project.Files.Open()) != 0 {
		t.Fatalf("Close Tab in the Files page left page %q and documents %v", a.Page, project.Files.Open())
	}
	a.Do(CloseFocused.ID)
	tt.Frame()
	if a.Page != ConversationPage {
		t.Fatalf("Close Tab in the Files page left page %q", a.Page)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	a.Do("sidebar.toggle")
	tt.Frame()
	if !a.NavOpen {
		t.Error("Toggle Sidebar ran under the search")
	}
	// KEY-002: any modal dialog holds the menu's commands, also one the shell
	// does not open itself, and they run again once it closed.
	t.Run("delete confirmation", func(t *testing.T) {
		a, tt := newTester(t)
		if err := tt.RightClick("Port the neutral theme tokens"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(i18n.In("en", "session_delete")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		a.Do("conversation.new")
		a.Do("app.settings")
		a.Do(CloseFocused.ID)
		tt.Frame()
		if a.Page != ConversationPage || a.Sidebar.Selected == "" || a.Data.Find("sailry-go/theme") == nil {
			t.Fatalf("a menu command ran behind the confirmation: page %q, selected %q", a.Page, a.Sidebar.Selected)
		}
		tt.Key(0, ui.KeyEscape)
		settle(tt)
		a.Do("app.settings")
		tt.Frame()
		if a.Page != SettingsPage {
			t.Fatalf("Settings stayed held after the dialog closed: page %q", a.Page)
		}
	})
}
