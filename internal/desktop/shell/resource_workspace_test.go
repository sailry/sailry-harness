package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestResourceWorkspaceDetails(t *testing.T) {
	a, tester := newTester(t)
	a.PanelWidth, a.PanelOpen = 520, false
	details := i18n.In("en", "details")
	pages := []struct {
		page  Page
		key   string
		row   string
		role  ui.AccessRole
		width float32
	}{
		{FilesPage, "page:files", "Open fixture go.mod", ui.RoleButton, 380},
		{GitPage, "page:git", "README.md", ui.RoleTreeItem, 420},
	}
	row := func(role ui.AccessRole, name string) ui.AccessInfo {
		t.Helper()
		var result ui.AccessInfo
		count := 0
		for _, entry := range tester.AccessAll() {
			if entry.Role == role && entry.Name == name {
				result = entry
				count++
			}
		}
		if count != 1 {
			t.Fatalf("%q appeared in %d resource lists, want one", name, count)
		}
		return result
	}
	for _, page := range pages {
		a.Navigate(page.page)
		a.Notify()
		tester.Frame()
		state := a.pluginWorkspacePrefs()
		if state.Width != 320 || state.Folded || a.pluginWorkspace != page.key {
			t.Fatalf("page %v initial details: %+v (%q)", page.page, state, a.pluginWorkspace)
		}
		if toggle, ok := headerButton(tester, details); !ok || toggle.Disabled {
			t.Fatalf("page %v has no active Shell details toggle: %+v", page.page, toggle)
		}
		if bounds := row(page.role, page.row).Bounds; bounds.X < 1280-cardGap-state.Width+1 || bounds.X+bounds.W > 1280-cardGap-1 {
			t.Fatalf("page %v list is outside the Shell column: %+v", page.page, bounds)
		}
		entry := row(page.role, page.row).Bounds
		tester.ClickAt(ui.Point{X: entry.X + entry.W/2, Y: entry.Y + entry.H/2})
		still(tester)
		project := a.project()
		if page.page == FilesPage && project.Files.File() != "sailry-go/go.mod" || page.page == GitPage && project.Git.Change() != page.row {
			t.Fatalf("page %v did not open the selected document", page.page)
		}
		label := "go.mod"
		if page.page == GitPage {
			label = page.row
		}
		if tab := row(ui.RoleButton, label); tab.Bounds.Y+tab.Bounds.H > HeaderHeight || !tab.Selected {
			t.Fatalf("page %v document tab %q was not active in the Shell header", page.page, label)
		}
		clickButton(t, tester, details)
		settle(tester)
		if !state.Folded {
			t.Fatalf("page %v details did not fold", page.page)
		}
		if _, exists := tester.AccessByRole(page.role, page.row); exists {
			t.Fatalf("page %v kept a resource list inside its main content", page.page)
		}
		tester.Key(ui.Cmd, ui.KeyD)
		settle(tester)
		if state.Folded {
			t.Fatalf("page %v shortcut did not reveal its details", page.page)
		}
		row(page.role, page.row)
		edge := float32(1280-cardGap-cardGap/2) - state.Width
		delta := state.Width - page.width
		tester.Press(ui.Point{X: edge, Y: 200}, 0)
		tester.MoveTo(ui.Point{X: edge + delta, Y: 200})
		tester.Release(ui.Point{X: edge + delta, Y: 200})
		still(tester)
		if state.Width != page.width {
			t.Fatalf("page %v Shell resize saved %v, want %v", page.page, state.Width, page.width)
		}
		if bounds := row(page.role, page.row).Bounds; bounds.X < 1280-cardGap-page.width+1 || bounds.X+bounds.W > 1280-cardGap-1 {
			t.Fatalf("page %v list did not follow the resized column: %+v", page.page, bounds)
		}
		entry = row(page.role, page.row).Bounds
		tester.ClickAt(ui.Point{X: entry.X + entry.W/2, Y: entry.Y + entry.H/2})
		tester.Frame()
		a.Do("close")
		still(tester)
		if !state.Folded || a.Page != page.page {
			t.Fatalf("page %v native Close Tab did not fold only its details", page.page)
		}
		a.RevealDetails()
		a.Notify()
		still(tester)
		clickButton(t, tester, label)
		tester.Key(ui.Cmd, ui.KeyW)
		still(tester)
		if _, open := headerButton(tester, label); open || a.Page != page.page || state.Folded {
			t.Fatalf("closing %q from the tab strip changed page %v or its details", label, page.page)
		}
	}
	for _, page := range pages {
		a.Navigate(page.page)
		a.Notify()
		still(tester)
		if state := a.pluginWorkspacePrefs(); state.Width != page.width || state.Folded {
			t.Fatalf("page %v lost its independent details choice: %+v", page.page, state)
		}
	}
	a.Navigate(FilesPage)
	a.Notify()
	still(tester)
	clickButton(t, tester, details)
	settle(tester)
	a.Navigate(GitPage)
	a.Notify()
	tester.Frame()
	row(ui.RoleTreeItem, "README.md")
	a.Navigate(FilesPage)
	a.Notify()
	tester.Frame()
	if !a.pluginWorkspacePrefs().Folded {
		t.Fatal("switching pages lost the Files fold choice")
	}
	if _, exists := tester.AccessByRole(ui.RoleButton, "Open fixture go.mod"); exists {
		t.Fatal("the first frame of the folded Files page retained another page's details")
	}
	a.RevealDetails()
	a.Notify()
	still(tester)
	row(ui.RoleButton, "Open fixture go.mod")
	tester.Resize(620, 820)
	still(tester)
	if _, exists := tester.AccessByRole(ui.RoleButton, "Open fixture go.mod"); exists || a.pluginWorkspacePrefs().Folded {
		t.Fatal("a narrow window retained a nested list or changed its saved fold choice")
	}
	tester.Resize(1280, 820)
	still(tester)
	row(ui.RoleButton, "Open fixture go.mod")
	a.Navigate(ConversationPage)
	a.Notify()
	still(tester)
	if a.PanelWidth != 520 || a.PanelOpen {
		t.Fatal("resource details changed the conversation panel's width or visibility")
	}
	dir := t.TempDir()
	if err := SavePrefs(dir, a.Prefs()); err != nil {
		t.Fatal(err)
	}
	restored := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	restored.SetPrefs(LoadPrefs(dir))
	for _, page := range pages {
		restored.SetPluginWorkspace(page.key, 0, 260, 320)
		if state := restored.pluginWorkspacePrefs(); state.Width != page.width || state.Folded {
			t.Fatalf("page %v preferences did not survive relaunch: %+v", page.page, state)
		}
	}
}

func TestDocumentTabsSurviveWindowNotifications(t *testing.T) {
	for _, page := range []Page{FilesPage, GitPage} {
		t.Run(string(page), func(t *testing.T) {
			a, tt := newFastTester(t)
			defer checkShellSignals(t, tt)
			a.Navigate(page)
			a.Notify()
			still(tt)
			trigger, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.In("en", "projects"))
			if !ok {
				t.Fatalf("missing project switcher: %v", tt.Texts())
			}
			point := trigger.Bounds.Center()
			tt.ClickAt(point)
			still(tt)
			follow := i18n.In("en", "resource_follow_conversation")
			if !tt.HasText(follow) {
				t.Fatal("project selection did not open")
			}
			before := a.workspaceTabsPane
			for range 3 {
				a.Notify()
				tt.Frame()
			}
			if a.workspaceTabsPane != before {
				t.Error("window updates replaced the document strip")
			}
			still(tt)
			if !tt.HasText(follow) {
				t.Fatalf("window updates interrupted project selection: %v", tt.Texts())
			}
			added := &preview.Project{ID: "fresh", Host: "build-host", Name: "New workspace"}
			a.Data.Projects = append([]*preview.Project{added}, a.Data.Projects...)
			a.Notify()
			still(tt)
			if !tt.HasText(added.Name) {
				t.Fatalf("the open menu missed a new workspace: %v", tt.Texts())
			}
			clickItem(t, tt, added.Name)
			if got := a.ResourceTarget(); got.Project != added.ID || got.Node != added.Host {
				t.Fatalf("wrong workspace after menu reorder: %+v", got)
			}
		})
	}
}
