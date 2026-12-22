package shell

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func inPanelBand(b ui.Rect, left float32) bool {
	return b.W > 0 && b.X >= left && b.Y >= 0 && b.Y+b.H <= HeaderHeight
}

// Static details headings stay inside the right card.
func inPanelStrip(b ui.Rect, left float32) bool {
	return b.W > 0 && b.X >= left+1 && b.Y >= HeaderHeight+1 && b.Y+b.H <= HeaderHeight+1+panelStripHeight
}

func panelStripButton(t *testing.T, tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	t.Helper()
	center, _ := handleCenter(t, tt, i18n.In("en", "details"))
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == name && !info.Offscreen && info.Bounds.H == 28 && inPanelBand(info.Bounds, center+cardGap/2) {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestPanelOpensWithShortcutsAndTabs(t *testing.T) {
	a, tt := newTester(t)
	defer checkShellSignals(t, tt)
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Advance(time.Second)
	tt.Frame()
	if !a.PanelOpen || !tt.HasText(i18n.In("en", "resource_browser")) {
		t.Fatalf("⌘D did not open the launcher: %q", tt.Texts())
	}
	snapshot(t, tt, "panel-launcher")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Advance(time.Second)
	tt.Frame()
	if a.Panel.Active.Kind != panel.Files || !tt.HasText("README.md") {
		t.Fatalf("⌘P did not show the Files fixture: %q", tt.Texts())
	}
	// The tab shows a passing document until its menu keeps it. The fixture's
	// open action then opens another document in its own tab.
	if !tt.HasText("A native desktop Agent workspace.") {
		t.Fatalf("the Files tab does not show the file: %q", tt.Texts())
	}
	// keepShown keeps the panel's shown tab from its menu.
	keepShown := func() {
		t.Helper()
		for _, info := range tt.AccessAll() {
			if b := info.Bounds; info.Role == ui.RoleButton && info.Selected && inPanelBand(b, 1280-cardGap-a.PanelWidth) {
				tt.RightClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
				tt.Frame()
				if err := tt.ChooseMenuItem(i18n.In("en", "workspace_tab_keep")); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				return
			}
		}
		t.Fatalf("no shown tab in the panel's strip: %q", tt.Texts())
	}
	keepShown()
	clickButton(t, tt, "Open fixture go.mod")
	tt.Frame()
	if len(a.Panel.Tabs) != 2 || a.Panel.Active != (panel.Tab{Kind: panel.Files, ID: "sailry-go/go.mod"}) || !codeHas(tt, "Code editor", "require github.com/egoist/mygo v0.8.3") {
		t.Fatalf("the file did not show in the Files tab: %v %q", a.Panel.Tabs, tt.Texts())
	}
	snapshot(t, tt, "panel-files")
	keepShown()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyG)
	tt.Frame()
	keepShown()
	clickTree(t, tt, "example.md")
	tt.Frame()
	if len(a.Panel.Tabs) != 4 || a.Panel.Active != (panel.Tab{Kind: panel.Changes, ID: "docs/example.md"}) ||
		!codeHas(tt, "New text", "search: command palette") {
		t.Fatalf("no diff tab: %v %q", a.Panel.Tabs, tt.Texts())
	}
	// Choosing a tab shows its item and its kind's side list, whose
	// selection stays the tree's own, as the files plugin's explorer.
	// At this width all four tabs fit in the panel strip.
	a.PanelWidth = 650
	setRuns(a, false)
	a.Notify()
	tt.Frame()
	click(t, tt, "README.md")
	tt.Frame()
	if !tt.HasText("A native desktop Agent workspace.") {
		t.Fatalf("the README tab did not restore its document: %q", tt.Texts())
	}
	snapshot(t, tt, "panel-changes")
	for _, k := range []panel.Kind{panel.History, panel.Documents, panel.Browser} {
		a.Panel.Open(k)
		a.Notify()
	}
	// Use the registered terminal contribution, not an unspecified terminal ID.
	a.openPanel(panel.Terminal)
	a.Notify()
	// Two files, two diffs and four other tabs use one strip.
	if len(a.Panel.Tabs) != 8 {
		t.Fatalf("tabs %v", a.Panel.Tabs)
	}
	tt.Frame()
	if !tt.HasText(i18n.In("en", "workspace_terminal_preview")) {
		t.Errorf("no terminal placeholder: %q", tt.Texts())
	}
	if _, ok := tt.AccessNamed(i18n.In("en", "navigation_tabs")); !ok {
		t.Error("eight tabs show no overflow menu")
	}
	// KEY-013: ⌘F from the conversation's input opens the conversation's
	// find bar.
	input, found := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !found {
		t.Fatalf("no composer input: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: input.Bounds.X + input.Bounds.W/2, Y: input.Bounds.Y + input.Bounds.H/2})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !a.Messages.SearchOpen() {
		t.Fatalf("⌘F outside the terminal opened no conversation find bar: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.Messages.SearchOpen() {
		t.Fatal("Escape left the conversation's find bar open")
	}
	// ⌘F in the terminal opens its find bar, not the conversation's.
	// The tab has no toolbar of its own: the shortcut alone opens the bar,
	// which MyGo closes with Done.
	click(t, tt, i18n.In("en", "workspace_terminal_preview"))
	tt.Frame()
	if tt.HasText("Done") || tt.HasText(i18n.In("en", "terminal_search_placeholder")) {
		t.Fatalf("the terminal tab shows a find control before ⌘F: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.HasText("Done") || a.Messages.SearchOpen() {
		t.Errorf("no terminal find bar, or the conversation's opened: %q", tt.Texts())
	}
	snapshot(t, tt, "panel-terminal")
	// A tab's close button closes it, the shown one and one behind it: the
	// button floats at the tab's end as the tab is hovered.
	terminal := a.Panel.Active
	prev := a.Panel.Tabs[len(a.Panel.Tabs)-2]
	clickPanelTabClose(t, tt, i18n.In("en", "terminal"))
	if len(a.Panel.Tabs) != 7 || slices.Contains(a.Panel.Tabs, terminal) || a.Panel.Active != prev {
		t.Fatalf("the close button left the shown tab: %v, active %v (want %v)", a.Panel.Tabs, a.Panel.Active, prev)
	}
	behind := a.Panel.Tabs[len(a.Panel.Tabs)-2]
	clickPanelTabClose(t, tt, "Phase 3 plan")
	if len(a.Panel.Tabs) != 6 || slices.Contains(a.Panel.Tabs, behind) || a.Panel.Active != prev {
		t.Fatalf("the close button left a tab behind the shown one: %v, active %v (want %v)", a.Panel.Tabs, a.Panel.Active, prev)
	}
	// ⌘W in the panel closes the active tab, then the others, then the
	// panel.
	for range 10 {
		tt.Key(ui.Cmd, ui.KeyW)
		tt.Frame()
	}
	if len(a.Panel.Tabs) != 0 || a.PanelOpen {
		t.Errorf("⌘W left %v, open %v", a.Panel.Tabs, a.PanelOpen)
	}
}

// The launcher lists its four resources, Browser, Terminal, Files and Git,
// centred in the panel, and neither History nor Documents.
func TestPanelLauncherCentred(t *testing.T) {
	// The rail names Files and Git too: the launcher's rows are the panel's.
	row := func(tt *ui.Tester, lang string, r panel.Resource) (ui.AccessInfo, bool) {
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleButton && info.Name == i18n.In(lang, r.Label) && info.Bounds.X >= 640 {
				return info, true
			}
		}
		return ui.AccessInfo{}, false
	}
	for _, lang := range []string{"en", "zh-CN"} {
		_, tt := newTesterLocale(t, lang)
		tt.Key(ui.Cmd, ui.KeyD)
		tt.Advance(time.Second)
		tt.Frame()
		// The launcher has no title: its rows are centred between the header
		// and the bottom of the card.
		for _, r := range panel.Resources[4:] {
			if _, listed := row(tt, lang, r); listed {
				t.Fatalf("%s: the launcher lists %s", lang, r.Label)
			}
		}
		head, ok := row(tt, lang, panel.Resources[0])
		tail, found := row(tt, lang, panel.Resources[3])
		if !ok || !found || head.Bounds.X < 640 || tail.Bounds.X != head.Bounds.X {
			t.Fatalf("%s: launcher rows %v %v: %+v %+v", lang, ok, found, head.Bounds, tail.Bounds)
		}
		first, last := head.Bounds.Y, tail.Bounds.Y+tail.Bounds.H
		above, below := first-HeaderHeight-1, 820-cardGap-1-last
		if above < 80 || above-below > 2 || below-above > 2 {
			t.Fatalf("%s: the rows are not vertically centred: %v above, %v below", lang, above, below)
		}
	}
	for _, r := range panel.Resources[:4] {
		a, tt := newTester(t)
		tt.Key(ui.Cmd, ui.KeyD)
		tt.Advance(time.Second)
		tt.Frame()
		button, ok := row(tt, "en", r)
		if !ok {
			t.Fatalf("the launcher has no %q row", r.Label)
		}
		tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
		tt.Frame()
		if a.Panel.Active.Kind != r.Kind || a.Page != ConversationPage {
			t.Errorf("the %q row opened %v on page %v", r.Label, a.Panel.Active, a.Page)
		}
	}
}

// sessionsShown reports whether the session sidebar shows: its New session
// header button and Projects section Add project button in the column beside the rail.
func sessionsShown(tt *ui.Tester) bool {
	hasNew, hasAdd := false, false
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleButton || info.Bounds.X < RailWidth || info.Bounds.X >= RailWidth+NavMax {
			continue
		}
		switch info.Name {
		case i18n.In("en", "conversation"):
			hasNew = true
		case i18n.In("en", "project_add"):
			hasAdd = true
		}
	}
	return hasNew && hasAdd
}

func inMainHeader(b ui.Rect) bool {
	return b.W > 0 && b.X >= RailWidth+1 && b.Y >= HeaderHeight+1 && b.Y+b.H <= HeaderHeight+1+mainHeaderHeight
}

func mainHeaderButton(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == name && inMainHeader(info.Bounds) {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

func mainHeaderTitle(tt *ui.Tester, title string, left float32) (ui.Rect, bool) {
	for _, info := range tt.AccessAll() {
		if info.Name == title && inMainHeader(info.Bounds) && info.Bounds.X >= left {
			return info.Bounds, true
		}
	}
	return ui.Rect{}, false
}

// headerButton finds a button of the header's band by its name, apart from
// controls of the same name below it.
func headerButton(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, info := range tt.AccessAll() {
		if b := info.Bounds; info.Role == ui.RoleButton && info.Name == name && b.W > 0 && b.Y+b.H <= HeaderHeight {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

// Each page owns its side column: the sessions beside the conversation and
// the host and project pages opened from it, the sections beside Settings,
// none beside the other pages, whose header has no toggle and where ⌘B
// leaves the saved choice.
func testSideColumns(t *testing.T) {
	a, tt := newTester(t)
	toggle := i18n.In("en", "sidebar_toggle")
	pages := []struct {
		name             string
		open             func()
		sessions, column bool
	}{
		{"files", func() { a.Navigate(FilesPage) }, false, false},
		{"conversation", func() { a.Navigate(ConversationPage) }, true, true},
		{"git", func() { a.Navigate(GitPage) }, false, false},
		{"host", func() { a.openHost("remote", false) }, true, true},
		{"activity", func() { a.Navigate(ActivityPage) }, false, false},
		{"project", func() { a.OpenProject(a.Data.Projects[0], ProjectActions{}) }, true, true},
		{"market", func() { a.Navigate(MarketPage) }, false, false},
		{"settings", func() { a.Navigate(SettingsPage) }, false, true},
	}
	for _, p := range pages {
		p.open()
		a.Notify()
		// One frame: the destination shows settled, with no motion.
		tt.Frame()
		button, shown := headerButton(tt, toggle)
		if a.HasNavigation() != p.column || shown != p.column || a.NavShown() != p.column {
			t.Errorf("%s: side column %v, toggle %v, want %v", p.name, a.HasNavigation(), shown, p.column)
		}
		if got := sessionsShown(tt); got != p.sessions {
			t.Errorf("%s: session sidebar shown %v, want %v", p.name, got, p.sessions)
		}
		if shown && (button.Bounds.X < RailWidth+NavWidth+cardGap+11 || button.Bounds.X > RailWidth+NavWidth+cardGap+13) {
			t.Errorf("%s: the page starts at %v on its first frame, want past the open column", p.name, button.Bounds.X)
		}
		if !a.NavOpen {
			t.Fatalf("%s: the saved choice closed", p.name)
		}
		tt.Key(ui.Cmd, ui.KeyB)
		settle(tt)
		if a.NavOpen == p.column {
			t.Errorf("%s: ⌘B left the choice open %v with a side column %v", p.name, a.NavOpen, p.column)
		}
		if p.column {
			if sessionsShown(tt) || a.NavShown() {
				t.Errorf("%s: ⌘B kept the column", p.name)
			}
			button, _ = headerButton(tt, toggle)
			tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
			settle(tt)
			if !a.NavOpen || sessionsShown(tt) != p.sessions {
				t.Errorf("%s: the toggle did not bring the column back", p.name)
			}
		}
	}
	// A closed choice stays closed across a page without a column and its
	// project menu. Returning to the conversation restores the same choice.
	a.Navigate(ConversationPage)
	a.NavOpen = false
	a.Notify()
	settle(tt)
	a.Navigate(FilesPage)
	a.Notify()
	tt.Frame()
	if a.NavOpen || a.Prefs().NavOpen || sessionsShown(tt) {
		t.Errorf("Files changed the closed choice: %v", a.NavOpen)
	}
	a.Navigate(ConversationPage)
	a.Notify()
	tt.Frame()
	// Past the app's name, which a window without traffic lights keeps.
	name, _ := tt.Find(i18n.In("en", "app"))
	if button, ok := headerButton(tt, toggle); !ok || a.NavOpen || sessionsShown(tt) || button.Bounds.X > max(RailWidth, name.W+24)+13 {
		t.Errorf("the conversation came back with open %v, toggle %v", a.NavOpen, button.Bounds)
	}
	a.Navigate(FilesPage)
	a.Notify()
	tt.Frame()
	project := a.Data.ProjectOf(a.Sidebar.Selected)
	if project == nil {
		t.Fatal("the Files page has no selected project")
	}
	selected := a.Sidebar.Selected
	switcher, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.In("en", "projects"))
	if !ok || switcher.Bounds.Y+switcher.Bounds.H > HeaderHeight {
		t.Fatalf("the Files page has no project menu: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: switcher.Bounds.X + switcher.Bounds.W/2, Y: switcher.Bounds.Y + switcher.Bounds.H/2})
	tt.Frame()
	clickItem(t, tt, project.Name)
	settle(tt)
	if a.Page != FilesPage || a.Sidebar.Selected != selected || a.NavOpen || sessionsShown(tt) {
		t.Errorf("the current project choice left page %q, selected %q, open %v", a.Page, a.Sidebar.Selected, a.NavOpen)
	}
	a.Navigate(ConversationPage)
	a.Notify()
	tt.Frame()
	button, ok := headerButton(tt, toggle)
	if !ok || a.NavOpen || sessionsShown(tt) {
		t.Fatalf("returning from Files changed the closed choice: open %v, toggle %v", a.NavOpen, ok)
	}
	tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	settle(tt)
	if !a.NavOpen || !sessionsShown(tt) {
		t.Error("the conversation's toggle did not restore its side column")
	}
	// The saved state is one choice and one width, as before: a page
	// without a column saves and restores them untouched, and a file from
	// before pages owned their columns loads.
	a.NavWidth = 300
	a.Navigate(MarketPage)
	a.Notify()
	tt.Frame()
	// The window's diff layout is saved with them: the choice above a diff
	// writes the app's (kit.DiffSplit), and a file without it is unified.
	a.Hooks.BeforeFrame = func(c *ui.Context) { kit.DiffSplit(c).Set(true) }
	a.Notify()
	tt.Frame()
	a.Hooks.BeforeFrame = nil
	dir := t.TempDir()
	if err := SavePrefs(dir, a.Prefs()); err != nil {
		t.Fatal(err)
	}
	b := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	b.SetPrefs(LoadPrefs(dir))
	if !b.NavOpen || b.NavWidth != 300 {
		t.Errorf("the choice did not come back from a page without a column: %+v", b.Prefs())
	}
	if !a.DiffSplit || !b.DiffSplit {
		t.Errorf("the split diff did not come back: chosen %v, restored %v", a.DiffSplit, b.DiffSplit)
	}
	if err := os.WriteFile(filepath.Join(dir, PrefsFile), []byte(`{"navWidth":280,"navOpen":false,"panelWidth":420,"panelOpen":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	b.SetPrefs(LoadPrefs(dir))
	if b.NavOpen || b.NavWidth != 280 || !b.PanelOpen || b.PanelWidth != 420 || b.DiffSplit {
		t.Errorf("an earlier file did not load: %+v", b.Prefs())
	}
	bt := uitest.New(b.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(bt.Close)
	b.Navigate(GitPage)
	b.Notify()
	bt.Frame()
	if _, ok := headerButton(bt, toggle); ok || sessionsShown(bt) {
		t.Error("the restored app shows a column beside Git")
	}
	b.Navigate(ConversationPage)
	b.toggleNav()
	b.Notify()
	settle(bt)
	if _, ok := headerButton(bt, toggle); !ok || !sessionsShown(bt) {
		t.Error("the restored app has no sessions beside the conversation")
	}
}

func TestSidebarToggleAndPrefs(t *testing.T) {
	t.Run("side columns", testSideColumns)
	a, tt := newTester(t)
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Advance(time.Second)
	tt.Frame()
	if a.NavOpen || tt.HasText("Show more") {
		t.Fatalf("⌘B did not close the sidebar")
	}
	snapshot(t, tt, "sidebar-closed")
	a.NavWidth, a.PanelOpen = 300, true
	a.Panel.Open(panel.Changes)
	a.Sidebar.SetCollapsed([]string{"notes"})
	dir := t.TempDir()
	if err := SavePrefs(dir, a.Prefs()); err != nil {
		t.Fatal(err)
	}
	b := New(a.Data)
	b.SetPrefs(LoadPrefs(dir))
	if b.NavOpen || b.NavWidth != 300 || !b.PanelOpen || b.Panel.Active.Kind != panel.Changes {
		t.Errorf("preferences did not come back: %+v", b.Prefs())
	}
	if got := b.Sidebar.Collapsed(); len(got) != 1 || got[0] != "notes" {
		t.Errorf("collapsed projects %v", got)
	}
	// A file's preview and a subagent's session are their conversation's:
	// their tabs are not kept, neither from a file that has them.
	// A narrow conversation panel stacks a list over its document. Its
	// handle sets the list's share of the height, the window's as the side
	// columns' widths are: it is saved, restored, and absent from an
	// earlier file, which loads the default.
	t.Run("stacked list", func(t *testing.T) {
		const (
			kind      panel.Kind = "stacked-fixture"
			listLabel            = "Fixture selection list"
			docLabel             = "Fixture document"
		)
		newApp := func() *App {
			side := float32(panel.WorkspaceSideWidth)
			assembly := Assemble(func(a *Assembly) {
				a.EnableProjects = true
				a.RegisterPanelResource(panel.Resource{
					Kind: kind, Label: "Stacked fixture", Icon: panel.ResourceOf(panel.Files).Icon,
					Render: func(c *ui.Context, _ *panel.State, _ panel.Tab) {
						panel.WorkspacePair(c, "fixture", &side, panel.WorkspaceBarHeight+3*panel.WorkspaceRowHeight,
							func(bool) { ui.Text(docLabel).Key("document") },
							func(bool) {
								ui.Column().Key("list").Style(style.Width(style.Fill), style.Height(480)).Children(func() { ui.Text(listLabel) })
							})
					},
				})
			})
			return NewWithAssembly(preview.Load(), assembly)
		}
		grip := func(tt *ui.Tester) ui.Rect {
			t.Helper()
			for _, e := range tt.AccessAll() {
				b := e.Bounds
				if e.Role == ui.RoleSplitter && b.H == 6 && b.W > 6 {
					list, hasList := tt.Find(listLabel)
					doc, hasDoc := tt.Find(docLabel)
					if !hasList || !hasDoc || list.Y+list.H > b.Y || doc.Y < b.Y+b.H/2 {
						t.Fatalf("the splitter %v did not separate the list %v from the document %v", b, list, doc)
					}
					return b
				}
			}
			t.Fatalf("no handle under the list: %q", tt.Texts())
			return ui.Rect{}
		}
		open := func(a *App) *ui.Tester {
			tt := uitest.New(a.View, 900, 820, 1, "en", opaque)
			t.Cleanup(tt.Close)
			a.NavOpen = false
			a.PanelOpen = true
			a.Panel.Open(kind)
			a.Notify()
			still(tt)
			tt.Frame()
			return tt
		}
		a := newApp()
		tt := open(a)
		before := grip(tt)
		if a.ListShare != panel.ListShare || a.Prefs().ListShare != panel.ListShare {
			t.Fatalf("the list starts with share %v, saved %v", a.ListShare, a.Prefs().ListShare)
		}
		x, y := before.X+before.W/2, before.Y+before.H/2
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.Frame()
		tt.MoveTo(ui.Point{X: x, Y: y - 30})
		tt.Frame()
		tt.MoveTo(ui.Point{X: x, Y: y - 60})
		tt.Frame()
		tt.Release(ui.Point{X: x, Y: y - 60})
		tt.Frame()
		tt.Frame()
		after := grip(tt)
		if !near(after.Y, before.Y-60) || a.ListShare >= panel.ListShare {
			t.Fatalf("dragging up 60 moved the handle from %v to %v, share %v", before.Y, after.Y, a.ListShare)
		}
		dir := t.TempDir()
		if err := SavePrefs(dir, a.Prefs()); err != nil {
			t.Fatal(err)
		}
		b := newApp()
		b.SetPrefs(LoadPrefs(dir))
		if got := grip(open(b)); b.ListShare != a.ListShare || got.Y != after.Y {
			t.Errorf("the list came back with share %v at %v, want %v at %v", b.ListShare, got.Y, a.ListShare, after.Y)
		}
		if err := os.WriteFile(filepath.Join(dir, PrefsFile), []byte(`{"navWidth":280,"navOpen":true}`), 0o644); err != nil {
			t.Fatal(err)
		}
		d := newApp()
		d.SetPrefs(LoadPrefs(dir))
		if got := grip(open(d)); d.ListShare != panel.ListShare || got.Y != before.Y {
			t.Errorf("an earlier file gave the list share %v at %v, want %v at %v", d.ListShare, got.Y, panel.ListShare, before.Y)
		}
	})
	t.Run("conversation tabs", func(t *testing.T) {
		a := New(preview.Load())
		a.Panel.Open(panel.Changes)
		a.Panel.ShowChild("child", "Child")
		a.Panel.ShowArtifact(conversation.File{ID: "file", Path: "notes.md"})
		p := a.Prefs()
		if want := []panel.Tab{{Kind: panel.Changes}}; !slices.Equal(p.PanelTabs, want) || p.PanelTab != want[0] {
			t.Errorf("saved tabs %v active %v, want %v", p.PanelTabs, p.PanelTab, want)
		}
		p.PanelTabs = append(p.PanelTabs, panel.Tab{Kind: panel.Artifact, ID: "file"}, panel.Tab{Kind: panel.Subagent, ID: "child"})
		p.PanelTab = panel.Tab{Kind: panel.Artifact, ID: "file"}
		b := New(preview.Load())
		b.SetPrefs(p)
		if want := []panel.Tab{{Kind: panel.Changes}}; !slices.Equal(b.Panel.Tabs, want) || b.Panel.Active != want[0] {
			t.Errorf("restored tabs %v active %v, want %v", b.Panel.Tabs, b.Panel.Active, want)
		}
	})
	// The panel is the conversation's: its tabs, the one shown and whether
	// its column is open leave with the conversation and come back with it,
	// also after a relaunch and when a draft becomes its session.
	t.Run("panel per conversation", func(t *testing.T) {
		a, tt := newTester(t)
		kinds := func(tabs []panel.Tab) string {
			var out []string
			for _, tab := range tabs {
				out = append(out, string(tab.Kind))
			}
			return strings.Join(out, " ")
		}
		// Terminal opens another terminal every time; Browser its page.
		a.openPanel(panel.Terminal)
		a.openPanel(panel.Terminal)
		a.openPanel(panel.Browser)
		a.openPanel(panel.Browser)
		a.Notify()
		tt.Frame()
		first := slices.Clone(a.Panel.Tabs)
		if got := kinds(first); got != "terminal terminal browser" || !a.PanelOpen || a.Panel.Active != first[2] {
			t.Fatalf("the first conversation's tabs %q, open %v, active %v", got, a.PanelOpen, a.Panel.Active)
		}
		a.PanelWidth = 500
		a.Notify()
		// Another conversation never shows them: its panel is closed until
		// it opens one of its own.
		a.Sidebar.Selected = themeChat
		a.Notify()
		tt.Frame()
		if a.PanelOpen || len(a.Panel.Tabs) != 0 {
			t.Fatalf("another conversation shows open %v, tabs %v", a.PanelOpen, a.Panel.Tabs)
		}
		a.openPanel(panel.Browser)
		a.Notify()
		tt.Frame()
		second := slices.Clone(a.Panel.Tabs)
		if kinds(second) != "browser" || slices.Contains(first, second[0]) || !slices.Equal(a.ConversationTabs(preview.Big), first) {
			t.Fatalf("the second conversation's tabs %v beside %v", second, a.ConversationTabs(preview.Big))
		}
		a.PanelWidth = 420
		a.Notify()
		// Coming back restores the tabs, the shown one and the column.
		a.Sidebar.Selected = preview.Big
		a.Notify()
		tt.Frame()
		if !slices.Equal(a.Panel.Tabs, first) || a.Panel.Active != first[2] || !a.PanelOpen || a.PanelWidth != 500 {
			t.Fatalf("back: tabs %v, active %v, open %v, width %v", a.Panel.Tabs, a.Panel.Active, a.PanelOpen, a.PanelWidth)
		}
		if got := a.AllPanelTabs(); len(got) != 4 || !a.HasPanelTab(second[0]) {
			t.Fatalf("all tabs %v", got)
		}
		// A relaunch brings each conversation its own.
		dir := t.TempDir()
		if err := SavePrefs(dir, a.Prefs()); err != nil {
			t.Fatal(err)
		}
		saved := LoadPrefs(dir)
		if saved.PanelOf != preview.Big || !slices.Equal(saved.PanelTabs, first) || !slices.Equal(saved.Panels[themeChat].Tabs, second) {
			t.Fatalf("saved %+v", saved)
		}
		b := New(preview.Load())
		b.SetPrefs(saved)
		tb := ui.NewTesterWith(func() { b.View(ui.Current()) }, 1280, 820, opaque)
		t.Cleanup(tb.Close)
		tb.Frame()
		if b.Sidebar.Selected != preview.Big || !slices.Equal(b.Panel.Tabs, first) || !b.PanelOpen {
			t.Fatalf("relaunched %q: tabs %v, open %v", b.Sidebar.Selected, b.Panel.Tabs, b.PanelOpen)
		}
		b.Sidebar.Selected = themeChat
		b.Notify()
		tb.Frame()
		if !slices.Equal(b.Panel.Tabs, second) || !b.PanelOpen {
			t.Fatalf("relaunched second: tabs %v, open %v", b.Panel.Tabs, b.PanelOpen)
		}
		// A page opened after the relaunch takes no restored page's number.
		b.Panel.New(panel.Browser)
		if b.HasPanelTab(b.Panel.Active) && (slices.Contains(first, b.Panel.Active) || slices.Contains(second, b.Panel.Active)) {
			t.Fatalf("a new page reuses %v", b.Panel.Active)
		}
		// A conversation shown first that is not the saved one leaves the
		// saved tabs to theirs.
		other := New(preview.Load())
		other.Sidebar.Selected = themeChat
		other.SetPrefs(saved)
		if !slices.Equal(other.Panel.Tabs, nil) || !slices.Equal(other.ConversationTabs(preview.Big), first) {
			t.Fatalf("the saved tabs went to %q: %v", other.Sidebar.Selected, other.Panel.Tabs)
		}
		// A file from before panels were per conversation names none: the
		// first conversation shown takes its tabs.
		old := saved
		old.PanelOf, old.Panels = "", nil
		legacy := New(preview.Load())
		legacy.Sidebar.Selected = themeChat
		legacy.SetPrefs(old)
		tl := ui.NewTesterWith(func() { legacy.View(ui.Current()) }, 1280, 820, opaque)
		t.Cleanup(tl.Close)
		tl.Frame()
		if !slices.Equal(legacy.Panel.Tabs, first) || !legacy.PanelOpen || len(legacy.ConversationTabs(preview.Big)) != 0 {
			t.Fatalf("an old file's tabs %v, open %v", legacy.Panel.Tabs, legacy.PanelOpen)
		}
		// A draft that becomes its session keeps its panel, shown or not.
		a.ReplaceConversationID(themeChat, "session/created")
		a.Notify()
		if !slices.Equal(a.ConversationTabs("session/created"), second) || len(a.ConversationTabs(themeChat)) != 0 {
			t.Fatalf("the created session's tabs %v", a.ConversationTabs("session/created"))
		}
		a.ReplaceConversationID(preview.Big, "session/shown")
		a.Notify()
		tt.Frame()
		if !slices.Equal(a.Panel.Tabs, first) || !slices.Equal(a.ConversationTabs("session/shown"), first) {
			t.Fatalf("the shown session's tabs %v", a.Panel.Tabs)
		}
		// A terminal has one tab in the window, and a removed conversation's
		// panel leaves whole.
		a.MovePanelTab(second[0], "session/shown")
		if len(a.ConversationTabs("session/created")) != 0 || !slices.Contains(a.Panel.Tabs, second[0]) {
			t.Fatalf("moved: %v", a.Panel.Tabs)
		}
		a.DropPanelTab(first[0])
		a.DropPanel("session/shown")
		if len(a.AllPanelTabs()) != 0 {
			t.Fatalf("dropped: %v", a.AllPanelTabs())
		}
	})
	// The file is one for the preview and every profile. The preview's rail
	// comes back from it, merged with the features of now; a profile's rail
	// is its own preferences', which the file neither replaces nor loses.
	t.Run("rail", func(t *testing.T) {
		a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
		a.moveFeature("page:git", "page:activity", false)
		a.unpinned["page:files"] = true
		saved := a.Prefs()
		if err := SavePrefs(dir, saved); err != nil {
			t.Fatal(err)
		}
		b := NewWithAssembly(preview.Load(), TestHarnessAssembly())
		b.SetPrefs(LoadPrefs(dir))
		if !slices.Equal(b.features, a.features) || !b.unpinned["page:files"] {
			t.Errorf("preview rail %v unpinned %v, want %v", b.features, b.unpinned, a.features)
		}
		stale := saved
		stale.Features = []string{"page:git", "page:gone", "page:conversation"}
		b = NewWithAssembly(preview.Load(), TestHarnessAssembly())
		b.SetPrefs(stale)
		if want := []string{"page:conversation", "page:git", "page:gone", "page:activity", "page:files", "page:bot", "page:scheduled_tasks", "page:reminders", "page:usage", "page:settings_plugins"}; !slices.Equal(b.features, want) {
			t.Errorf("stale order merged to %v, want %v", b.features, want)
		}

		live := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, TestHarnessAssembly())
		live.SetFeaturePreferences([]string{"page:conversation", "page:files", "page:activity", "page:git", "page:settings_plugins"}, map[string]bool{"page:git": false})
		order, pins := live.FeaturePreferences()
		live.SetPrefs(LoadPrefs(dir))
		if after, afterPins := live.FeaturePreferences(); !slices.Equal(after, order) || !maps.Equal(afterPins, pins) {
			t.Errorf("the UI state file changed a profile's rail: %v %v, want %v %v", after, afterPins, order, pins)
		}
		if p := live.Prefs(); !slices.Equal(p.Features, saved.Features) || !slices.Equal(p.Unpinned, saved.Unpinned) {
			t.Errorf("a live window rewrote the preview's rail: %v %v, want %v %v", p.Features, p.Unpinned, saved.Features, saved.Unpinned)
		}
	})
}

// TestSearch groups the cases of one behavior; each keeps its own fixture.
func TestSearch(t *testing.T) {
	t.Run("SearchOpensConversation", testSearchOpensConversation)
	t.Run("SearchFolderKeys", testSearchFolderKeys)
	t.Run("SearchRules", testSearchRules)
}

func testSearchOpensConversation(t *testing.T) {
	a, tt := newTester(t)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyEnter) // Sessions, the first folder
	tt.Frame()
	tt.Type("neutral theme")
	tt.Frame()
	snapshot(t, tt, "search")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.Sidebar.Selected != "sailry-go/theme" || a.search.open {
		t.Errorf("search chose %q, open %v", a.Sidebar.Selected, a.search.open)
	}
	// The search opens anew: not in the folder and query it closed with.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !a.search.open || a.search.folder != "" || a.search.query != "" {
		t.Errorf("reopened search: %+v", a.search)
	}
}

// A folder of the search has no back row: Backspace on an empty query
// goes back to the root, and Escape clears the query, then goes back,
// then closes.
func testSearchFolderKeys(t *testing.T) {
	a, tt := newTester(t)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyEnter) // Chats, the first folder
	tt.Frame()
	if a.search.folder == "" {
		t.Fatal("Enter opened no folder")
	}
	if tt.HasText(i18n.In("en", "reference_back")) {
		t.Error("the folder shows a back row")
	}
	snapshot(t, tt, "search-folder")
	// Backspace edits a query and goes back only once it is empty.
	tt.Type("w")
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.search.query != "" || a.search.folder == "" {
		t.Fatalf("Backspace on a query left %q in %q", a.search.query, a.search.folder)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.search.folder != "" || !a.search.open {
		t.Fatalf("Backspace on an empty query left folder %q, open %v", a.search.folder, a.search.open)
	}
	// Escape: the query, then the folder, then the search.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("w")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.search.query != "" || a.search.folder == "" || !a.search.open {
		t.Fatalf("first Escape: query %q, folder %q, open %v", a.search.query, a.search.folder, a.search.open)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.search.folder != "" || !a.search.open {
		t.Fatalf("second Escape: folder %q, open %v", a.search.folder, a.search.open)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.search.open {
		t.Error("third Escape left the search open")
	}
}

func TestKnowledgeViewer(t *testing.T) {
	a, tt := newTester(t)
	link := "sailry-knowledge://docs/frame-motion?revision=3"
	a.Hooks.BeforeFrame = func(c *ui.Context) {
		if link != "" {
			a.OpenKnowledgeOn(c, "", link)
			link = ""
		}
	}
	a.Notify()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("docs/shell/frame.md") {
		t.Fatalf("no knowledge viewer: %q", tt.Texts())
	}
	snapshot(t, tt, "knowledge")
	click(t, tt, i18n.In("en", "knowledge_next"))
	tt.Frame()
	if a.reading.Page != 1 {
		t.Error("Next did not page")
	}
	t.Run("live knowledge viewer", testLiveKnowledge)
}

// The shell's pure rules: a knowledge link's parts, and a feature's move in
// the rail's order.
func TestShellRules(t *testing.T) {
	t.Run("ParseSource", func(t *testing.T) {
		if s, ok := ParseSource("sailry-knowledge://docs/frame?revision=3"); !ok || s.Collection != "docs" || s.Chunk != "frame" || s.Revision != "3" {
			t.Errorf("valid link: %+v %v", s, ok)
		}
		for _, bad := range []string{
			"sailry-knowledge://docs/frame?revision=3&path=x",
			"sailry-knowledge://docs/frame?revision=3#L9",
			"sailry-knowledge://docs/frame/more?revision=3",
			"sailry-knowledge://docs/frame?revision=3&revision=4",
			"https://docs/frame?revision=3",
			"sailry-knowledge://user@docs/frame?revision=3",
			"sailry-knowledge://docs:80/frame?revision=3",
		} {
			if _, ok := ParseSource(bad); ok {
				t.Errorf("%q passed", bad)
			}
		}
	})
	t.Run("MoveFeature", func(t *testing.T) {
		order := []string{"page:conversation", "page:activity", "page:files", "page:git", "page:settings_plugins"}
		a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
		a.SetFeaturePreferences(order, nil)
		a.moveFeature("page:git", "page:activity", false)
		if a.features[1] != "page:git" {
			t.Errorf("move: %v", a.features)
		}
		a.moveFeature("page:activity", "page:settings_plugins", true)
		if a.features[len(a.features)-1] != "page:settings_plugins" {
			t.Errorf("something went after Market: %v", a.features)
		}
		a.moveFeature("page:conversation", "page:git", true)
		if a.features[0] != "page:conversation" {
			t.Errorf("Conversation moved: %v", a.features)
		}
	})
	t.Run("LoadingMarks", testLoadingMarks)
}

func testSearchRules(t *testing.T) {
	groups := []Group{{Choices: []Choice{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta", Keywords: []string{"billing-api"}}}}, {Heading: "x", Choices: []Choice{{ID: "c", Label: "Gamma"}}}}
	if got := Filter(groups, "BILL"); len(got) != 1 || len(got[0].Choices) != 1 || got[0].Choices[0].ID != "b" {
		t.Errorf("keyword match: %+v", got)
	}
	if got := Filter(groups, ""); len(got) != 2 {
		t.Errorf("empty query: %+v", got)
	}
}

// TestMoreDragShowsInsertionLine drags Activity over the lower half of
// Files in More: the line shows in the gap between Files and Git, not at
// the list's ends, and the drop puts Activity there.
func TestMoreDragShowsInsertionLine(t *testing.T) {
	a, tt := newTester(t)
	// Off the rail, so their names are the popover's rows alone.
	for _, id := range []string{"page:activity", "page:files", "page:git", "page:bot", "page:scheduled_tasks", "page:reminders", "page:usage", "page:settings_plugins"} {
		a.unpinned[id] = true
		a.Notify()
	}
	a.more = true
	a.Notify()
	tt.Frame()
	tt.Advance(time.Second) // the popover's entrance
	tt.Frame()
	row := func(key string) ui.Rect {
		r, ok := tt.Find(a.translations.In("en", key))
		if !ok {
			t.Fatalf("no %s row: %q", key, tt.Texts())
		}
		return r
	}
	activity, files, git, scheduled, reminders := row("activity"), row("files"), row("git"), row("scheduled_tasks_title"), row("reminders_page_title")
	center := func(r ui.Rect) float32 { return r.Y + r.H/2 }
	gap := func(upper, lower ui.Rect) float32 { return (upper.Y + upper.H + lower.Y) / 2 }
	x := files.X + 10 // over the row's start, left of the dragged copy
	dark := func(y float32) bool {
		img := tt.Image()
		s := float32(img.Bounds().Dx()) / 1280
		c := img.RGBAAt(int(x*s), int(y*s))
		return int(c.R)+int(c.G)+int(c.B) < 3*200
	}
	if dark(gap(files, git)) {
		t.Fatal("a line shows before any drag")
	}
	px, py := activity.X+12, center(activity)
	tt.Press(ui.Point{X: px, Y: py}, 0)
	tt.Frame()
	// Down to the lower half of Files, then right, so the copy following
	// the pointer leaves the row's start uncovered.
	for _, step := range [][2]float32{{px, py + 8}, {px, center(files) + 10}, {px + 160, center(files) + 10}} {
		tt.MoveTo(ui.Point{X: step[0], Y: step[1]})
		tt.Frame()
	}
	tt.Frame()
	snapshot(t, tt, "more-drag")
	if !dark(gap(files, git)) {
		t.Error("no line between Files and Git")
	}
	if dark(gap(activity, files)) || dark(gap(scheduled, reminders)) {
		t.Error("a line shows away from the pointer")
	}
	tt.Release(ui.Point{X: px + 160, Y: center(files) + 10})
	tt.Frame()
	tt.Frame()
	want := []string{"page:conversation", "page:files", "page:activity", "page:git", "page:bot", "page:scheduled_tasks", "page:reminders", "page:usage", "page:settings_plugins"}
	if !slices.Equal(a.features, want) {
		t.Errorf("order %v, want %v", a.features, want)
	}
}

// Collapsed, the page's header starts past the traffic lights, and goes
// back to the edge in full screen, where MyGo reports none.
func TestHeaderClearsTrafficLights(t *testing.T) {
	a, tt := newTester(t)
	tt.SetTitleBar(ui.TitleBar{Height: 28, Left: 70})
	a.NavOpen = false
	a.Notify()
	for range 3 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	b, ok := tt.AccessNamed(i18n.In("en", "sidebar_toggle"))
	if !ok || b.Bounds.X < trafficLights {
		t.Fatalf("the sidebar toggle starts at %v under the lights", b.Bounds)
	}
	name, visible := tt.Find(i18n.In("en", "app"))
	if !visible || name.X < trafficLights || name.X+name.W > b.Bounds.X {
		t.Fatalf("collapsed header: product name %v, toggle %v", name, b.Bounds)
	}
	tt.SetTitleBar(ui.TitleBar{})
	tt.Frame()
	full, ok := tt.AccessNamed(i18n.In("en", "sidebar_toggle"))
	if !ok || !layoutNear(b.Bounds.X-full.Bounds.X, trafficLights-12) {
		t.Errorf("unexpected full screen inset: %v -> %v", b.Bounds, full.Bounds)
	}
	t.Run("icon buttons", testIconButtons)
	t.Run("header split", testHeaderSplit)
}

// headerLine reports the band's short divider at x: a one-DIP line there at
// the band's middle, and none at its top, where a full-height line would be.
func headerLine(tt *ui.Tester, x float32) float32 {
	if lineAt(tt, x-2, x+3, HeaderHeight/2-6, HeaderHeight/2+6) == x && lineAt(tt, x-2, x+3, 3, 3) < 0 {
		return x
	}
	return -1
}

// paneEdgeAt finds the first column of the pane fill after the shadow.
// Measure the same straight edge at both ends, clear of the rounded corners.
func paneEdgeAt(tt *ui.Tester, split float32) float32 {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1280
	for x := split - 3; x < split+3; x++ {
		edge := true
		for _, y := range []float32{HeaderHeight + 40, 700} {
			at := func(dx float32) uint8 { return img.RGBAAt(int((x+dx+.5)*scale), int(y*scale)).R }
			if at(-1) >= at(0) || at(0) != at(1) || at(1) != at(2) {
				edge = false
			}
		}
		if edge {
			return x
		}
	}
	return -1
}

// lineAt finds the one vertical line between from and to that shows on both
// rows y0 and y1.
func lineAt(tt *ui.Tester, from, to, y0, y1 float32) float32 {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1280
	found := float32(-1)
	for x := from; x < to; x++ {
		line := true
		for _, y := range []float32{y0, y1} {
			at := img.At(int((x+0.5)*scale), int(y*scale))
			if at == img.At(int((x-2+0.5)*scale), int(y*scale)) || at == img.At(int((x+2+0.5)*scale), int(y*scale)) {
				line = false
			}
		}
		if line {
			if found >= 0 {
				return -1
			}
			found = x
		}
	}
	return found
}

// status is the box of the header's session status: the strip's avatars of
// the band, from the first to the last.
func status(tt *ui.Tester) (ui.Rect, bool) {
	var r ui.Rect
	for _, info := range tt.AccessAll() {
		b := info.Bounds
		if info.Role != ui.RoleButton || b.Y+b.H > HeaderHeight || b.W == 0 {
			continue
		}
		for _, lane := range []string{"activity_waiting", "activity_running", "activity_completed"} {
			if !strings.Contains(info.Name, " · "+i18n.In("en", lane)) {
				continue
			}
			if r.W == 0 {
				r = b
			}
			end := max(r.X+r.W, b.X+b.W)
			r.X = min(r.X, b.X)
			r.W = end - r.X
		}
	}
	return r, r.W > 0
}

// setRuns leaves every session idle, or the selected one running.
func setRuns(a *App, running bool) {
	each := func(list []*preview.Conversation) {
		for _, cv := range list {
			cv.Status = preview.Idle
			if running && cv.ID == a.Sidebar.Selected {
				cv.Status = preview.Running
			}
		}
	}
	for _, pr := range a.Data.Projects {
		each(pr.Conversations)
	}
	each(a.Data.Unassigned)
}

// still shows the frame a change made outside an event settles to: the
// frame that starts the columns' motion, then the one after it ended.
func still(tt *ui.Tester) {
	tt.Frame()
	settle(tt)
}

// Shared status and the panel toggle stay in the window header. Page controls and details
// titles belong inside the cards they describe.
func testHeaderSplit(t *testing.T) {
	a, tt := newTester(t)
	// The band's buttons are told from the transcript's by where they are,
	// and the transcript scrolls under the band: with the queue tray folded
	// a message's Copy and Edit rest there. Unfolded, the transcript is
	// where these checks were written for.
	unfoldQueue(t, tt)
	en := func(k string) string { return i18n.In("en", k) }
	fold := func() ui.AccessInfo {
		t.Helper()
		info, ok := headerButton(tt, en("details"))
		if !ok {
			t.Fatalf("no fold toggle: %q", tt.Texts())
		}
		return info
	}
	end := func(r ui.Rect) float32 { return r.X + r.W }
	// below reports a control named name under the band, right of x.
	below := func(role ui.AccessRole, name string, x float32) bool {
		for _, info := range tt.AccessAll() {
			if b := info.Bounds; info.Role == role && info.Name == name && b.W > 0 && b.Y >= HeaderHeight && b.X >= x {
				return true
			}
		}
		return false
	}
	// The preview tag precedes the panel toggle.
	tag := func() ui.Rect {
		t.Helper()
		r, ok := tt.Find(en("preview"))
		if !ok || r.Y+r.H > HeaderHeight {
			t.Fatalf("no preview tag in the band: %v %v", r, ok)
		}
		return r
	}
	var split float32
	for _, inset := range []float32{0, 138} {
		// MyGo reports the window buttons' room at the right on Windows and
		// Linux: the cluster ends 12 before it.
		tt.SetTitleBar(ui.TitleBar{Height: 32, Right: inset})
		bandEnd := 1280 - inset - 12
		if got := HeaderInsets(ui.TitleBar{Right: inset}); got != 12+inset {
			t.Errorf("inset %v: the header keeps %v clear", inset, got)
		}
		for _, running := range []bool{false, true} {
			setRuns(a, running)
			for _, open := range []bool{false, true} {
				a.PanelOpen = open
				a.Notify()
				still(tt)
				split = 1280 - cardGap - a.PanelWidth
				name := fmt.Sprintf("inset %v, running %v, open %v", inset, running, open)
				right := float32(1280 - cardGap - 1)
				if open {
					right = split - cardGap - 1
				}
				want := bandEnd - HeaderButton
				f := fold()
				if f.Bounds.X != want || f.Bounds.Y != (HeaderHeight-HeaderButton)/2 || f.Disabled || buttons(tt, en("details")) != 1 {
					t.Errorf("%s: the fold toggle is %+v, want x %v", name, f, want)
				}
				st, shown := status(tt)
				if shown != running {
					t.Fatalf("%s: session status shown %v", name, shown)
				}
				for _, key := range []string{"chat_search", "chat_assets_title"} {
					if button, found := headerButton(tt, en(key)); found {
						t.Errorf("%s: page action %q leaked into the window header at %v", name, key, button.Bounds)
					}
				}
				find, found := mainHeaderButton(tt, en("chat_search"))
				overview, ok := mainHeaderButton(tt, en("chat_assets_title"))
				if !found || !ok {
					t.Fatalf("%s: the card lacks Find (%v) or the overview (%v)", name, found, ok)
				}
				if find.Bounds.Y != HeaderHeight+1+(mainHeaderHeight-HeaderButton)/2 || overview.Bounds.Y != find.Bounds.Y || overview.Bounds.X != end(find.Bounds)+4 || end(overview.Bounds) != right-14 {
					t.Errorf("%s: misplaced card actions: Find %v, overview %v, toggle %v", name, find.Bounds, overview.Bounds, f.Bounds)
				}
				g := tag()
				boundary := f.Bounds.X
				if open {
					boundary = split - cardGap/2
				}
				if running && end(st) != g.X-ButtonGap || end(g) != boundary-ButtonGap {
					t.Errorf("%s: status %v and preview %v should precede %v", name, st, g, boundary)
				}
				if line := headerLine(tt, split-cardGap/2); (line >= 0) != open {
					t.Errorf("%s: unexpected panel divider at %v", name, line)
				}
				if open {
					if col := paneEdgeAt(tt, split); col != split {
						t.Errorf("%s: the card's edge is at %v, want %v", name, col, split)
					}
				}
			}
		}
	}
	tt.SetTitleBar(ui.TitleBar{})
	setRuns(a, true)
	// The divider follows the middle of the gutter when resized.
	a.PanelOpen, a.PanelWidth = true, 480
	a.Notify()
	still(tt)
	split = 1280 - cardGap - a.PanelWidth
	if line, col := headerLine(tt, split-cardGap/2), paneEdgeAt(tt, split); line != split-cardGap/2 || col != split {
		t.Errorf("resized: the band has divider %v, the card starts at %v, want %v", line, col, split)
	}
	a.PanelWidth = PanelWidth
	a.Notify()
	still(tt)
	split = 1280 - cardGap - a.PanelWidth
	// The panel tabs and their menus share the window header.
	tt.Key(ui.Cmd, ui.KeyP)
	still(tt)
	for _, k := range []panel.Kind{panel.History, panel.Browser, panel.Terminal, panel.Documents} {
		a.Panel.Open(k)
		a.Notify()
	}
	a.Panel.Show(a.Panel.Tabs[0])
	a.Notify()
	still(tt)
	shot(t, tt, "en-conversation-panel-open")
	var tabs []ui.Rect
	names := map[string]bool{}
	for _, info := range tt.AccessAll() {
		b := info.Bounds
		if info.Offscreen || info.Role != ui.RoleButton || !inPanelBand(b, split) || info.Name == en("close") {
			continue
		}
		tabs = append(tabs, b)
		names[info.Name] = true
	}
	// The tabs that do not fit beside the menus scroll.
	if len(tabs) < 2 || len(tabs) > len(a.Panel.Tabs) {
		t.Fatalf("the card shows %d tabs of %v: %q", len(tabs), a.Panel.Tabs, tt.Texts())
	}
	for _, info := range tt.AccessAll() {
		if b := info.Bounds; !info.Offscreen && info.Role == ui.RoleButton && names[info.Name] && inPanelStrip(b, split) {
			t.Errorf("the tab %q is repeated inside the card at %v", info.Name, b)
		}
	}
	plus, ok := tt.AccessByRole(ui.RoleMenuButton, en("details"))
	all, found := tt.AccessByRole(ui.RoleMenuButton, en("navigation_tabs"))
	if !ok || !found || !inPanelBand(plus.Bounds, split) || !inPanelBand(all.Bounds, split) {
		t.Fatalf("the tabs' menus are not inside the panel: %+v %+v", plus.Bounds, all.Bounds)
	}
	if tabs[0].X != split+1+kit.PanelInset || !(end(tabs[0]) <= all.Bounds.X && end(all.Bounds) <= plus.Bounds.X) || end(plus.Bounds) != fold().Bounds.X-ButtonGap {
		t.Errorf("the panel does not align tabs, overflow and add: %v %v %v", tabs[0], all.Bounds, plus.Bounds)
	}
	st, shown := status(tt)
	if !shown || end(st) != tag().X-ButtonGap || end(tag()) != split-cardGap/2-ButtonGap || end(fold().Bounds) != 1280-HeaderInsets(ui.TitleBar{}) {
		t.Errorf("the panel strip displaced status %v, preview %v or toggle %v", st, tag(), fold().Bounds)
	}
	// A panel tab chosen in the header takes ⌘W, and its close button closes it.
	n := len(a.Panel.Tabs)
	tt.ClickAt(ui.Point{X: tabs[1].X + 12, Y: tabs[1].Y + tabs[1].H/2})
	still(tt)
	if a.Panel.Active != a.Panel.Tabs[1] {
		t.Fatalf("the card's tab did not show: %v", a.Panel.Active)
	}
	tt.Key(ui.Cmd, ui.KeyW)
	still(tt)
	if len(a.Panel.Tabs) != n-1 {
		t.Errorf("⌘W after choosing a tab in the card left %d of %d tabs", len(a.Panel.Tabs), n)
	}
	// The toggle is the panel's close control.
	clickButton(t, tt, en("details"))
	still(tt)
	if _, visible := tt.AccessByRole(ui.RoleMenuButton, en("details")); a.PanelOpen || visible {
		t.Error("the fold toggle did not close the panel")
	}
	shot(t, tt, "en-conversation-panel-closed")

	// The host page: its summary column is closed until the toggle opens
	// it, then the metrics title appears in the right card.
	a.openHost("remote", false)
	a.Notify()
	still(tt)
	if _, shown := tt.Find(en("metrics_title")); shown || a.Metrics {
		t.Error("the host page opened with its summary column")
	}
	if a.DeviceManagementEnabled() {
		clickButton(t, tt, en("details"))
		still(tt)
		title, ok := tt.Find(en("metrics_title"))
		if !ok || !inPanelStrip(title, split) || title.X != split+1+14 {
			t.Errorf("the metrics' title is at %v, want in the right card at %v", title, split+1+14)
		}
		if f := fold(); f.Disabled {
			t.Errorf("the host page's toggle is %+v", f)
		}
		if headerLine(tt, split) >= 0 {
			t.Error("the host page's band has a divider at the split")
		}
	} else if !fold().Disabled {
		t.Error("the host page offers an absent metrics panel")
	}
	// A page without a right column: the toggle shows disabled.
	for _, page := range []Page{ActivityPage, SettingsPage, MarketPage} {
		a.Navigate(page)
		a.Notify()
		still(tt)
		if f := fold(); !f.Disabled || end(f.Bounds) != 1280-HeaderInsets(ui.TitleBar{}) {
			t.Errorf("page %q with nothing to show: the toggle is %+v", page, f)
		}
	}
	// Selecting a Market item opens its titled details card. The toggle
	// closes it and is disabled again.
	card := a.Settings.Packages[0].Name
	for _, info := range tt.AccessAll() {
		if b := info.Bounds; info.Role == ui.RoleButton && strings.Contains(info.Name, card) && b.Y >= HeaderHeight && b.W > 100 {
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			break
		}
	}
	still(tt)
	if a.Settings.Details == nil {
		t.Fatalf("the card opened no details: %q", tt.Texts())
	}
	title, ok := tt.Find(en("market_plugin_details"))
	if !ok || !inPanelStrip(title, split) || title.X != split+1+14 {
		t.Errorf("the details' title is at %v, want in the right card at %v", title, split+1+14)
	}
	if below(ui.RoleButton, en("close"), split) {
		t.Error("the details keep a close button")
	}
	if f := fold(); f.Disabled {
		t.Errorf("with details the toggle is %+v", f)
	}
	clickButton(t, tt, en("details"))
	still(tt)
	if f := fold(); a.Settings.Details != nil || !f.Disabled {
		t.Errorf("the toggle left details %v, itself %+v", a.Settings.Details, f)
	}
	// The media models' settings have no details: the toggle stays disabled.
	a.Settings.Open(settings.Media)
	a.Navigate(SettingsPage)
	a.Notify()
	still(tt)
	if f := fold(); !f.Disabled || end(f.Bounds) != 1280-HeaderInsets(ui.TitleBar{}) {
		t.Errorf("the media settings: the toggle is %+v", f)
	}
	// A tab opened from the panel's "+" is recorded as opened
	// (panel.State.TakeOpened), as one opened any other way.
	a.Navigate(ConversationPage)
	a.PanelOpen = true
	for _, tab := range slices.Clone(a.Panel.Tabs) {
		if tab.Kind == panel.Browser {
			a.Panel.Close(tab)
			a.Notify()
		}
	}
	a.Panel.Show(panel.Tab{Kind: panel.History})
	a.Notify()
	still(tt)
	a.Panel.TakeOpened()
	a.Notify()
	plus, ok = tt.AccessByRole(ui.RoleMenuButton, en("details"))
	if !ok || !inPanelBand(plus.Bounds, 1280-cardGap-a.PanelWidth) {
		t.Fatalf("no + in the panel: %+v", plus)
	}
	tt.ClickAt(ui.Point{X: plus.Bounds.X + plus.Bounds.W/2, Y: plus.Bounds.Y + plus.Bounds.H/2})
	still(tt)
	chosen := false
	for _, info := range tt.AccessAll() {
		if b := info.Bounds; info.Name == en(panel.ResourceOf(panel.Browser).Label) && b.W > 0 && (info.Role == ui.RoleMenuItem || info.Role == ui.RoleMenuItemCheckBox || info.Role == ui.RoleMenuItemRadio) {
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			chosen = true
			break
		}
	}
	still(tt)
	if got := a.Panel.TakeOpened(); !chosen || !slices.Equal(got, []panel.Kind{panel.Browser}) {
		t.Errorf("the band's + (item found %v) recorded %v as opened, want Browser", chosen, got)
	}
	headerFrames(t)
}

// headerFrames saves the header's states for review, in Chinese and dark.
func headerFrames(t *testing.T) {
	if os.Getenv("SAILRY_UI_SHOTS") == "" {
		return
	}
	a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	tt := uitest.New(a.View, 1280, 820, 1, "zh-CN", opaque)
	t.Cleanup(tt.Close)
	tt.SetDark(true)
	a.Mode = theme.System
	a.Notify()
	still(tt)
	shot(t, tt, "conversation-panel-closed")
	setRuns(a, false)
	a.Notify()
	still(tt)
	shot(t, tt, "conversation-panel-closed-idle")
	a.PanelOpen = true
	a.Notify()
	still(tt)
	shot(t, tt, "conversation-panel-launcher-idle")
	setRuns(a, true)
	a.Notify()
	tt.Key(ui.Cmd, ui.KeyP)
	still(tt)
	for _, k := range []panel.Kind{panel.History, panel.Browser, panel.Terminal} {
		a.Panel.Open(k)
		a.Notify()
	}
	still(tt)
	shot(t, tt, "conversation-panel-open")
	tt.SetTitleBar(ui.TitleBar{Height: 32, Right: 138})
	still(tt)
	shot(t, tt, "conversation-panel-open-right-inset")
	a.PanelOpen = false
	a.Notify()
	still(tt)
	shot(t, tt, "conversation-panel-closed-right-inset")
	tt.SetTitleBar(ui.TitleBar{})
	a.PanelOpen = true
	a.Navigate(MarketPage)
	a.Notify()
	still(tt)
	shot(t, tt, "market-nothing-selected")
	a.Settings.ShowDetails(settings.DetailPlugin, a.Settings.Packages[0].ID)
	a.Notify()
	still(tt)
	still(tt)
	shot(t, tt, "market-details")
	a.Navigate(SettingsPage)
	a.Settings.Section = settings.Plugins
	a.Settings.ShowDetails(settings.DetailPlugin, a.Settings.Packages[0].ID)
	a.Notify()
	still(tt)
	still(tt)
	shot(t, tt, "settings-plugins-details")
	a.Settings.Open(settings.Media)
	a.Notify()
	still(tt)
	shot(t, tt, "settings-media")
	a.openHost("remote", false)
	a.Metrics = true
	a.Notify()
	still(tt)
	shot(t, tt, "host-metrics")
	a.Navigate(ConversationPage)
	a.Notify()
	tt.Resize(RailWidth+NavWidth+MainMin+PanelMin-40, 820)
	still(tt)
	shot(t, tt, "narrow-window")
}

// Both panel toggles use the same Kit button, centered in the window header.
// The rail buttons are 36 square, 8 apart.
func testIconButtons(t *testing.T) {
	a, tt := newTester(t)
	toggle, _ := headerButton(tt, i18n.In("en", "sidebar_toggle"))
	details, _ := headerButton(tt, i18n.In("en", "details"))
	t.Logf("header buttons: toggle %v, details %v", toggle.Bounds, details.Bounds)
	for name, b := range map[string]ui.Rect{"toggle": toggle.Bounds, "details": details.Bounds} {
		wantY := float32((HeaderHeight - HeaderButton) / 2)
		if b.W != HeaderButton || b.H != HeaderButton || b.Y != wantY {
			t.Errorf("%s is %v, want %v square at y=%v", name, b, HeaderButton, wantY)
		}
	}
	if got := 1280 - (details.Bounds.X + details.Bounds.W); got != HeaderInsets(ui.TitleBar{}) {
		t.Errorf("details ends %v from the edge, want %v", got, HeaderInsets(ui.TitleBar{}))
	}
	// One hover fill: the same box, and so the same number of pixels, on
	// each, and nothing outside it.
	tt.MoveTo(ui.Point{X: 640, Y: 400})
	tt.Frame()
	rest := tt.Image()
	fills := map[string]int{}
	for name, b := range map[string]ui.Rect{"toggle": toggle.Bounds, "details": details.Bounds} {
		tt.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		tt.Frame()
		hovered := tt.Image()
		fills[name] = changed(rest, hovered, b)
		around := ui.Rect{X: b.X - 6, Y: b.Y - 6, W: b.W + 12, H: b.H + 12}
		if outside := changed(rest, hovered, around) - fills[name]; outside != 0 {
			t.Errorf("%s: its hover changes %d pixels outside its box", name, outside)
		}
		if name == "details" {
			snapshot(t, tt, "header-hover")
		}
	}
	t.Logf("hover fills: %v", fills)
	scale := rest.Bounds().Dx() / 1280
	full := HeaderButton * HeaderButton * scale * scale
	if fills["toggle"] < full/2 || fills["details"] < full/2 {
		t.Errorf("hover fills %v do not cover the %d pixel boxes", fills, full)
	}
	if d := fills["toggle"] - fills["details"]; d > full/10 || d < -full/10 {
		t.Errorf("hover fills differ: %v", fills)
	}
	tt.MoveTo(ui.Point{X: 640, Y: 400})
	// The host page's metrics toggle is the same button in the same place.
	a.openHost("remote", false)
	a.Notify()
	settle(tt)
	if metrics, ok := headerButton(tt, i18n.In("en", "details")); !ok || metrics.Bounds != details.Bounds {
		t.Errorf("the host page's toggle is %v, want %v", metrics.Bounds, details.Bounds)
	}
	a.Navigate(ConversationPage)
	a.Notify()
	settle(tt)
	// The rail: every button 36 square in one column, the pinned features
	// 8 apart from 8 under the band.
	var rail []ui.Rect
	for _, info := range tt.AccessAll() {
		if b := info.Bounds; info.Role == ui.RoleButton && b.X+b.W <= RailWidth && b.Y >= HeaderHeight {
			rail = append(rail, b)
		}
	}
	slices.SortFunc(rail, func(x, y ui.Rect) int { return int(x.Y - y.Y) })
	if len(rail) < 9 {
		t.Fatalf("the rail has %d buttons: %v", len(rail), rail)
	}
	for i, b := range rail {
		if b.W != RailButton || b.H != RailButton || b.X != (RailWidth-RailButton)/2 {
			t.Errorf("rail button %d is %v, want %v square in the middle of the rail", i, b, RailButton)
		}
	}
	for i := range 5 {
		if want := float32(HeaderHeight + 8 + i*(RailButton+ButtonGap)); rail[i].Y != want {
			t.Errorf("rail button %d is at %v, want %v", i, rail[i].Y, want)
		}
	}
	// Too narrow for the panel beside the conversation, the details toggle
	// cannot act: it is disabled, not a dimmed button that takes clicks.
	narrow := New(preview.Load())
	nt := uitest.New(narrow.View, RailWidth+NavWidth+MainMin+PanelMin-40, 820, 1, "en", opaque)
	t.Cleanup(nt.Close)
	nt.Frame()
	info, ok := headerButton(nt, i18n.In("en", "details"))
	snapshot(t, nt, "details-disabled")
	if !ok || !info.Disabled {
		t.Fatalf("the details toggle without room is %+v", info)
	}
	nt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	nt.Frame()
	if narrow.PanelOpen {
		t.Error("a disabled details toggle opened the panel")
	}
	narrow.NavOpen = false
	narrow.Notify()
	settle(nt)
	if info, _ := headerButton(nt, i18n.In("en", "details")); info.Disabled {
		t.Error("the details toggle stays disabled with room for the panel")
	}
	clickButton(t, nt, i18n.In("en", "details"))
	settle(nt)
	if !narrow.PanelOpen {
		t.Error("the details toggle did not open the panel")
	}
}

func TestConversationHeaderRetainsSearchPress(t *testing.T) {
	a, tt := newFastTester(t)
	a.Sidebar.Selected = themeChat
	a.Notify()
	settle(tt)
	label := i18n.In("en", "chat_search")
	button, ok := mainHeaderButton(tt, label)
	if !ok {
		t.Fatalf("missing header action %q", label)
	}
	point := button.Bounds.Center()
	tt.Press(point, 0)
	tt.Frame()
	for range 4 {
		a.Notify()
		tt.Frame()
	}
	tt.Release(point)
	tt.Frame()
	if !a.Messages.SearchOpenIn(themeChat) {
		t.Fatal("background publication interrupted header search")
	}
}
