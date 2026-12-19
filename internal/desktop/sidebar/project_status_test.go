package sidebar

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestProjectStatusAggregation(t *testing.T) {
	idle := &viewmodel.Conversation{ID: "idle", Status: viewmodel.Idle}
	unread := &viewmodel.Conversation{ID: "unread", Status: viewmodel.Unread}
	running := &viewmodel.Conversation{ID: "run", Status: viewmodel.Running}
	waiting := &viewmodel.Conversation{ID: "wait", Status: viewmodel.Waiting}
	archivedRun := &viewmodel.Conversation{ID: "arch", Status: viewmodel.Running, Archived: true}

	if got := projectStatus(&viewmodel.Project{Conversations: []*viewmodel.Conversation{idle, unread, archivedRun}}); got != viewmodel.Unread {
		t.Fatalf("idle/unread/archived project status = %v, want Unread", got)
	}
	if got := projectStatus(&viewmodel.Project{Conversations: []*viewmodel.Conversation{idle, running}}); got != viewmodel.Running {
		t.Fatalf("running project status = %v, want Running", got)
	}
	if got := projectStatus(&viewmodel.Project{Conversations: []*viewmodel.Conversation{running, waiting}}); got != viewmodel.Waiting {
		t.Fatalf("waiting+running project status = %v, want Waiting", got)
	}
}
