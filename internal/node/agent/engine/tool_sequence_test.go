package engine

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSequenceDenialStopsBeforeNextApproval(t *testing.T) {
	t.Parallel()
	var ran atomic.Int32
	tool := objectTool("inspect", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
		ran.Add(1)
		return ToolResult{Value: "ok"}
	})
	tool.Approval = true
	tool.Sequence = &ToolSequence{Limit: 4, Observation: true}
	m := &scriptedModel{scripts: []script{response(call("a", "inspect", `{}`), call("b", "inspect", `{}`), call("c", "inspect", `{}`), finish()), response(text("Done"), finish())}}
	f := newFixture(t, m, tool)
	f.start()
	turn := f.submit("Task")
	f.decideWrite("a", "approve")
	f.decideWrite("b", "deny")
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if ran.Load() != 1 {
		t.Fatalf("executions after denial: %d", ran.Load())
	}
}

func TestSequenceCancellationAndRecovery(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	var calls atomic.Int32
	tool := objectTool("inspect", true, false, func(ctx context.Context, _ canonical.ToolRequest) ToolResult {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-ctx.Done()
		return interruptedTool(true)
	})
	tool.Sequence = &ToolSequence{Limit: 4, Observation: true}
	m := &scriptedModel{scripts: []script{response(call("a", "inspect", `{}`), call("b", "inspect", `{}`), finish())}}
	f := newFixture(t, m, tool)
	f.start()
	turn := f.submit("Task")
	select {
	case <-started:
	case <-f.ctx.Done():
		t.Fatal("first call did not start")
	}
	f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
	f.waitRun(turn, protocol.ConversationStatusCancelled)
	f.r.Stop()
	if err := f.r.Recover(f.ctx); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || m.count() != 1 {
		t.Fatalf("cancelled sequence replayed: %d calls, %d requests", calls.Load(), m.count())
	}
}

func TestSequenceStopsAfterUnavailableTool(t *testing.T) {
	t.Parallel()
	write := objectTool("change", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
		t.Error("action executed after an unavailable tool")
		return ToolResult{Value: "unexpected"}
	})
	write.Sequence = &ToolSequence{Limit: 4}
	m := &scriptedModel{scripts: []script{response(call("a", "unavailable", `{}`), call("b", "change", `{}`), finish()), response(text("Done"), finish())}}
	f := newFixture(t, m, write)
	f.start()
	f.waitRun(f.submit("Task"), protocol.ConversationStatusCompleted)
}

func TestSequenceBlocksLaterActions(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	read := objectTool("inspect", true, false, func(context.Context, canonical.ToolRequest) ToolResult {
		reads.Add(1)
		return ToolResult{Value: map[string]string{"ref": "untrusted"}}
	})
	read.Sequence = &ToolSequence{Limit: 4, Observation: true}
	write := objectTool("change", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
		t.Error("later action executed")
		return ToolResult{Value: "unexpected"}
	})
	write.Approval = true
	write.Sequence = &ToolSequence{Limit: 4}
	m := &scriptedModel{scripts: []script{response(call("a", "inspect", `{}`), call("b", "change", `{"ref":"$steps.a.ref"}`), call("c", "inspect", `{}`), finish()), response(text("Done"), finish())}}
	f := newFixture(t, m, read, write)
	f.start()
	f.waitRun(f.submit("Task"), protocol.ConversationStatusCompleted)
	if reads.Load() != 1 {
		t.Fatalf("unexpected read count: %d", reads.Load())
	}
}
