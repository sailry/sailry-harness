package node

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type projectOutputFixture struct {
	serviceTestModule
	events []moduleapi.ProjectOutputEvent
}

func (m *projectOutputFixture) OnProjectOutput(_ context.Context, _ moduleapi.Host, event moduleapi.ProjectOutputEvent) {
	m.events = append(m.events, event)
}

func TestProjectOutputFromNewDeliveriesOnly(t *testing.T) {
	observer := &projectOutputFixture{serviceTestModule: "output-test"}
	n := &Node{}
	n.modules.Modules = append(n.modules.Modules, observer)
	project, worktree := protocol.NewProjectID(), protocol.NewWorktreeID()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inv := &store.AgentInvocation{
		Worktree: protocol.Worktree{Project: &project, ID: worktree, Main: true, Path: root},
		Session:  protocol.Session{ID: protocol.NewSessionID(), Project: &project, Worktree: worktree},
	}
	if err := os.WriteFile(filepath.Join(inv.Worktree.Path, "out.pdf"), []byte("out"), 0600); err != nil {
		t.Fatal(err)
	}
	tools, err := n.presentTools(inv)
	if err != nil || len(tools) != 1 {
		t.Fatalf("present: %v, %d tools", err, len(tools))
	}
	call := func(paths string) {
		tools[0].Execute(t.Context(), canonical.ToolRequest{Arguments: []byte(`{"paths":` + paths + `}`)})
	}
	call(`["missing.pdf"]`)
	call(`["../out.pdf"]`)
	inv.Worktree.Main = false
	call(`["out.pdf"]`)
	inv.Worktree.Main = true
	other := protocol.NewProjectID()
	inv.Session.Project = &other
	call(`["out.pdf"]`)
	inv.Session.Project = &project
	if len(observer.events) != 0 {
		t.Fatal("invalid or unrelated file was published")
	}
	entity := protocol.ConversationReferenceTargetEntityPayload{Project: project.String(), Type: "creative_node", ID: "board/item", Summary: "display text only"}
	foreign := entity
	foreign.Project = other.String()
	inv.Message.References = []protocol.ConversationReference{
		{Target: protocol.ConversationReferenceTarget{Kind: "entity", Data: &entity}},
		{Target: protocol.ConversationReferenceTarget{Kind: "entity", Data: foreign}},
		{Target: protocol.ConversationReferenceTarget{Kind: "path", Data: "board/item"}},
	}
	call(`["./out.pdf", "out.pdf"]`)
	if len(observer.events) != 1 || observer.events[0].Project != project || observer.events[0].Session != inv.Session.ID || !slices.Equal(observer.events[0].Paths, []string{"out.pdf"}) {
		t.Fatalf("wrong project output: %#v", observer.events)
	}
	entity.Summary = ""
	if refs := observer.events[0].Entities; len(refs) != 1 || refs[0] != entity {
		t.Fatalf("not restricted to explicit, local entity IDs: %+v", refs)
	}
}
