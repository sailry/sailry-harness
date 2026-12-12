package sidebar

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestProjectStatusAggregation(t *testing.T) {
	idle := &viewmodel.Conversation{ID: "idle", Status: viewmodel.Idle}
	unread := &viewmodel.Conversation{ID: "unread", Status: viewmodel.Unread}
	running := &viewmodel.Conversation{ID: "run", Status: viewmodel.Running}
	waiting := &viewmodel.Conversation{ID: "wait", Status: viewmodel.Waiting}
	archivedRun := &viewmodel.Conversation{ID: "arch", Status: viewmodel.Running, Archived: true}

	if got := projectStatus(&viewmodel.Project{Conversations: []*viewmodel.Conversation{idle, unread, archivedRun}}); got != viewmodel.Idle {
		t.Fatalf("idle/unread/archived project status = %v, want Idle", got)
	}
	if got := projectStatus(&viewmodel.Project{Conversations: []*viewmodel.Conversation{idle, running}}); got != viewmodel.Running {
		t.Fatalf("running project status = %v, want Running", got)
	}
	if got := projectStatus(&viewmodel.Project{Conversations: []*viewmodel.Conversation{running, waiting}}); got != viewmodel.Waiting {
		t.Fatalf("waiting+running project status = %v, want Waiting", got)
	}
}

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
	tt := ui.NewTester(func(c *ui.Context) { s.project(c, pr) }, 260, 200)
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
