package sidebar

import (
	"fmt"
	"slices"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestSidebarSelectionGestures(t *testing.T) {
	for _, archived := range []bool{false, true} {
		t.Run(fmt.Sprintf("archived=%t", archived), func(t *testing.T) {
			local := &viewmodel.Conversation{ID: "shared", Node: "local", Title: "Local session", Archived: archived}
			remote := &viewmodel.Conversation{ID: "shared", Node: "remote", Title: "Remote session", Archived: archived}
			other := &viewmodel.Conversation{ID: "other", Node: "local", Title: "Other session", Archived: archived}
			s := New(&viewmodel.Data{Projects: []*viewmodel.Project{
				{ID: "proj", Name: "Project", Conversations: []*viewmodel.Conversation{local, remote, other}},
			}}, "")
			s.Archived = archived
			*s.Sort = int(SortCreated)
			tt := selectionTester(s)
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)

			clickSelectionRow(t, tt, local.Title, 0)
			if s.Current() != local || !s.TakeShown() {
				t.Fatal("plain click did not open the local session")
			}
			clickSelectionRow(t, tt, remote.Title, ui.Cmd)
			assertSelectedRows(t, tt, local.Title, remote.Title)
			clickSelectionRow(t, tt, remote.Title, ui.Ctrl)
			assertSelectedRows(t, tt, local.Title)
			clickSelectionRow(t, tt, remote.Title, ui.Ctrl)
			assertSelectedRows(t, tt, local.Title, remote.Title)
			if !slices.Equal(s.menuTargets(remote), []*viewmodel.Conversation{local, remote}) {
				t.Fatal("selection did not retain both hosts' sessions with the shared ID")
			}

			batchAction, singleAction := "workspace_archive", "workspace_rename"
			if archived {
				batchAction, singleAction = "backup_unarchive", "content_copy"
			}
			if err := tt.RightClick(remote.Title); err != nil {
				t.Fatal(err)
			}
			if items := tt.Menu(); !slices.Contains(items, i18n.In("en", batchAction)) || slices.Contains(items, i18n.In("en", singleAction)) {
				t.Fatalf("right click on the selection opened the wrong menu: %v", items)
			}
			assertSelectedRows(t, tt, local.Title, remote.Title)
			tt.CloseMenu()
			if err := tt.RightClick(other.Title); err != nil {
				t.Fatal(err)
			}
			if items := tt.Menu(); !slices.Contains(items, i18n.In("en", singleAction)) {
				t.Fatalf("right click on an unselected row did not show its single-session menu: %v", items)
			}
			assertSelectedRows(t, tt, other.Title)
			tt.CloseMenu()
			clickSelectionRow(t, tt, local.Title, ui.Shift)
			assertSelectedRows(t, tt, local.Title, remote.Title, other.Title)
			if s.Current() != local || s.TakeShown() {
				t.Fatal("a selection gesture opened another session")
			}
			clickSelectionRow(t, tt, remote.Title, 0)
			assertSelectedRows(t, tt, remote.Title)
			if s.Current() != remote || !s.TakeShown() {
				t.Fatal("plain click did not open the remote session")
			}
		})
	}
}

func TestSidebarSelectionFollowsVisibleOrder(t *testing.T) {
	project := &viewmodel.Project{ID: "visible", Name: "Zen project"}
	for _, title := range []string{"Echo", "Delta", "Charlie", "Alpha", "Foxtrot", "Bravo"} {
		project.Conversations = append(project.Conversations, &viewmodel.Conversation{ID: title, Title: title})
	}
	end := &viewmodel.Conversation{ID: "bottom", Title: "Bottom session"}
	old := &viewmodel.Conversation{ID: "archived", Title: "Archived session", Archived: true}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{
		project,
		{ID: "hidden", Name: "Hidden project", Conversations: []*viewmodel.Conversation{{ID: "hidden", Title: "Hidden session"}}},
		{ID: "end", Name: "ZZ Last project", Conversations: []*viewmodel.Conversation{end, old}},
	}}, "")
	*s.Sort = int(SortName)
	s.SetCollapsed([]string{"hidden"})
	tt := selectionTester(s)
	clickSelectionRow(t, tt, "Alpha", 0)
	clickSelectionRow(t, tt, end.Title, ui.Shift)
	assertSelectedRows(t, tt, "Alpha", "Bravo", "Charlie", "Delta", "Echo", end.Title)
	if targets := s.menuTargets(end); len(targets) != Initial+1 {
		t.Fatalf("context menu has %d targets from the collapsed and limited order", len(targets))
	}
	clickSelectionRow(t, tt, i18n.In("en", "sidebar_sessions_more"), 0)
	clickSelectionRow(t, tt, end.Title, ui.Shift)
	assertSelectedRows(t, tt, "Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", end.Title)

	s.Archived = true
	s.Refresh()
	tt.Frame()
	if targets := s.menuTargets(old); !slices.Equal(targets, []*viewmodel.Conversation{old}) {
		t.Fatalf("archived view retained active targets: %v", targets)
	}
	s.Archived = false
	s.Refresh()
	tt.Frame()
	assertSelectedRows(t, tt, "Alpha")
}

func TestSidebarSelectionKeepsPinnedPositions(t *testing.T) {
	pin := &viewmodel.Conversation{ID: "pin", Node: "local", Title: "Pinned session", Pinned: true}
	chat := &viewmodel.Conversation{ID: "chat", Title: "Unassigned session"}
	before := &viewmodel.Conversation{ID: "before", Title: "Before pinned"}
	after := &viewmodel.Conversation{ID: "after", Title: "After pinned"}
	s := New(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{chat}, Projects: []*viewmodel.Project{
		{ID: "project", Name: "Project", Conversations: []*viewmodel.Conversation{before, pin, after}},
	}}, "")
	*s.Sort = int(SortCreated)
	tt := selectionTester(s)
	var copies []ui.Rect
	for _, row := range tt.AccessAll() {
		if row.Role == ui.RoleButton && row.Name == pin.Title {
			copies = append(copies, row.Bounds)
		}
	}
	if len(copies) != 2 {
		t.Fatalf("got %d pinned rows, want 2", len(copies))
	}
	pinned, original := copies[0], copies[1]
	tt.RightClickAt(ui.Point{X: original.X + 40, Y: original.Y + original.H/2})
	assertSelectedRows(t, tt, pin.Title, pin.Title)
	tt.CloseMenu()
	clickSelectionRow(t, tt, after.Title, ui.Shift)
	assertSelectedRows(t, tt, pin.Title, pin.Title, after.Title)
	if targets := s.menuTargets(pin); !slices.Equal(targets, []*viewmodel.Conversation{pin, after}) {
		t.Fatalf("right click on a pinned copy got wrong targets: %v", targets)
	}

	// The copies can be distinct endpoints without duplicating menu targets.
	tt.ClickAt(ui.Point{X: pinned.X + 40, Y: pinned.Y + pinned.H/2})
	at := ui.Point{X: original.X + 40, Y: original.Y + original.H/2}
	tt.Press(at, ui.Shift)
	tt.Release(at)
	assertSelectedRows(t, tt, pin.Title, before.Title, pin.Title)
	if targets := s.menuTargets(pin); !slices.Equal(targets, []*viewmodel.Conversation{pin, before}) {
		t.Fatalf("range between pinned copies got wrong targets: %v", targets)
	}
}

func selectionTester(s *State) *ui.Tester {
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Width(st.Fill), st.Height(st.Fill)).Children(func() { View(c, s) })
	}, 360, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	tt.SetLocale("en")
	tt.Frame()
	return tt
}

func clickSelectionRow(t *testing.T, tt *ui.Tester, label string, mods ui.Modifiers) {
	t.Helper()
	tt.Advance(time.Second)
	row, ok := tt.AccessNamed(label)
	if !ok || row.Disabled || row.Offscreen {
		t.Fatalf("missing visible enabled row %q: %+v", label, row)
	}
	p := row.Bounds.Center()
	tt.MoveTo(p)
	tt.Press(p, mods)
	tt.Release(p)
	tt.Frame()
}

func assertSelectedRows(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	var got []string
	for _, row := range tt.AccessAll() {
		if row.Role == ui.RoleButton && row.Selected {
			got = append(got, row.Name)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("selected rows %q, want %q", got, want)
	}
}

func TestPressSurvivesSidebarSnapshotReplacement(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		t.Run(fmt.Sprintf("pinned=%t", pinned), func(t *testing.T) {
			snapshot := func() *viewmodel.Data {
				cv := &viewmodel.Conversation{Node: "local", ID: "s", Title: "Review", Pinned: pinned, Status: viewmodel.Unread}
				return &viewmodel.Data{Projects: []*viewmodel.Project{{Host: "local", ID: "p", Name: "Project", Conversations: []*viewmodel.Conversation{cv}}}}
			}
			s := New(snapshot(), "")
			var read *viewmodel.Conversation
			s.Actions = &Actions{Read: func(cv *viewmodel.Conversation, _ bool) { read = cv }}
			if pinned {
				s.SetCollapsed([]string{"project/p"})
			}
			tt := selectionTester(s)
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)
			row, ok := tt.AccessByRole(ui.RoleButton, "Review")
			if !ok {
				t.Fatal("missing session")
			}
			point := row.Bounds.Center()
			tt.Press(point, 0)
			for range 5 {
				s.Data = snapshot()
				s.Refresh()
				tt.Frame()
			}
			tt.Release(point)
			latest := s.Data.Projects[0].Conversations[0]
			if read != latest {
				t.Fatalf("acknowledged %p, want current row %p", read, latest)
			}
			latest.Title = "Revised"
			s.Refresh()
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleButton, "Revised"); !ok {
				t.Fatal("stale title")
			}
		})
	}
}

func TestSidebarHeaderAndHostKeepPressedTargets(t *testing.T) {
	s := New(&viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: "n", Name: "Workstation"}}}}, "")
	cpu := float64(20)
	s.Metrics = &Metrics{CPU: &cpu}
	var host string
	s.Actions = &Actions{OpenHost: func(id string) { host = id }, NewDraft: func(*viewmodel.Project) {}}
	tt := selectionTester(s)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	for _, label := range []string{i18n.In("en", "conversation"), "Workstation"} {
		row, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		pt := row.Bounds.Center()
		tt.Press(pt, 0)
		cpu++
		s.Refresh()
		tt.Frame()
		tt.Release(pt)
	}
	if !tt.HasText("22%") {
		t.Fatal("metrics did not update")
	}
	if !s.asked || host != "n" {
		t.Fatalf("new chat %t, host %q", s.asked, host)
	}
}
