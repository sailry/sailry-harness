package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCreativeDestinationControlScope(t *testing.T) {
	data := &viewmodel.Data{Workspace: &viewmodel.Workspace{}}
	r := &Runtime{App: shell.NewLiveWithAssembly(data, shell.Assembly{})}
	project, worktree := protocol.NewProjectID(), protocol.NewWorktreeID()
	s := protocol.Session{ID: protocol.NewSessionID(), Project: &project, Worktree: worktree}
	w := protocol.Worktree{ID: worktree, Project: &project, Main: true}
	if r.outputDestinationControl(s, w) != nil {
		t.Fatal("destination control without the native page")
	}
	r.App = shell.NewLiveWithAssembly(data, shell.Assembly{WorkspacePages: []shell.NativePage{{
		Page: "page:creative-space", Feature: shell.Feature{ID: "page:creative-space", Icon: icons.Grid, Label: "creative_destination"},
		Render:            func(*ui.Context, *shell.App) {},
		OutputDestination: func(*ui.Context, shell.OutputContext) {},
	}}})
	if r.outputDestinationControl(s, w) == nil {
		t.Fatal("missing destination control for project conversation")
	}
	other := protocol.NewProjectID()
	for _, session := range []protocol.Session{
		{Project: &project, Worktree: worktree},
		{ID: s.ID, Worktree: worktree},
		{ID: s.ID, Project: &other, Worktree: worktree},
		{ID: s.ID, Project: &project, Worktree: worktree, Archived: true},
		{ID: s.ID, Project: &project, Worktree: protocol.NewWorktreeID()},
	} {
		if r.outputDestinationControl(session, w) != nil {
			t.Fatal("matched an invalid conversation scope")
		}
	}
	w.Main = false
	if r.outputDestinationControl(s, w) != nil {
		t.Fatal("accepted non-project checkout")
	}
}
