package live

import (
	"strconv"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func BenchmarkCheckpointOverviewRedraw(b *testing.B) {
	session := protocol.SessionID{1}
	p := &workspaceProject{owner: protocol.Worktree{ID: protocol.WorktreeID{1}, Main: true}}
	cp := p.sessionCheckpoints(session)
	for i := range 128 {
		id := strconv.Itoa(i)
		cp.record(viewmodel.Checkpoint{ID: id})
		cp.recordChanges(id, []conversation.ChangedFile{{Path: "main.go", Added: 1}, {Path: "file" + id, Removed: 2}})
	}
	p.overviewChanges(session)
	b.ReportAllocs()
	for b.Loop() {
		changes := p.overviewChanges(session)
		if len(changes) != 129 || changes[0].Added != 128 {
			b.Fatal("incorrect checkpoint aggregation")
		}
	}
}

func TestCheckpointOverviewRedraw(t *testing.T) {
	session := protocol.SessionID{1}
	p := &workspaceProject{owner: protocol.Worktree{ID: protocol.WorktreeID{1}, Main: true}}
	cp := p.sessionCheckpoints(session)
	cp.record(viewmodel.Checkpoint{ID: "first"})
	cp.recordChanges("first", []conversation.ChangedFile{{Path: "main.go", Added: 1}})
	initial := p.overviewChanges(session)
	if len(initial) != 1 || initial[0].Added != 1 {
		t.Fatalf("initial checkpoint = %+v", initial)
	}
	if allocs := testing.AllocsPerRun(50, func() { p.overviewChanges(session) }); allocs != 0 {
		t.Fatalf("unchanged checkpoint overview made %v allocations per redraw", allocs)
	}
	cp.recordChanges("first", []conversation.ChangedFile{{Path: "main.go", Added: 2}})
	if got := p.overviewChanges(session); len(got) != 1 || got[0].Added != 2 || initial[0].Added != 1 {
		t.Fatalf("replaced figures = %+v, prior frame = %+v", got, initial)
	}
	// Older history can arrive after a newer turn has already been drawn.
	cp.recordChanges("older", []conversation.ChangedFile{{Path: "main.go", Added: 3}})
	if got := p.overviewChanges(session); len(got) != 1 || got[0].Added != 2 {
		t.Fatalf("figures without a checkpoint = %+v", got)
	}
	cp.record(viewmodel.Checkpoint{ID: "older"})
	if got := p.overviewChanges(session); len(got) != 1 || got[0].Added != 5 || got[0].Turn != "first" {
		t.Fatalf("loaded history = %+v", got)
	}
	cp.recordFiles("first", []protocol.ConversationCheckpointFile{{Worktree: p.owner.ID, Path: "main.go", Restored: true}})
	if got := p.overviewChanges(session); len(got) != 1 || got[0].Added != 3 || got[0].Turn != "older" {
		t.Fatalf("refreshed restoration state = %+v", got)
	}
	cp.recordFiles("older", []protocol.ConversationCheckpointFile{{Worktree: p.owner.ID, Path: "main.go"}})
	p.overviewChanges(session)
	cp.markRestored("older", "main.go", p.owner.ID)
	if got := p.overviewChanges(session); len(got) != 0 {
		t.Fatalf("local undo kept changes = %+v", got)
	}
	if allocs := testing.AllocsPerRun(50, func() { p.overviewChanges(session) }); allocs != 0 {
		t.Fatalf("restored checkpoint overview made %v allocations per redraw", allocs)
	}
}
