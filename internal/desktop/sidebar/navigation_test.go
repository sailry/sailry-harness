package sidebar

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestShellRefreshAndSidebarNotification(t *testing.T) {
	first := &viewmodel.Conversation{ID: "one", Title: "First session"}
	other := &viewmodel.Conversation{ID: "two", Title: "Second session"}
	project := &viewmodel.Project{ID: "project", Name: "Example", Conversations: []*viewmodel.Conversation{first, other}}
	s := New(&viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: "local", Local: true, Name: "Device"}}}, Projects: []*viewmodel.Project{project}}, first.ID)
	changes, mounts := 0, 0
	name := i18n.In("en", "project_name")
	s.Changed = func() { changes++; s.Refresh() }
	tt := ui.NewTesterWith(func() {
		mounts++
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		i18n.Bind(c, nil)
		ui.Column().Style(st.Width(360), st.Height(st.Fill)).Children(func() { Navigation(c, s) })
		Dialogs(c, s)
		s.Picker.View(c)
	}, 900, 750, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	row, ok := tt.AccessByRole(ui.RoleButton, other.Title)
	if !ok {
		t.Fatal("missing second session")
	}
	tt.MoveTo(row.Bounds.Center())
	tt.Frame()
	if _, show := tt.Find(i18n.In("en", "workspace_pin")); !show {
		t.Fatal("missing hover action")
	}
	clickSelectionRow(t, tt, other.Title, 0)
	if changes != 1 || s.Current() != other || !s.TakeShown() {
		t.Fatalf("selection: changes=%d current=%v", changes, s.Current())
	}
	first.Title = "External title"
	s.SelectOn("", first.ID)
	s.Refresh()
	tt.Frame()
	assertSelectedRows(t, tt, first.Title)
	s.OpenEditor(nil)
	tt.Frame()
	input, ok := tt.AccessByRole(ui.RoleTextField, name)
	if !ok {
		t.Fatalf("missing editor name: %+v", tt.AccessAll())
	}
	tt.ClickAt(input.Bounds.Center())
	tt.Type("Custom")
	s.Refresh()
	tt.Frame()
	if !tt.Focused(name) || s.Draft().Name != "Custom" || changes != 1 || mounts != 1 {
		t.Fatalf("refresh: mounts=%d changes=%d focus=%t draft=%+v", mounts, changes, tt.Focused(name), s.Draft())
	}
}

func TestPinnedRowFollowsProjectRename(t *testing.T) {
	pin := &viewmodel.Conversation{ID: "pin", Title: "Pinned session", Pinned: true}
	pr := &viewmodel.Project{ID: "p", Name: "Old repo", Conversations: []*viewmodel.Conversation{pin}}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{pr}}, "")
	tt := selectionTester(s)
	defer tt.Close()
	check := func() {
		t.Helper()
		row, ok := tt.AccessByRole(ui.RoleButton, pin.Title)
		label, found := tt.Find(pr.Name)
		if !ok || !found || !row.Bounds.Contains(label.Center()) {
			t.Fatalf("pinned row %v missing project %q at %v: %q", row.Bounds, pr.Name, label, tt.Texts())
		}
	}
	check()
	pr.Name = "New repo"
	s.Refresh()
	tt.Frame()
	check()
	if tt.HasExactText("Old repo") {
		t.Fatal("retained pin still shows the previous project name")
	}
}

func TestSessionRenameSurvivesShellRefresh(t *testing.T) {
	cv := &viewmodel.Conversation{ID: "a", Title: "Current title"}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{{ID: "p", Name: "Project", Conversations: []*viewmodel.Conversation{cv}}}}, "")
	s.ProjectRowBadge = func(*ui.Context, *viewmodel.Project) string { return "External badge" }
	s.Changed = s.Refresh
	tt := selectionTester(s)
	defer tt.Close()
	row, ok := tt.AccessByRole(ui.RoleButton, cv.Title)
	if !ok {
		t.Fatal("no session row")
	}
	point := row.Bounds.Center()
	tt.ClickAt(point)
	tt.ClickCount(point, 2)
	tt.Frame()
	rename := i18n.In("en", "workspace_rename")
	if !tt.Focused(rename) {
		t.Fatalf("double click did not begin inline rename: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("New title")
	s.Refresh()
	tt.Frame()
	if !tt.Focused(rename) || cv.Title != "Current title" {
		t.Fatal("refresh committed or lost the inline rename")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if cv.Title != "New title" || !tt.HasText(cv.Title) {
		t.Fatalf("rename failed: %q, %v", cv.Title, tt.Texts())
	}
}
