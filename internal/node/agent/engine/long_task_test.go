package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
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

func TestInteractionDeadlineAcrossTaskModes(t *testing.T) {
	for _, long := range []bool{false, true} {
		for _, kind := range []string{"choice", "manual", "text", "approve", "deny", "trust", "unrestricted"} {
			t.Run(fmt.Sprintf("%s/long=%t", kind, long), func(t *testing.T) {
				t.Parallel()
				var ran atomic.Int32
				write := objectTool("write", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
					ran.Add(1)
					return ToolResult{Value: "written"}
				})
				write.Approval = true
				interaction := call("request", "write", "{}")
				switch kind {
				case "choice", "manual":
					interaction = call("ask", "ask_user", `{"prompt":"Choose","input":{"kind":"choice","options":["First (Recommended)","Second"],"multiple":false}}`)
				case "text":
					interaction = call("ask", "ask_user", `{"prompt":"Which branch?","input":{"kind":"text","multiline":false,"max_bytes":128}}`)
				case "trust", "unrestricted":
					write.ConfigureApproval = func(_ context.Context, _ *sql.Conn, _ canonical.ToolRequest, a protocol.ConversationApproval) (protocol.ConversationApproval, error) {
						if kind == "unrestricted" {
							access := protocol.ProcessAccessUnrestricted
							a.Access = &access
							return a, nil
						}
						a.Ssh = &protocol.SshTrust{Profile: protocol.SshID{1}, Host: "example.test", Port: 22}
						return a, nil
					}
				}
				const plan = `{"title":null,"steps":[{"description":"Check results","state":"pending"}]}`
				scripts := []script{response(interaction, finish())}
				if kind == "text" {
					scripts = append([]script{response(call("plan", "update_plan", plan), finish())}, scripts...)
				}
				const reply = "Here is the current status."
				scripts = append(scripts, response(text(reply), finish()))
				m := &scriptedModel{scripts: scripts}
				f := newFixture(t, m, write)
				f.start()
				in := protocol.DefaultConversationInput()
				in.Text, in.LongTask = "Check the results", long
				out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: in})
				var a protocol.ConversationApproval
				var q protocol.ConversationQuestion
				switch kind {
				case "choice", "manual", "text":
					q = f.waitingQuestion()
					if (q.AutoAtMs > 0) != (kind != "text") {
						t.Fatal("unexpected question deadline")
					}
				default:
					a = f.waitingApproval()
					if a.AutoAtMs <= 0 {
						t.Fatal("unexpected approval deadline")
					}
				}
				select {
				case wait := <-f.r.clock.(*manualClock).waits:
					if wait.duration != 120*time.Second {
						t.Fatalf("deadline %s", wait.duration)
					}
					if kind == "manual" {
						response := protocol.ConversationQuestionResponse{Kind: "answer", Data: &protocol.ConversationQuestionAnswer{Kind: "choices", Data: &protocol.ConversationQuestionAnswerChoicesPayload{Selected: []uint64{1}}}}
						f.command("resolve_question", &protocol.CommandResolveQuestionPayload{Session: f.session.ID, Question: q.ID, Response: response})
					}
					if kind == "deny" {
						f.command("resolve_approval", &protocol.CommandResolveApprovalPayload{Session: f.session.ID, Approval: a.ID, Decision: protocol.ConversationDecision{Kind: "deny"}})
					}
					close(wait.advance)
				case <-f.ctx.Done():
					t.Fatal("no interaction deadline")
				}
				run := f.waitRun(out.Data.(protocol.QueuedTurn).ID, protocol.ConversationStatusCompleted)
				wantWrite := kind == "approve" || kind == "trust" || kind == "unrestricted"
				if run.Error != nil || m.count() != len(scripts) || (wantWrite && ran.Load() != 1) || (!wantWrite && ran.Load() != 0) {
					t.Fatalf("error %v, requests %d, writes %d", run.Error, m.count(), ran.Load())
				}
				mustHaveText(t, f.state().Records, reply)
				err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
					if wantWrite {
						got, err := store.ReadApproval(f.ctx, db, a.ID)
						if err != nil || got.Source != protocol.ConversationApprovalSourceTimeout || got.Choice == nil || got.Choice.Kind != "once" {
							return fmt.Errorf("unexpected grant: %+v, %v", got, err)
						}
					}
					if kind == "choice" || kind == "manual" {
						got, err := store.ReadQuestion(f.ctx, db, q.ID)
						if err != nil || got.State.Kind != "answered" || (got.AutoAtMs > 0) != (kind == "choice") {
							return fmt.Errorf("unexpected answer: %+v, %v", got, err)
						}
						choice := got.State.Data.(*protocol.ConversationQuestionAnswer).Data.(*protocol.ConversationQuestionAnswerChoicesPayload)
						want := uint64(0)
						if kind == "manual" {
							want = 1
						}
						if len(choice.Selected) != 1 || choice.Selected[0] != want {
							return fmt.Errorf("unexpected selection: %+v", choice)
						}
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
