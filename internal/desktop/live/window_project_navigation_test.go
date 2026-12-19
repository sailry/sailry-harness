package live

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWindowProjectNavigationSharesSidebar(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id := protocol.ProjectID{3}
		snapshot := protocol.DefaultSnapshot()
		snapshot.Node = protocol.NodeID{7}
		snapshot.Projects = []protocol.Project{{ID: id, Name: "Atlas", Path: "/fixture/atlas", Appearance: protocol.DefaultProjectsAppearance()}}
		source := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot, updates: make(chan protocol.Update)}}
		r, services, _ := newWindowServicesFixture(t, source, nil)
		// An empty project has no disclosure. Exercise sharing with a visible child.
		pr := r.App.Sidebar.Data.Projects[0]
		pr.Conversations = []*viewmodel.Conversation{{Node: pr.Host, ID: "session", Title: "Conversation in Atlas"}}
		selected, activated := false, 0
		setNative, nativeView := windowFixtureBranch()
		setFiltered, filteredView := windowFixtureBranch()
		setSelected, selectedView := windowFixtureBranch()
		tt := mountFixtureWindow(t, func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			fixtureSidebar(c, false, func() {
				nativeView(func(native bool) {
					if native {
						sidebar.View(c, r.App.Sidebar)
						return
					}
					kit.SidebarGroup{Key: "projects", Title: "Workbench projects"}.Draw(c, func() {
						filteredView(func(filtered bool) {
							if filtered {
								return
							}
							selectedView(func(active bool) {
								if !services.ProjectActions.DrawRow(c, id, active, func() { selected = true; setSelected(true); activated++ }, func() {
									if active {
										kit.SidebarEntry(c, "doc", "Studio document", true, true, func() {})
									}
								}) {
									t.Fatal("project absent from local UI projection")
								}
							})
						})
					})
				})
			})
		}, 320, 800, "en", ui.TesterOptions{})
		settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
		settle()
		row := func(name string) ui.AccessInfo {
			t.Helper()
			a, ok := windowAccess(tt, name)
			if !ok {
				t.Fatalf("missing %s in %v", name, tt.Texts())
			}
			return a
		}
		click := func(name string) {
			t.Helper()
			a := row(name)
			clickWindowControl(tt, a)
			settle()
		}
		menu := func(name string) []string {
			a := row(name)
			rightClickInSidebar(tt, a.Bounds.X+16, a.Bounds.Y+a.Bounds.H/2)
			return slices.Clone(tt.Menu())
		}
		// The first project follows the 32 DIP header and 2 DIP group inset.
		if bounds := row("Atlas").Bounds; bounds.Y != 32+2 || bounds.H != kit.SidebarParentHeight {
			t.Fatalf("project bounds after the group header: %+v", bounds)
		}
		click("Atlas")
		// MyGo exposes AccessSelected on a disclosure/button through Checked.
		project, child := row("Atlas"), row("Studio document")
		if activated != 1 || !selected || !(project.Checked || project.Selected) || !(child.Checked || child.Selected) || !project.Expanded {
			t.Fatalf("activation count %d, project %+v, children %v", activated, row("Atlas"), tt.Texts())
		}
		click("Atlas")
		if project := row("Atlas"); project.Expanded || project.Bounds.H != kit.SidebarParentHeight || tt.HasText("Studio document") || !slices.Equal(r.App.Prefs().Collapsed, []string{id.String()}) {
			t.Fatal("collapse did not reach native preferences")
		}
		setFiltered(true)
		settle()
		if tt.HasText("Atlas") {
			t.Fatal("filter retained hidden project")
		}
		setFiltered(false)
		settle()
		studioMenu := menu("Atlas")
		if len(studioMenu) < 4 {
			t.Fatalf("missing project actions %v", studioMenu)
		}
		setNative(true)
		settle()
		if row("Atlas").Expanded {
			t.Fatal("conversation sidebar lost the workbench collapse")
		}
		if got := menu("Atlas"); !slices.Equal(got, studioMenu) {
			t.Fatalf("native menu %v workbench %v", got, studioMenu)
		}
		click("Atlas")
		setNative(false)
		settle()
		if !tt.HasText("Studio document") || !row("Atlas").Expanded || activated != 1 {
			t.Fatal("conversation disclosure did not reopen workbench children")
		}
		click("Workbench projects")
		if tt.HasText("Atlas") {
			t.Fatal("group disclosure did not hide project")
		}
	})
}
