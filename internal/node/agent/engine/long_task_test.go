package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLongTaskSingleTurn(t *testing.T) {
	const unfinished = `{"title":null,"steps":[{"description":"Check result","state":"pending"}]}`
	const done = `{"title":null,"steps":[{"description":"Check result","state":"completed"}]}`
	for _, test := range []struct {
		name    string
		long    bool
		scripts []script
		want    protocol.ConversationStatus
	}{
		{"already done", true, []script{response(text("Done"), finish())}, protocol.ConversationStatusCompleted},
		{"normal input", false, []script{response(call("plan", "update_plan", unfinished), finish()), response(text("Pending"), finish())}, protocol.ConversationStatusCompleted},
		{"only continue open steps", true, []script{response(call("plan", "update_plan", unfinished), finish()), response(text("Checking"), finish()), response(call("verified", "update_plan", done), finish()), response(text("Verified"), finish())}, protocol.ConversationStatusCompleted},
		{"repeated result", true, []script{
			response(call("plan", "update_plan", unfinished), finish()),
			response(call("read1", "probe", "{}"), finish()), response(text("Pending"), finish()),
			response(call("read2", "probe", "{}"), finish()), response(text("Pending"), finish()),
			response(call("read3", "probe", "{}"), finish()), response(text("Pending"), finish()),
		}, protocol.ConversationStatusFailed},
		{"stalled", true, []script{response(call("plan", "update_plan", unfinished), finish()), response(text("Pending"), finish()), response(text("Pending"), finish()), response(text("Pending"), finish())}, protocol.ConversationStatusFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			m := &scriptedModel{scripts: test.scripts}
			f := newFixture(t, m, objectTool("probe", true, true, func(context.Context, canonical.ToolRequest) ToolResult {
				return ToolResult{Value: "same result"}
			}))
			f.start()
			in := protocol.DefaultConversationInput()
			in.Text = "Check the result"
			in.LongTask = test.long
			out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: in})
			id := out.Data.(protocol.QueuedTurn).ID
			run := f.waitRun(id, test.want)
			if run.LongTask != test.long {
				t.Fatalf("published long task = %v, want %v", run.LongTask, test.long)
			}
			if m.count() != len(test.scripts) {
				t.Fatalf("got %d model requests, wanted %d", m.count(), len(test.scripts))
			}
			if test.want == protocol.ConversationStatusFailed && (run.Error == nil || !strings.Contains(run.Error.Message, "without progress")) {
				t.Fatalf("unexpected pause: %+v", run.Error)
			}
			b, err := json.Marshal(m.calls[0].Prompt)
			if err != nil || strings.Contains(string(b), "Long task for this turn only") != test.long {
				t.Fatalf("unexpected long task context: %s, %v", b, err)
			}
		})
	}
}

func TestLongTaskContinuesWhileMakingProgress(t *testing.T) {
	t.Parallel()
	const plan = `{"title":null,"steps":[{"description":"Check results","state":"pending"}]}`
	m := &scriptedModel{scripts: []script{response(call("plan", "update_plan", plan), finish())}}
	for i := range 10 {
		m.scripts = append(m.scripts, response(call(fmt.Sprintf("probe-%d", i), "probe", "{}"), finish()), response(text("Pending"), finish()))
	}
	m.scripts = append(m.scripts, response(call("settle", "update_plan", strings.Replace(plan, "pending", "completed", 1)), finish()), response(text("Verified"), finish()))
	f := newFixture(t, m, objectTool("probe", true, true, func(_ context.Context, req canonical.ToolRequest) ToolResult {
		return ToolResult{Value: "verified " + req.ID}
	}))
	f.start()
	in := protocol.DefaultConversationInput()
	in.Text, in.LongTask = "Check the results", true
	out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: in})
	f.waitRun(out.Data.(protocol.QueuedTurn).ID, protocol.ConversationStatusCompleted)
	if m.count() != len(m.scripts) {
		t.Fatalf("stopped after %d of %d model requests", m.count(), len(m.scripts))
	}
	for _, request := range m.calls {
		if strings.Contains(promptText(request), "Continuation 1 of") || strings.Contains(promptText(request), "<turn-budget>") {
			t.Fatal("long task advertised a step cap")
		}
	}
}

func TestLongTaskScope(t *testing.T) {
	now := time.Unix(123, 0)
	for _, kind := range []string{"ordinary", "automatic", "plan", "notice", "child", "active"} {
		t.Run(kind, func(t *testing.T) {
			inv := store.AgentInvocation{Run: protocol.ConversationRun{Kind: protocol.ConversationRunKindTask}, Provider: &protocol.ConversationProvider{}}
			inv.Message.LongTask = kind != "ordinary"
			switch kind {
			case "automatic":
				inv.Run.Continuation = &protocol.ConversationContinuation{}
			case "plan":
				inv.Turn.Config.Mode = protocol.WorkModePlan
			case "notice":
				inv.Run.Notice = true
			case "child":
				inv.Session.Delegation = new(*protocol.Delegation)
			}
			ctx, cancel, p := longTaskContext(t.Context(), &inv, now)
			defer cancel()
			if kind == "active" {
				if p.mode != model.PersistentManaged || !p.deadline.Equal(now.Add(24*time.Hour)) {
					t.Fatalf("%+v", p)
				}
				cancel()
				if ctx.Err() != context.Canceled {
					t.Fatal("stop did not cancel task")
				}
			} else if p.mode != "" {
				t.Fatal("policy escaped its message")
			}
		})
	}
}

func TestLongTaskStopDuringContinuation(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	m := &scriptedModel{scripts: []script{
		response(call("plan", "update_plan", `{"title":null,"steps":[{"description":"Run the check","state":"in_progress"}]}`), finish()),
		response(text("Pending"), finish()),
		func(ctx context.Context, _ fantasy.Call, _ func(fantasy.StreamPart) bool) {
			close(started)
			<-ctx.Done()
		},
		response(text("Ordinary reply"), finish()),
	}}
	f := newFixture(t, m)
	f.start()
	input := protocol.DefaultConversationInput()
	input.Text, input.LongTask = "Run the check", true
	out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: input})
	id := out.Data.(protocol.QueuedTurn).ID
	select {
	case <-started:
	case <-f.ctx.Done():
		t.Fatal("continuation did not start")
	}
	f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: id})
	f.waitRun(id, protocol.ConversationStatusCancelled)
	f.waitRun(f.submit("Move on"), protocol.ConversationStatusCompleted)
	if m.count() != 4 {
		t.Fatalf("unexpected request count after stop: %d", m.count())
	}
}
