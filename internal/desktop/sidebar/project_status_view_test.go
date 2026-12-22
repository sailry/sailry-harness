package sidebar

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestProjectRowShowsAggregateStatusDescription(t *testing.T) {
	pr := &viewmodel.Project{
		ID:   "aula",
		Host: "local",
		Name: "aula",
		Conversations: []*viewmodel.Conversation{
			{ID: "c1", Node: "local", Title: "Review aula", Status: viewmodel.Running},
		},
	}
	s := New(&viewmodel.Data{Workspace: &viewmodel.Workspace{}, Projects: []*viewmodel.Project{pr}}, "")
	tt := ui.NewTester(func() { c := ui.Current(); s.project(c, func() *viewmodel.Project { return pr }) }, 260, 200)
	tt.SetLocale("en")
	tt.Frame()

	var found bool
	for _, item := range tt.AccessAll() {
		if item.Name == "aula" {
			found = true
			want := i18n.In("en", "activity_running")
			if item.Description != want {
				t.Fatalf("project row description = %q, want %q", item.Description, want)
			}
		}
	}
	if !found {
		t.Fatal("project row not found in accessible tree")
	}
}

func TestSidebarStatusReplacesAge(t *testing.T) {
	cv := &viewmodel.Conversation{ID: "s", Title: "Review", Updated: preview.Now.Add(-2 * time.Hour)}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{{ID: "p", Name: "Project", Conversations: []*viewmodel.Conversation{cv}}}}, "s")
	tt := selectionTester(s)
	for _, two := range []bool{false, true} {
		s.TwoLine = two
		s.Refresh()
		tt.Frame()
		row, ok := tt.AccessByRole(ui.RoleButton, cv.Title)
		if !ok {
			t.Fatal("missing session")
		}
		for _, item := range []struct {
			status viewmodel.Status
			key    string
		}{
			{viewmodel.Running, "activity_running"}, {viewmodel.Waiting, "activity_waiting"}, {viewmodel.Unread, "notification_unread"}, {viewmodel.Idle, ""},
		} {
			cv.Status = item.status
			s.Refresh()
			tt.Frame()
			want := "2h"
			if item.key != "" {
				want = i18n.In("en", item.key)
				if tt.HasText("2h") {
					t.Fatalf("%s still shows age", want)
				}
			}
			indicator, ok := tt.Find(want)
			if !ok || indicator.X < row.Bounds.X+row.Bounds.W-40 || indicator.X+indicator.W > row.Bounds.X+row.Bounds.W || indicator.Y < row.Bounds.Y || indicator.Y+indicator.H > row.Bounds.Y+row.Bounds.H {
				t.Fatalf("two lines=%v: %q not at end of %v: %v (found %v)", two, want, row.Bounds, indicator, ok)
			}
		}
	}
}

func TestProjectUnreadSurvivesFocusUntilOpened(t *testing.T) {
	first := &viewmodel.Conversation{ID: "a", Title: "Current session", Status: viewmodel.Running}
	other := &viewmodel.Conversation{ID: "b", Title: "Other session", Status: viewmodel.Unread}
	project := &viewmodel.Project{ID: "proj", Name: "Fixture Project", Conversations: []*viewmodel.Conversation{first, other}}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{project}}, first.ID)
	var reads []string
	s.Actions = &Actions{Read: func(cv *viewmodel.Conversation, read bool) {
		if !read {
			t.Fatal("opening marked the session unread")
		}
		reads = append(reads, cv.ID)
		cv.Status = viewmodel.Idle
	}}
	tt := selectionTester(s)
	first.Status = viewmodel.Unread
	s.SelectOn(first.Node, first.ID)
	s.Refresh()
	tt.Frame()
	if unreadTone(first.Status) != kit.Positive || unreadTone(viewmodel.FailedUnread) == kit.Positive {
		t.Fatal("wrong completion tone")
	}
	clickSelectionRow(t, tt, project.Name, 0)
	tt.MoveTo(ui.Point{X: 350, Y: 790})
	tt.Frame()
	found := false
	for _, item := range tt.AccessAll() {
		if item.Name == project.Name && item.Description == i18n.In("en", "notification_unread") {
			found = true
		}
	}
	if !found || tt.HasText(first.Title) {
		t.Fatal("collapsed project lost its unread status")
	}
	clickSelectionRow(t, tt, project.Name, 0)
	clickSelectionRow(t, tt, other.Title, ui.Cmd)
	if len(reads) != 0 {
		t.Fatalf("passive selection consumed attention: %v", reads)
	}
	clickSelectionRow(t, tt, first.Title, 0)
	if len(reads) != 1 || reads[0] != first.ID || projectStatus(project) != viewmodel.Unread {
		t.Fatal("opening current session cleared another result")
	}
	clickSelectionRow(t, tt, other.Title, 0)
	if len(reads) != 2 || reads[1] != other.ID || projectStatus(project) != viewmodel.Idle {
		t.Fatal("last opened result left a project badge")
	}
}
