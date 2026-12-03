package sidebar

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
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
