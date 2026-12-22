package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRetryProgressFollowsReplacementDraft(t *testing.T) {
	t.Parallel()
	for _, visible := range []bool{false, true} {
		name := "short interruption"
		if visible {
			name = "slow interruption"
		}
		t.Run(name, func(t *testing.T) {
			ready, resume := make(chan struct{}), make(chan struct{})
			m := &scriptedModel{}
			f := newFixture(t, m)
			clock := f.r.clock.(*manualClock)
			m.scripts = []script{
				func(_ context.Context, _ fantasy.Call, yield func(fantasy.StreamPart) bool) {
					yield(text("interrupted"))
					if visible {
						clock.mu.Lock()
						clock.now = clock.now.Add(37 * time.Second)
						clock.mu.Unlock()
					}
					yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: io.ErrUnexpectedEOF})
				},
				func(ctx context.Context, _ fantasy.Call, yield func(fantasy.StreamPart) bool) {
					close(ready)
					select {
					case <-ctx.Done():
						return
					case <-resume:
					}
					yield(text("recovered"))
					yield(finish())
				},
			}
			f.start()
			turn := f.submit("Retry the interrupted request")
			f.advanceRetries(1)
			select {
			case <-f.ctx.Done():
				t.Fatal("retry did not start")
			case <-ready:
			}
			drafts := func() []protocol.ConversationDraft {
				sub := f.r.feed.Reserve(f.session.ID, f.ctx.Done())
				defer sub.Close()
				return sub.Drafts
			}
			var current string
			if got := drafts(); visible {
				if len(got) != 1 || got[0].Turn != turn || len(got[0].Parts) != 1 || got[0].Parts[0].Kind != "resource" {
					t.Fatalf("retry snapshot: %+v", got)
				}
				current = got[0].ID
				raw, err := json.Marshal(got[0].Parts[0].Data)
				var progress struct {
					Type, ID, Phase string
					Attempt         uint64
				}
				if err != nil || json.Unmarshal(raw, &progress) != nil || progress.Type != "model_retry_progress" || progress.Phase != "sending" || progress.Attempt != 1 {
					t.Fatalf("retry resource: %s", raw)
				}
				var request string
				for _, record := range f.state().Records {
					if e := record.Metadata.Execution; e != nil && e.Retry != nil {
						request = e.Observation.ID
					}
				}
				if request == "" || request != progress.ID {
					t.Fatalf("progress does not match the retry record")
				}
			} else if len(got) != 0 {
				t.Fatalf("hidden retry produced a draft: %+v", got)
			}
			close(resume)
			f.waitRun(turn, protocol.ConversationStatusCompleted)
			state := f.state()
			mustHaveText(t, state.Records, "recovered")
			if len(drafts()) != 0 {
				t.Fatal("progress survived recovery")
			}
			if visible {
				for _, record := range state.Records {
					if record.ID == current && record.Message() != nil && len(record.Message().Content) == 1 {
						return
					}
				}
				t.Fatal("the final message did not replace the progress draft")
			}
		})
	}
}

func TestSlowFirstRetryIsImmediatelyVisible(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{}
	f := newFixture(t, m)
	clock := f.r.clock.(*manualClock)
	m.scripts = []script{
		func(ctx context.Context, call fantasy.Call, yield func(fantasy.StreamPart) bool) {
			// Simulate a 72-second slow upstream failure (e.g. HTTP/2 PROTOCOL_ERROR or 300s stall).
			clock.mu.Lock()
			clock.now = clock.now.Add(72 * time.Second)
			clock.mu.Unlock()
			yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.Network, Message: "stream error: PROTOCOL_ERROR"}})
		},
		response(text("Recovered cleanly"), finish()),
	}
	f.start()
	turn := f.submit("Long request")

	select {
	case wait := <-clock.waits:
		var retries []protocol.ConversationRecoveryRetry
		for _, record := range f.state().Records {
			if record.Metadata.Execution != nil && record.Metadata.Execution.Retry != nil {
				retries = append(retries, *record.Metadata.Execution.Retry)
			}
		}
		if len(retries) != 1 {
			t.Fatalf("got %d retry records, want 1", len(retries))
		}
		if retries[0].Attempt != 1 || retries[0].Limit == nil || *retries[0].Limit != model.MainRetries {
			t.Fatalf("slow first retry stayed hidden or misnumbered: %+v", retries[0])
		}
		close(wait.advance)
	case <-f.ctx.Done():
		t.Fatal("timed out waiting for slow retry")
	}

	run := f.waitRun(turn, protocol.ConversationStatusCompleted)
	if run.Status != protocol.ConversationStatusCompleted {
		t.Fatalf("turn status = %s, want completed", run.Status)
	}
}

func TestRetryChildTurnRecoversFailedSubagentAndDeliversToParent(t *testing.T) {
	t.Parallel()
	scripts := []script{
		// 1. Parent spawns a foreground non-overlapping child.
		response(fantasy.StreamPart{
			Type:          fantasy.StreamPartTypeToolCall,
			ID:            "call-spawn",
			ToolCallName:  "spawn_agent",
			ToolCallInput: `{"task":"Inspect widget","title":"Widget audit","overlap":false}`,
		}, finish()),
		// 2. Child fails with a permanent error so its turn ends failed immediately.
		response(fantasy.StreamPart{
			Type:  fantasy.StreamPartTypeError,
			Error: &model.Failure{Kind: model.InvalidRequest, Message: "temporary upstream rejection"},
		}),
		// 3. Parent finishes its turn after observing the failed child.
		response(text("Child failed; awaiting recovery."), finish()),
		// 4. Retried child runs cleanly using persisted inherited tools and completes.
		response(text("Recovered child report: all clear."), finish()),
		// 5. Parent receives automatic follow-up notice when retried child completes.
		response(text("Integrated recovered child result."), finish()),
	}
	m := &scriptedModel{scripts: scripts}
	f := newFixture(t, m)

	enableChildRecoveryDelegation(t, f)

	f.start()

	parentTurn := f.submit("Audit widget")
	f.waitRun(parentTurn, protocol.ConversationStatusCompleted)

	// Locate the failed child session & turn.
	var childSession protocol.SessionID
	var failedChildTurn protocol.TurnID
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var s, turn string
		if err := db.QueryRowContext(f.ctx, "SELECT t.session, a.turn FROM agent_delegations d JOIN turns t ON t.id=d.turn JOIN agent_runs a ON a.turn=d.turn WHERE d.parent_turn=?1 ORDER BY t.rowid DESC LIMIT 1", parentTurn.String()).Scan(&s, &turn); err != nil {
			return err
		}
		var err error
		childSession, err = protocol.ParseSessionID(s)
		if err != nil {
			return err
		}
		failedChildTurn, err = protocol.ParseTurnID(turn)
		return err
	}); err != nil {
		t.Fatalf("finding child turn: %v", err)
	}

	// Verify parent's BackgroundResult captured structured error_reason.
	foundStructuredFailure := false
	for _, rec := range f.state().Records {
		if bg := rec.Background(); bg != nil {
			for _, res := range bg.Results {
				if res.ErrorCode != nil && *res.ErrorCode == protocol.ErrorCodeUnavailable && res.ErrorReason == string(protocol.ModelFailureRequest) {
					foundStructuredFailure = true
				}
			}
		}
	}
	if !foundStructuredFailure {
		t.Fatal("parent foreground failure notice lost structured error_reason")
	}

	runCmd := func(kind string, payload any) (protocol.Output, error) {
		req := protocol.NewRequest(f.node, protocol.Command{Kind: kind, Data: payload})
		raw, err := json.Marshal(req)
		if err != nil {
			return protocol.Output{}, err
		}
		var out protocol.Output
		err = f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			if _, err := admission.Admit(f.ctx, db, f.node, req, raw); err != nil {
				return err
			}
			var events []protocol.Event
			var e error
			out, events, e = store.ExecuteAgentCommand(f.ctx, db, f.node, f.r.profile, f.node, req, f.r.clock.Now())
			if e != nil {
				return e
			}
			_, e = store.RecordEvents(f.ctx, db, f.node, events)
			return e
		})
		if err == nil {
			f.r.Wake()
		}
		return out, err
	}

	// Verify retry_child_turn refuses a non-delegated main turn.
	if _, err := runCmd("retry_child_turn", &protocol.CommandRetryChildTurnPayload{Turn: parentTurn}); err == nil {
		t.Fatal("retry_child_turn accepted a non-delegated main turn")
	}

	// Controller retries the failed child turn!
	out, err := runCmd("retry_child_turn", &protocol.CommandRetryChildTurnPayload{Turn: failedChildTurn})
	if err != nil {
		t.Fatalf("retry_child_turn failed: %v", err)
	}
	raw, err := json.Marshal(out.Data)
	if err != nil {
		t.Fatal(err)
	}
	var queued protocol.QueuedTurn
	if err := json.Unmarshal(raw, &queued); err != nil {
		t.Fatal(err)
	}
	if queued.Session != childSession {
		t.Fatalf("retried turn session = %s, want %s", queued.Session, childSession)
	}

	// Wait for the retried child turn to complete cleanly.
	retriedRun := f.waitRun(queued.ID, protocol.ConversationStatusCompleted)
	if retriedRun.Status != protocol.ConversationStatusCompleted {
		t.Fatalf("retried child run status = %s, want completed (err=%+v)", retriedRun.Status, retriedRun.Error)
	}

	// Verify retrying a now-completed child turn is refused.
	if _, err := runCmd("retry_child_turn", &protocol.CommandRetryChildTurnPayload{Turn: queued.ID}); err == nil {
		t.Fatal("retry_child_turn accepted a completed child turn")
	}

	// Verify the completed retried child delivered a follow-up notice back to the parent session.
	deadline := time.Now().Add(5 * time.Second)
	var delivered bool
	for time.Now().Before(deadline) {
		var count int
		_ = f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
			return db.QueryRowContext(f.ctx, "SELECT count(*) FROM agent_runs a JOIN turns t ON t.id=a.turn WHERE t.session=?1 AND json_extract(a.body,'$.notice')=1 AND json_extract(a.body,'$.status')='completed'", f.session.ID.String()).Scan(&count)
		})
		if count > 0 {
			delivered = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !delivered {
		t.Fatal("retried child completion was not delivered back to the parent session")
	}
}

func TestParentStopCancelsRetriedChildBeforeFurtherTools(t *testing.T) {
	t.Parallel()
	parentStarted := make(chan struct{})
	firstStarted, firstCancelled, releaseFirst := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unexpected := make(chan struct{}, 1)
	first := objectTool("fixture_first", true, false, func(ctx context.Context, _ canonical.ToolRequest) ToolResult {
		close(firstStarted)
		<-ctx.Done()
		close(firstCancelled)
		select {
		case <-releaseFirst:
		case <-t.Context().Done():
		}
		return ToolResult{Value: "Finished already-admitted tool"}
	})
	later := objectTool("fixture_later", true, false, func(context.Context, canonical.ToolRequest) ToolResult {
		unexpected <- struct{}{}
		return ToolResult{Value: "Unexpected tool execution"}
	})
	main := &scriptedModel{scripts: []script{
		response(call("spawn", "spawn_agent", `{"task":"Inspect widget","overlap":false}`), finish()),
		response(text("Original parent turn ended"), finish()),
		func(ctx context.Context, _ fantasy.Call, _ func(fantasy.StreamPart) bool) {
			close(parentStarted)
			<-ctx.Done()
		},
	}}
	child := &scriptedModel{scripts: []script{
		response(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.InvalidRequest, Message: "fixture rejection"}}),
		response(call("first", "fixture_first", `{}`), call("later", "fixture_later", `{}`), finish()),
	}}
	f := backgroundFailureFixture(t, main, child, first, later)
	enableChildRecoveryDelegation(t, f)
	f.start()
	original := f.submit("Delegate the original task")
	f.waitRun(original, protocol.ConversationStatusCompleted)
	failed := onlyBackgroundTestChild(t, f)
	f.waitRun(failed, protocol.ConversationStatusFailed)

	parent := f.submit("Run a later parent turn")
	awaitBackgroundTest(t, f.ctx, parentStarted)
	retry := f.command("retry_child_turn", &protocol.CommandRetryChildTurnPayload{Turn: failed}).Data.(protocol.QueuedTurn)
	awaitBackgroundTest(t, f.ctx, firstStarted)
	f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: parent})
	if _, active := f.r.OperationContext(retry.ID); active {
		t.Fatal("parent Stop did not cancel the claimed retry's operation context")
	}
	awaitBackgroundTest(t, f.ctx, firstCancelled)
	// The parent has to wait for work that the retry already admitted.
	f.waitRun(parent, protocol.ConversationStatusStopping)
	close(releaseFirst)
	f.waitRun(parent, protocol.ConversationStatusCancelled)
	run := f.waitRun(retry.ID, protocol.ConversationStatusCancelled)
	if run.FinishedMs == nil || child.count() != 2 {
		t.Fatalf("retried child did not settle or made another model call: %+v, calls=%d", run, child.count())
	}
	select {
	case <-unexpected:
		t.Fatal("retried child started a later tool after its parent stopped")
	default:
	}
	assertBackgroundFailureState(t, f, retry.ID, protocol.ConversationBackgroundStateConsumed, nil)
}

func enableChildRecoveryDelegation(t *testing.T, f *engineFixture) {
	t.Helper()
	cfg := f.session.Config
	cfg.Mode = protocol.WorkModeFlagship
	f.command("set_session_config", &protocol.CommandSetSessionConfigPayload{
		Session:          f.session.ID,
		ExpectedRevision: f.session.Revision,
		Config:           cfg,
	})
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		f.session, err = store.ReadSession(f.ctx, db, f.session.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
