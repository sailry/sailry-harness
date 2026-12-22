package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/anthropic"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/hooks"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOneRequestPerStep(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"tool then response", "bounded empty responses", "output limit prevents empty retry", "partial failure", "redacted before text",
		"failed stream with a tool call", "tool panic", "turn panic", "credential renewed mid-turn", "provider reuses a tool ID"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			m := &scriptedModel{}
			var executed atomic.Int32
			var expire func()
			probe := objectTool("probe", true, true, func(_ context.Context, call canonical.ToolRequest) ToolResult {
				if call.ID == "boom" {
					panic("fixture tool panic")
				}
				if call.ID == "first" && expire != nil {
					expire()
				}
				executed.Add(1)
				return ToolResult{Value: map[string]bool{"ok": true}}
			})
			prepared := objectTool("prepared", true, true, func(context.Context, canonical.ToolRequest) ToolResult { return ToolResult{} })
			prepared.Prepare = func(context.Context, canonical.ToolRequest) error { panic("fixture turn panic") }
			switch scenario {
			case "tool then response":
				m.scripts = []script{response(call("title", "set_session_title", `{"title":" Current task "}`), finish()), response(text("Done"), finish())}
			case "bounded empty responses":
				for range 4 {
					m.scripts = append(m.scripts, response(finish()))
				}
			case "output limit prevents empty retry":
				m.scripts = []script{response(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonLength})}
			case "partial failure":
				m.scripts = []script{response(text("Partial"), fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.InvalidResponse, Message: "fixture failure"}})}
			case "failed stream with a tool call":
				m.scripts = []script{response(text("Partial"), call("partial", "probe", `{}`), fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.InvalidResponse, Message: "fixture failure"}})}
			case "tool panic":
				m.scripts = []script{response(call("boom", "probe", `{"n":1}`), call("fine", "probe", `{"n":2}`), finish()), response(text("Done"), finish())}
			case "turn panic":
				m.scripts = []script{response(call("stuck", "prepared", `{}`), finish()), response(text("Recovered"), finish())}
			case "credential renewed mid-turn":
				m.scripts = []script{response(call("first", "probe", `{}`), finish()), response(call("second", "probe", `{}`), finish()), response(text("Done"), finish())}
			case "provider reuses a tool ID":
				m.scripts = []script{response(call("reused", "probe", `{}`), finish()), response(call("reused", "probe", `{}`), finish()), response(text("Done"), finish())}
			case "redacted before text":
				m.scripts = []script{response(fantasy.StreamPart{Type: fantasy.StreamPartTypeReasoningEnd, ID: "redacted", ProviderMetadata: fantasy.ProviderMetadata{anthropic.Name: &anthropic.ReasoningOptionMetadata{RedactedData: "opaque"}}}, text("Answer"), finish())}
			}
			f := newFixture(t, m, probe, prepared)
			var guard sync.Mutex
			var built []string
			authorizations, minted := 0, 0
			if scenario == "credential renewed mid-turn" {
				// An account token is minted for one hour and expires while the
				// first tool runs; an unexpired token costs no provider request.
				timer := f.r.clock.(*manualClock)
				token, expires := "", time.Time{}
				expire = func() {
					timer.mu.Lock()
					timer.now = timer.now.Add(2 * time.Hour)
					timer.mu.Unlock()
				}
				f.r.authorizeProvider = func(_ context.Context, inv *store.AgentInvocation) error {
					guard.Lock()
					defer guard.Unlock()
					authorizations++
					if now := timer.Now(); !now.Before(expires) {
						minted++
						token, expires = "token-"+string(rune('0'+minted)), now.Add(time.Hour)
					}
					secret := protocol.NewSecret(`{"kind":"copilot","access":"` + token + `","endpoint":"https://api.githubcopilot.com","renewal_pending":false}`)
					inv.Provider.Authentication, inv.Provider.Endpoint, inv.Secret = protocol.AuthenticationCopilot, "https://api.githubcopilot.com", &secret
					return nil
				}
				f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
					guard.Lock()
					var grant struct{ Access string }
					if err := json.Unmarshal([]byte(binding.Secret.Expose()), &grant); err != nil {
						return nil, err
					}
					built = append(built, grant.Access)
					guard.Unlock()
					return m, nil
				}
			}
			f.start()
			turn := f.submit("Task")
			if scenario == "bounded empty responses" {
				f.advanceRetries(3)
			}
			status := protocol.ConversationStatusCompleted
			if scenario == "partial failure" || scenario == "failed stream with a tool call" || scenario == "turn panic" {
				status = protocol.ConversationStatusFailed
			}
			run := f.waitRun(turn, status)
			if scenario == "turn panic" {
				if run.Error == nil || run.Error.Code != protocol.ErrorCodeOutcomeUnknown {
					t.Fatalf("panicked turn failure=%+v", run.Error)
				}
				// The worker survives and the settled call does not poison the next request.
				f.waitRun(f.submit("Again"), protocol.ConversationStatusCompleted)
			}
			expected := map[string]int{"tool then response": 2, "bounded empty responses": 4, "tool panic": 2, "turn panic": 2, "credential renewed mid-turn": 3, "provider reuses a tool ID": 3}[scenario]
			if expected == 0 {
				expected = 1
			}
			if m.count() != expected {
				t.Fatalf("requests=%d, want %d", m.count(), expected)
			}
			state := f.state()
			responses := map[string]string{}
			requests := 0
			for _, record := range state.Records {
				if message := record.Message(); message != nil {
					for _, block := range message.Content {
						switch value := block.Data.(type) {
						case *canonical.ToolRequest:
							requests++
						case *canonical.ToolResponse:
							responses[value.ID] = string(value.Status) + " " + string(value.Result.Value)
						}
					}
				}
			}
			switch scenario {
			case "failed stream with a tool call":
				mustHaveText(t, state.Records, "Partial")
				if requests != 0 || len(responses) != 0 || executed.Load() != 0 {
					t.Fatalf("failed response ran its call: requests=%d responses=%v executed=%d", requests, responses, executed.Load())
				}
				if failure, _ := json.Marshal(run.Error); !strings.Contains(string(failure), `"`+string(protocol.ModelFailureRequest)+`"`) {
					t.Fatalf("failure lost its kind: %s", failure)
				}
			case "tool panic":
				mustHaveText(t, state.Records, "Done")
				if executed.Load() != 1 || !strings.HasPrefix(responses["boom"], string(canonical.ToolErrorStatus)) || !strings.Contains(responses["boom"], "failed unexpectedly") || strings.Contains(responses["boom"], "fixture tool panic") {
					t.Fatalf("panicked call result=%q executed=%d", responses["boom"], executed.Load())
				}
			case "turn panic":
				mustHaveText(t, state.Records, "Recovered")
				if !strings.Contains(responses["stuck"], "did not start") || !strings.Contains(responses["stuck"], string(protocol.ErrorCodeCancelled)) {
					t.Fatalf("failed turn left its call unsettled: %v", responses)
				}
			case "credential renewed mid-turn":
				guard.Lock()
				defer guard.Unlock()
				if !reflect.DeepEqual(built, []string{"token-1", "token-2"}) || minted != 2 || authorizations < 4 {
					t.Fatalf("transports=%v minted=%d authorizations=%d", built, minted, authorizations)
				}
			case "provider reuses a tool ID":
				if executed.Load() != 2 || requests != 2 || len(responses) != 2 || responses["reused"] == "" {
					t.Fatalf("reused call lost an occurrence: requests=%d responses=%v executed=%d", requests, responses, executed.Load())
				}
				m.mu.Lock()
				prompt := m.calls[2].Prompt
				m.mu.Unlock()
				var calls, results []string
				for _, message := range prompt {
					for _, part := range message.Content {
						switch value := part.(type) {
						case fantasy.ToolCallPart:
							calls = append(calls, value.ToolCallID)
						case fantasy.ToolResultPart:
							results = append(results, value.ToolCallID)
						}
					}
				}
				if len(calls) != 2 || calls[0] != "reused" || calls[0] == calls[1] || !reflect.DeepEqual(calls, results) {
					t.Fatalf("history lost the distinction between the two calls: calls=%v results=%v", calls, results)
				}
			case "tool then response":
				mustHaveText(t, state.Records, "Done")
				if state.Context.Title == nil || *state.Context.Title != "Current task" {
					t.Fatal("title did not commit through the canonical result")
				}
			case "partial failure":
				mustHaveText(t, state.Records, "Partial")
			case "bounded empty responses":
				mustHaveText(t, state.Records, "The model returned an empty response. Please resend your message to continue.")
			case "redacted before text":
				found := false
				for _, record := range state.Records {
					if message := record.Message(); message != nil {
						for _, block := range message.Content {
							if value, ok := block.Data.(*canonical.RedactedThinking); ok {
								found = len(value.Before) == 1 && value.Before[0] != nil && *value.Before[0] == 1
							}
						}
					}
				}
				if !found {
					t.Fatal("redacted carrier lost its position before the answer")
				}
			}
		})
	}
}
func TestParallelReadOnlyOrder(t *testing.T) {
	t.Parallel()
	for _, count := range []int{2, 9} {
		t.Run(string(rune('0'+count)), func(t *testing.T) {
			started := make(chan string, 16)
			release := map[string]chan struct{}{}
			var running, maxRunning atomic.Int32
			tool := objectTool("read", true, true, func(ctx context.Context, call canonical.ToolRequest) ToolResult {
				current := running.Add(1)
				for old := maxRunning.Load(); current > old && !maxRunning.CompareAndSwap(old, current); old = maxRunning.Load() {
				}
				started <- call.ID
				select {
				case <-release[call.ID]:
				case <-ctx.Done():
				}
				running.Add(-1)
				return ToolResult{Value: map[string]string{"id": call.ID}}
			})
			parts := []fantasy.StreamPart{}
			for i := 0; i < count; i++ {
				parts = append(parts, call(string(rune('a'+i)), "read", fmt.Sprintf(`{"n":%d}`, i)))
				release[string(rune('a'+i))] = make(chan struct{})
			}
			parts = append(parts, finish())
			m := &scriptedModel{scripts: []script{response(parts...), response(text("Done"), finish())}}
			f := newFixture(t, m, tool)
			f.start()
			turn := f.submit("Read")
			for range count {
				select {
				case <-started:
				case <-f.ctx.Done():
					t.Fatal("readonly batch did not run concurrently")
				}
			}
			checkActive := func(want string) {
				t.Helper()
				reservation := f.r.feed.Reserve(f.session.ID, f.ctx.Done())
				defer reservation.Close()
				var ids []string
				for _, draft := range reservation.Drafts {
					for _, part := range draft.Parts {
						if part.Kind != "resource" {
							continue
						}
						var activity struct{ Type, ID, Name string }
						raw := part.Data.(*json.RawMessage)
						if err := json.Unmarshal(*raw, &activity); err != nil {
							t.Fatal(err)
						}
						if activity.Type == "tool_started" {
							if draft.Turn != turn || activity.Name != "read" {
								t.Fatalf("unexpected tool activity %+v", draft)
							}
							ids = append(ids, activity.ID)
						}
					}
				}
				slices.Sort(ids)
				if strings.Join(ids, "") != want {
					t.Fatalf("active calls %v, want %q", ids, want)
				}
			}
			checkActive("abcdefghi"[:count])
			for i := count - 1; i >= 0; i-- {
				close(release[string(rune('a'+i))])
			}
			f.waitRun(turn, protocol.ConversationStatusCompleted)
			checkActive("")
			if maxRunning.Load() != int32(count) {
				t.Fatalf("concurrency=%d", maxRunning.Load())
			}
			var got []string
			for _, record := range f.state().Records {
				if message := record.Message(); message != nil {
					for _, block := range message.Content {
						if result, ok := block.Data.(*canonical.ToolResponse); ok && result.Name == "read" {
							got = append(got, result.ID)
						}
					}
				}
			}
			var want []string
			for i := 0; i < count; i++ {
				want = append(want, string(rune('a'+i)))
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("result order=%v", got)
			}
		})
	}
	t.Run("stop cancels all concurrent reads and skips the next serial call", func(t *testing.T) {
		var starts atomic.Int32
		started, stopped, hold := make(chan struct{}, 16), make(chan struct{}, 16), make(chan struct{})
		tool := objectTool("read", true, true, func(ctx context.Context, _ canonical.ToolRequest) ToolResult {
			starts.Add(1)
			started <- struct{}{}
			<-ctx.Done()
			stopped <- struct{}{}
			<-hold
			return ToolResult{}
		})
		serial := objectTool("serial", true, false, func(context.Context, canonical.ToolRequest) ToolResult {
			starts.Add(1)
			return ToolResult{Value: "Unexpected serial execution"}
		})
		parts := []fantasy.StreamPart{}
		for i := range 9 {
			// Distinct reads: a repeat of one would be answered by reference.
			parts = append(parts, call(string(rune('a'+i)), "read", fmt.Sprintf(`{"n":%d}`, i)))
		}
		parts = append(parts, call("j", "serial", `{}`), finish())
		f := newFixture(t, &scriptedModel{scripts: []script{response(parts...)}}, tool, serial)
		f.start()
		turn := f.submit("Read")
		for range 9 {
			select {
			case <-started:
			case <-f.ctx.Done():
				t.Fatal("concurrent reads did not all start")
			}
		}
		f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
		for range 9 {
			select {
			case <-stopped:
			case <-f.ctx.Done():
				t.Fatal("running calls were not cancelled")
			}
		}
		close(hold)
		f.waitRun(turn, protocol.ConversationStatusCancelled)
		if starts.Load() != 9 {
			t.Fatalf("stopped turn started %d calls", starts.Load())
		}
		observed := map[string]protocol.ErrorCode{}
		for _, record := range f.state().Records {
			message := record.Message()
			if message == nil {
				continue
			}
			for _, block := range message.Content {
				result, ok := block.Data.(*canonical.ToolResponse)
				if !ok || result.Name != "read" && result.Name != "serial" {
					continue
				}
				var fault struct{ Data protocol.Fault }
				if err := json.Unmarshal(result.Result.Value, &fault); err != nil {
					t.Fatal(err)
				}
				observed[result.ID] = fault.Data.Code
			}
		}
		if len(observed) != 10 || observed["a"] != protocol.ErrorCodeOutcomeUnknown || observed["i"] != protocol.ErrorCodeOutcomeUnknown || observed["j"] != protocol.ErrorCodeCancelled {
			t.Fatalf("stopped call outcomes: %v", observed)
		}
	})
	t.Run("tied stream slots keep arrival order", func(t *testing.T) {
		// A provider index can equal the position of a part without one.
		for range 32 {
			out := streamOutput{slots: map[string]int{}, indices: map[string]uint64{}}
			var want []string
			for i := range 8 {
				id := string(rune('a' + i))
				out.slot(id, "text").Data = &canonical.TextContent{Text: id}
				out.indices[id+"\x00text"] = 0
				want = append(want, id)
			}
			out.order()
			var got []string
			for _, block := range out.blocks {
				got = append(got, block.Data.(*canonical.TextContent).Text)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("slot order=%v", got)
			}
		}
	})
	t.Run("mutating barriers", func(t *testing.T) {
		var mu sync.Mutex
		var order []string
		record := func(name string) func(context.Context, canonical.ToolRequest) ToolResult {
			return func(context.Context, canonical.ToolRequest) ToolResult {
				mu.Lock()
				order = append(order, name)
				mu.Unlock()
				return ToolResult{Value: map[string]bool{"ok": true}}
			}
		}
		m := &scriptedModel{scripts: []script{response(call("a", "first", `{}`), call("b", "write", `{}`), call("c", "last", `{}`), finish()), response(text("Done"), finish())}}
		f := newFixture(t, m, objectTool("first", true, true, record("first")), objectTool("write", false, false, record("write")), objectTool("last", true, true, record("last")))
		f.start()
		turn := f.submit("Task")
		f.waitRun(turn, protocol.ConversationStatusCompleted)
		if !reflect.DeepEqual(order, []string{"first", "write", "last"}) {
			t.Fatalf("barrier order=%v", order)
		}
	})
}
func TestGuidanceJoinsAtBoundary(t *testing.T) {
	t.Parallel()
	received, interrupted := make(chan struct{}), make(chan struct{})
	m := &scriptedModel{scripts: []script{func(ctx context.Context, _ fantasy.Call, yield func(fantasy.StreamPart) bool) {
		if !yield(text("Working")) {
			return
		}
		close(received)
		<-ctx.Done()
		close(interrupted)
	}, response(text("Follow-up handled"), finish())}}
	f := newFixture(t, m)
	f.start()
	turn := f.submit("Initial")
	select {
	case <-received:
	case <-f.ctx.Done():
		t.Fatal("model did not start")
	}
	input := protocol.DefaultConversationInput()
	input.Text = "Guidance"
	output := f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: turn, ExpectedRevision: f.session.Revision, Message: input})
	guided := output.Data.(protocol.QueuedTurn).ID
	select {
	case <-interrupted:
	case <-f.ctx.Done():
		t.Fatal("guidance did not interrupt the active model stream")
	}
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	run := f.waitRun(guided, protocol.ConversationStatusCompleted)
	if run.Joined == nil || *run.Joined != turn {
		t.Fatal("guidance lost its response owner")
	}
	mustHaveText(t, f.state().Records, "Working")
	mustHaveText(t, f.state().Records, "Guidance")
	mustHaveText(t, f.state().Records, "Follow-up handled")
	if m.count() != 2 {
		t.Fatalf("requests=%d", m.count())
	}
}

// TestGuidanceBatchPerInference joins one bounded batch before each model
// call; the remainder waits for the next boundary rather than the same one.
func TestGuidanceBatchPerInference(t *testing.T) {
	t.Parallel()
	running, release := make(chan struct{}), make(chan struct{})
	tool := objectTool("gate", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
		close(running)
		<-release
		return ToolResult{Value: "done"}
	})
	m := &scriptedModel{scripts: []script{
		response(call("gate", "gate", `{}`), finish()),
		response(text("First batch handled"), finish()),
		response(text("Remainder handled"), finish()),
	}}
	f := newFixture(t, m, tool)
	f.start()
	turn := f.submit("Initial")
	select {
	case <-running:
	case <-f.ctx.Done():
		t.Fatal("non-interruptible tool did not start")
	}
	// The store's batch takes 16 messages; one more must wait.
	const queued = 17
	guidance := func(index int) string { return fmt.Sprintf("Guidance item %02d.", index) }
	for index := range queued {
		input := protocol.DefaultConversationInput()
		input.Text = guidance(index)
		f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: turn, ExpectedRevision: f.session.Revision, Message: input})
	}
	close(release)
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	m.mu.Lock()
	calls := slices.Clone(m.calls)
	m.mu.Unlock()
	if len(calls) != 3 {
		t.Fatalf("requests=%d, want the first step and one per guidance batch", len(calls))
	}
	first, second := promptText(calls[1]), promptText(calls[2])
	if !strings.Contains(first, guidance(0)) || !strings.Contains(first, guidance(queued-2)) || strings.Contains(first, guidance(queued-1)) {
		t.Fatalf("the first guided request should carry exactly one batch: %s", first)
	}
	if !strings.Contains(second, guidance(queued-1)) {
		t.Fatalf("the remainder did not join the next request: %s", second)
	}
}
func TestQueueOrder(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(text("First reply"), finish()), response(text("Second reply"), finish())}}
	f := newFixture(t, m)
	f.start()
	input := protocol.DefaultConversationInput()
	input.Text = "First"
	first := f.command("queue_turn", &protocol.CommandQueueTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: input}).Data.(protocol.QueuedTurn)
	input.Text = "Second"
	second := f.command("queue_turn", &protocol.CommandQueueTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: input}).Data.(protocol.QueuedTurn)
	if m.count() != 0 {
		t.Fatal("held queue executed")
	}
	f.command("start_queued_turn", &protocol.CommandStartQueuedTurnPayload{Turn: first.ID})
	f.waitRun(first.ID, protocol.ConversationStatusCompleted)
	if m.count() != 1 {
		t.Fatal("unready queue item executed")
	}
	f.command("start_queued_turn", &protocol.CommandStartQueuedTurnPayload{Turn: second.ID})
	f.waitRun(second.ID, protocol.ConversationStatusCompleted)
	var inputs []string
	for _, record := range f.state().Records {
		if record.Provenance.Author == "user" {
			inputs = append(inputs, record.Message().Content[0].Data.(*canonical.TextContent).Text)
		}
	}
	if !reflect.DeepEqual(inputs, []string{"First", "Second"}) {
		t.Fatalf("queue order=%v", inputs)
	}
	// A turn that is already running is not started again: its pending row
	// stays until the input is recorded, and a durable row forced back to
	// queued still gets no second owner.
	t.Run("running turn is not restarted", func(t *testing.T) {
		m := &scriptedModel{scripts: []script{response(text("Only reply"), finish())}}
		f := newFixture(t, m)
		entered, release := make(chan struct{}), make(chan struct{})
		var once, released sync.Once
		f.r.model = func(context.Context, model.Binding) (fantasy.LanguageModel, error) {
			held := false
			once.Do(func() { held = true })
			if held {
				close(entered)
				<-release
			}
			return m, nil
		}
		f.start()
		t.Cleanup(func() { released.Do(func() { close(release) }) })
		turn := f.submit("Once")
		<-entered
		request := protocol.NewRequest(f.node, protocol.Command{Kind: "start_queued_turn", Data: &protocol.CommandStartQueuedTurnPayload{Turn: turn}})
		err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			_, _, err := store.ExecuteAgentCommand(f.ctx, db, f.node, f.r.profile, f.node, request, f.r.clock.Now())
			return err
		})
		var refused *protocol.Fault
		if !errors.As(err, &refused) || refused.Code != protocol.ErrorCodeConflict || refused.Message != "turn input has already been consumed" {
			t.Fatalf("restart of a running turn = %v", err)
		}
		if run := f.waitRun(turn, protocol.ConversationStatusRunning); run.StartedMs == nil {
			t.Fatalf("refused restart changed the run: %+v", run)
		}
		if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			_, err := db.ExecContext(f.ctx, "UPDATE agent_runs SET ready=1,body=json_set(body,'$.status','queued') WHERE turn=?1", turn.String())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		f.r.Wake()
		f.waitRun(turn, protocol.ConversationStatusRunning)
		released.Do(func() { close(release) })
		f.waitRun(turn, protocol.ConversationStatusCompleted)
		f.r.Stop()
		inputs := 0
		for _, record := range f.state().Records {
			if record.Provenance.Author == "user" {
				inputs++
			}
		}
		if m.count() != 1 || inputs != 1 {
			t.Fatalf("requests=%d inputs=%d, want one of each", m.count(), inputs)
		}
	})
}
func TestStopSealsInterrupted(t *testing.T) {
	t.Parallel()
	partial := make(chan struct{})
	closed := make(chan struct{})
	m := &scriptedModel{scripts: []script{func(ctx context.Context, _ fantasy.Call, yield func(fantasy.StreamPart) bool) {
		defer close(closed)
		if !yield(text("Keep this partial")) {
			return
		}
		close(partial)
		<-ctx.Done()
	}}}
	f := newFixture(t, m)
	f.start()
	turn := f.submit("Task")
	select {
	case <-partial:
	case <-f.ctx.Done():
		t.Fatal("no partial")
	}
	f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
	f.waitRun(turn, protocol.ConversationStatusCancelled)
	select {
	case <-closed:
	default:
		t.Fatal("HTTP stream owner was not released")
	}
	state := f.state()
	mustHaveText(t, state.Records, "Keep this partial")
	for _, record := range state.Records {
		if message := record.Message(); message != nil && message.Role == canonical.Assistant && len(message.Content) > 0 {
			if message.Finish == nil || *message.Finish != canonical.Interrupted {
				t.Fatal("partial was not sealed interrupted")
			}
		}
	}
	if m.count() != 1 {
		t.Fatal("stopped model was replayed")
	}
	t.Run("steered foreground wait with a pending call", func(t *testing.T) {
		childStarted := make(chan struct{})
		var once sync.Once
		gated := objectTool("gated", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
			return ToolResult{Value: map[string]bool{"ok": true}}
		})
		gated.Approval = true
		steered := make(chan bool, 1)
		step := func(ctx context.Context, request fantasy.Call, yield func(fantasy.StreamPart) bool) {
			prompt, results := "", 0
			for _, message := range request.Prompt {
				for _, part := range message.Content {
					if value, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok {
						prompt += value.Text + "\n"
					}
					if part.GetType() == fantasy.ContentTypeToolResult {
						results++
					}
				}
			}
			switch {
			case !strings.Contains(prompt, "Parent task"):
				once.Do(func() { close(childStarted) })
				<-ctx.Done()
			case results == 0:
				_ = yield(call("spawn", "spawn_agent", `{"task":"Inspect the child scope","overlap":false}`)) && yield(finish())
			default:
				steered <- strings.Contains(prompt, "New direction")
				_ = yield(call("gated", "gated", `{}`)) && yield(finish())
			}
		}
		fixture := newFixture(t, &scriptedModel{scripts: []script{step, step, step}}, gated)
		fixture.start()
		turn := fixture.submit("Parent task")
		select {
		case <-childStarted:
		case <-fixture.ctx.Done():
			t.Fatal("foreground child did not start")
		}
		input := protocol.DefaultConversationInput()
		input.Text = "New direction"
		fixture.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: turn, ExpectedRevision: fixture.session.Revision, Message: input})
		select {
		case joined := <-steered:
			if !joined {
				t.Fatal("request after guidance carried neither the guidance nor the child result")
			}
		case <-fixture.ctx.Done():
			t.Fatal("guidance did not continue the waiting turn")
		}
		fixture.waitingApproval()
		fixture.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
		fixture.waitRun(turn, protocol.ConversationStatusCancelled)
		var order []string
		for _, record := range fixture.state().Records {
			if record.Kind == "operation" && record.Metadata.Runtime != nil && record.Metadata.Runtime.Notes != nil && len(record.Metadata.Runtime.Notes.CancelledSubagents) > 0 {
				order = append(order, "cancellation note")
			}
			if message := record.Message(); message != nil {
				for _, block := range message.Content {
					if value, ok := block.Data.(*canonical.ToolResponse); ok {
						order = append(order, "response "+value.ID)
					}
				}
			}
		}
		if !reflect.DeepEqual(order, []string{"response spawn", "response gated", "cancellation note"}) {
			t.Fatalf("stopped turn settlement=%v", order)
		}
	})
	t.Run("stop before worker registration", func(t *testing.T) {
		model := &scriptedModel{}
		fixture := newFixture(t, model)
		claimed, release := make(chan struct{}), make(chan struct{})
		publish := fixture.r.publish
		var once sync.Once
		fixture.r.publish = func() { once.Do(func() { close(claimed); <-release }); publish() }
		fixture.start()
		turn := fixture.submit("Task")
		select {
		case <-claimed:
		case <-fixture.ctx.Done():
			t.Fatal("claim did not commit")
		}
		// Force the stored stop directly while the publication callback is held.
		// Normal controller writes share that guard; this exercises the recheck
		// independently without waiting on the deliberately blocked publisher.
		err := fixture.db.Node.Write(fixture.ctx, func(db *sql.Conn) error {
			request := protocol.NewRequest(fixture.node, protocol.Command{Kind: "stop_turn", Data: &protocol.CommandStopTurnPayload{Turn: turn}})
			_, _, err := store.ExecuteAgentCommand(fixture.ctx, db, fixture.node, fixture.r.profile, fixture.node, request, fixture.r.clock.Now())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		close(release)
		fixture.waitRun(turn, protocol.ConversationStatusCancelled)
		if model.count() != 0 {
			t.Fatal("stopped claim started a model request")
		}
	})
}
func TestCommittedStopCleansCommandsAfterContextCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	run := protocol.ConversationRun{Turn: protocol.NewTurnID(), Session: protocol.NewSessionID(), Status: protocol.ConversationStatusStopping}
	var stopped []protocol.SessionID
	r := &Runtime{
		active:        map[protocol.TurnID]*execution{run.Turn: {ctx: ctx}},
		stopTransient: func(session protocol.SessionID) { stopped = append(stopped, session) },
	}
	unlock := r.LockPublication()
	defer unlock()
	r.StopCommitted(run)
	r.StopCommitted(run)
	if len(stopped) != 1 || stopped[0] != run.Session {
		t.Fatalf("committed stop did not clean its commands once: %v", stopped)
	}
}

func TestRestartNoReplay(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{}
	f := newFixture(t, m)
	turn := f.submit("Task")
	err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		inv, _, err := store.ClaimNext(f.ctx, db, f.r.clock.Now())
		if err != nil {
			return err
		}
		if inv == nil {
			return context.Canceled
		}
		_, _, err = store.AppendCanonical(f.ctx, db, f.session.ID, inputRecord(turn, inv.Message, f.r))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.r.Recover(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.start()
	run := f.waitRun(turn, protocol.ConversationStatusInterrupted)
	if run.Error == nil || run.Error.Code != protocol.ErrorCodeOutcomeUnknown || !strings.Contains(run.Error.Message, "not replayed") {
		t.Fatal("restart lost uncertainty")
	}
	if m.count() != 0 {
		t.Fatal("recovery replayed model")
	}
	t.Run("unanswered call does not reach the next request", func(t *testing.T) {
		m := &scriptedModel{scripts: []script{response(text("Second answer"), finish())}}
		f := newFixture(t, m)
		first := f.submit("First")
		// The process ended after the model's tool request committed and
		// before its result did.
		err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			inv, _, err := store.ClaimNext(f.ctx, db, f.r.clock.Now())
			if err != nil || inv == nil {
				return errors.Join(err, context.Canceled)
			}
			for _, record := range []canonical.Record{
				inputRecord(first, inv.Message, f.r),
				canonical.NewRecord(first, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Index: 0, Kind: "tool_request", Data: &canonical.ToolRequest{ID: "crashed", Name: "probe", Arguments: json.RawMessage(`{}`)}}), f.r.clock.Now()),
			} {
				if _, _, err = store.AppendCanonical(f.ctx, db, f.session.ID, record); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err = f.r.Recover(f.ctx); err != nil {
			t.Fatal(err)
		}
		f.start()
		f.waitRun(first, protocol.ConversationStatusInterrupted)
		f.waitRun(f.submit("Second"), protocol.ConversationStatusCompleted)
		for _, message := range m.calls[0].Prompt {
			for _, part := range message.Content {
				if part.GetType() == fantasy.ContentTypeToolCall || part.GetType() == fantasy.ContentTypeToolResult {
					t.Fatalf("request carried an unanswered call: %#v", part)
				}
			}
		}
	})
}
func TestCompactionAtThreshold(t *testing.T) {
	t.Parallel()
	configured := uint32(700)
	for _, row := range []struct {
		tokens     uint64
		percent    uint8
		configured *uint32
		want       bool
	}{{799, 80, nil, false}, {800, 80, nil, true}, {801, 80, nil, true}, {0, 80, nil, false}, {1000, 100, nil, false}, {1000, 0, nil, false}, {699, 80, &configured, false}, {700, 80, &configured, true}, {701, 80, &configured, true}} {
		t.Run(fmt.Sprintf("%d tokens at %d%% configured %t", row.tokens, row.percent, row.configured != nil), func(t *testing.T) {
			binding := model.Binding{Config: protocol.SessionConfig{Model: "fixture"}, Provider: protocol.ConversationProvider{Models: []protocol.ConversationModel{{ID: "fixture", Context: 1000, CompactionTokens: row.configured}}}}
			usage := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.Assistant), manualNow())
			usage.Message().Usage = &canonical.Usage{Total: &row.tokens}
			input := canonical.NewRecord(usage.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Hidden pending input")), manualNow())
			input.Metadata.Runtime = &canonical.Runtime{AgentVisible: false}
			// The reported total must belong to the last visible, non-assistant
			// message for the threshold to apply. A hidden pending message after
			// it contributes no tokens and cannot change the exact boundary.
			usage.Message().Role = canonical.User
			state := store.AgentState{Records: []canonical.Record{usage, input}}
			if got := shouldCompact(binding, state, store.CompactionPolicy{Percent: row.percent, UseDefault: true}); got != row.want {
				t.Fatalf("threshold=%v, want %v", got, row.want)
			}
		})
	}
	t.Run("output reserve reached before percentage", func(t *testing.T) {
		binding := model.Binding{Config: protocol.SessionConfig{Model: "fixture"}, Provider: protocol.ConversationProvider{Models: []protocol.ConversationModel{{ID: "fixture", Context: 200_000, Output: 64_000}}}}
		for tokens, want := range map[uint64]bool{103_700: false, 135_999: false, 136_000: true} {
			usage := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.User), manualNow())
			usage.Message().Usage = &canonical.Usage{Total: &tokens}
			if got := shouldCompact(binding, store.AgentState{Records: []canonical.Record{usage}}, store.CompactionPolicy{Percent: 80}); got != want {
				t.Errorf("threshold at %d = %v, want %v", tokens, got, want)
			}
		}
	})
	t.Run("unlisted model on an empty list", func(t *testing.T) {
		binding := model.Binding{Config: protocol.SessionConfig{Model: "fixture/unknown"}, Provider: protocol.ConversationProvider{Api: protocol.ConversationModelApiAnthropic}}
		if selected := capturedModel(binding); selected.Context != 128000 || selected.Tools {
			t.Fatalf("selected = %+v", selected)
		}
		for tokens, want := range map[uint64]bool{102399: false, 102400: true, 102401: true} {
			usage := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.User), manualNow())
			usage.Message().Usage = &canonical.Usage{Total: &tokens}
			if got := shouldCompact(binding, store.AgentState{Records: []canonical.Record{usage}}, store.CompactionPolicy{Percent: 80, UseDefault: true}); got != want {
				t.Fatalf("threshold at %d = %v, want %v", tokens, got, want)
			}
		}
	})
	t.Run("large window caps percentage at 400k whichever comes first", func(t *testing.T) {
		explicitHigh := uint32(600_000)
		cases := []struct {
			name       string
			percent    uint8
			configured *uint32
			tokens     uint64
			want       bool
		}{
			{"80% hits 400k cap below", 80, nil, 399_999, false},
			{"80% hits 400k cap at", 80, nil, 400_000, true},
			{"30% hits percent below", 30, nil, 314_999, false},
			{"30% hits percent at", 30, nil, 315_000, true},
			{"100% stays disabled on 1M window", 100, nil, 500_000, false},
			{"explicit model override above 400k below", 80, &explicitHigh, 599_999, false},
			{"explicit model override above 400k at", 80, &explicitHigh, 600_000, true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				binding := model.Binding{Config: protocol.SessionConfig{Model: "fixture-1m"}, Provider: protocol.ConversationProvider{Models: []protocol.ConversationModel{{ID: "fixture-1m", Context: 1_050_000, CompactionTokens: tc.configured}}}}
				usage := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.User), manualNow())
				tokens := tc.tokens
				usage.Message().Usage = &canonical.Usage{Total: &tokens}
				if got := shouldCompact(binding, store.AgentState{Records: []canonical.Record{usage}}, store.CompactionPolicy{Percent: tc.percent, UseDefault: true}); got != tc.want {
					t.Fatalf("threshold at %d = %v, want %v", tc.tokens, got, tc.want)
				}
			})
		}
	})
}
func manualNow() time.Time { return time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC) }

// A transient failure records its chosen backoff. The first retry is
// numbered 0, which shows no row, and the shown retries count to nine.
func TestTransientRetryRecord(t *testing.T) {
	t.Parallel()
	limited := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.RateLimited, Message: "slow down"}}
	f := newFixture(t, &scriptedModel{scripts: []script{response(limited), response(text("Done"), finish())}})
	f.start()
	turn := f.submit("Task")
	var delay time.Duration
	select {
	case wait := <-f.r.clock.(*manualClock).waits:
		delay = wait.duration
		if delay < 240*time.Millisecond || delay > 360*time.Millisecond {
			t.Fatalf("retry wait = %s", wait.duration)
		}
		close(wait.advance)
	case <-f.ctx.Done():
		t.Fatal("the failed request was not retried")
	}
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	var retries []protocol.ConversationRecoveryRetry
	for _, record := range f.state().Records {
		if execution := record.Metadata.Execution; execution != nil && execution.Retry != nil {
			if !record.Metadata.Runtime.UserVisible || record.Metadata.Runtime.AgentVisible {
				t.Fatal("retry record has the wrong audience")
			}
			retries = append(retries, *execution.Retry)
		}
	}
	if len(retries) != 1 || retries[0].Attempt != 0 || *retries[0].Limit != 9 || *retries[0].DelayMs != uint64(delay.Milliseconds()) || *retries[0].Code != "rate_limited" || *retries[0].Error != "slow down" {
		t.Fatalf("retries = %+v", retries)
	}
}

// A summary request that waits to be sent again records its retry as a main
// request does, once, and a turn stopped during the wait ends at once without
// a failure and without its compacting draft.
func TestSummaryRetryRecord(t *testing.T) {
	t.Parallel()
	overflow := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.ContextOverflow, Message: "context full"}}
	limited := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.RateLimited, Message: "slow down"}}
	summary := response(text(`{"user_intent":["Continue task"]}`), finish())
	compacting := func(f *engineFixture) int {
		reservation := f.r.feed.Reserve(f.session.ID, make(chan struct{}))
		defer reservation.Close()
		count := 0
		for _, draft := range reservation.Drafts {
			for _, part := range draft.Parts {
				if raw, _ := json.Marshal(part.Data); strings.Contains(string(raw), `"compacting"`) {
					count++
				}
			}
		}
		return count
	}
	// retries are the retry records of summary requests; observed counts every
	// observation of one, which a retry record is.
	summaries := func(f *engineFixture) (retries []protocol.ConversationRecoveryRetry, observed, failures int) {
		for _, record := range f.state().Records {
			if record.Metadata.Compaction != nil && record.Metadata.Compaction.Failure != nil {
				failures++
			}
			execution := record.Metadata.Execution
			if execution == nil || execution.Purpose == nil || *execution.Purpose != canonical.PurposeCompaction {
				continue
			}
			if execution.Observation != nil {
				observed++
			}
			if execution.Retry != nil {
				if !record.Metadata.Runtime.UserVisible || record.Metadata.Runtime.AgentVisible {
					t.Fatal("retry record has the wrong audience")
				}
				retries = append(retries, *execution.Retry)
			}
		}
		return retries, observed, failures
	}
	wait := func(f *engineFixture) clockWait {
		select {
		case wait := <-f.r.clock.(*manualClock).waits:
			if wait.duration < 240*time.Millisecond || wait.duration > 360*time.Millisecond {
				t.Fatalf("retry wait = %s", wait.duration)
			}
			return wait
		case <-f.ctx.Done():
			t.Fatal("the failed summary request was not retried")
		}
		return clockWait{}
	}
	t.Run("retried", func(t *testing.T) {
		f := newFixture(t, &scriptedModel{scripts: []script{response(overflow), response(limited), summary, response(text("Done"), finish())}})
		f.start()
		turn := f.submit("Task")
		waiting := wait(f)
		// The record is there during the wait, beside the compacting draft.
		retries, observed, _ := summaries(f)
		if len(retries) != 1 || retries[0].Attempt != 0 || *retries[0].Limit != 9 || *retries[0].DelayMs != uint64(waiting.duration.Milliseconds()) || *retries[0].Code != "rate_limited" || *retries[0].Error != "slow down" || observed != 1 {
			t.Fatalf("retries during the wait = %+v, %d observations", retries, observed)
		}
		if compacting(f) != 1 {
			t.Fatal("the compacting draft is not shown during the wait")
		}
		close(waiting.advance)
		f.waitRun(turn, protocol.ConversationStatusCompleted)
		// One observation per attempt: the retry record and the summary's own.
		retries, observed, failures := summaries(f)
		if len(retries) != 1 || observed != 2 || failures != 0 || compacting(f) != 0 {
			t.Fatalf("%d retries, %d observations, %d failures, %d drafts", len(retries), observed, failures, compacting(f))
		}
	})
	t.Run("failed after a retry", func(t *testing.T) {
		refused := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.Authentication, Message: "key revoked"}}
		f := newFixture(t, &scriptedModel{scripts: []script{response(overflow), response(limited), response(refused)}})
		f.start()
		turn := f.submit("Task")
		close(wait(f).advance)
		for {
			var run protocol.ConversationRun
			if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error { var err error; run, err = store.ReadAgentRun(f.ctx, db, turn); return err }); err != nil {
				t.Fatal(err)
			}
			if run.Status == protocol.ConversationStatusFailed {
				break
			}
			select {
			case <-f.changed:
			case <-f.ctx.Done():
				t.Fatalf("waiting for the failed run: %+v", run)
			}
		}
		// The retried attempt, the refused attempt and one failure.
		retries, observed, failures := summaries(f)
		if len(retries) != 1 || observed != 2 || failures != 1 || compacting(f) != 0 {
			t.Fatalf("%d retries, %d observations, %d failures, %d drafts", len(retries), observed, failures, compacting(f))
		}
	})
	t.Run("stopped during the wait", func(t *testing.T) {
		m := &scriptedModel{scripts: []script{response(overflow), response(limited)}}
		f := newFixture(t, m)
		f.start()
		turn := f.submit("Task")
		wait(f) // never advanced: the stop alone ends the wait
		f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
		f.waitRun(turn, protocol.ConversationStatusCancelled)
		retries, observed, failures := summaries(f)
		if len(retries) != 1 || observed != 1 || failures != 0 || m.count() != 2 {
			t.Fatalf("%d retries, %d observations, %d failures, %d requests", len(retries), observed, failures, m.count())
		}
		if compacting(f) != 0 {
			t.Fatal("the stopped turn left its compacting draft")
		}
	})
}
func TestReactiveCompactionAtMostTwo(t *testing.T) {
	t.Parallel()
	overflow := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &fantasy.ProviderError{
		StatusCode: 413, ResponseBody: []byte(`{"error":{"code":"context_length_exceeded","message":"Context is full"}}`),
	}}
	summary := response(text(`{"user_intent":["Continue task"],"pending_tasks":["Finish"]}`), finish())
	provisional := response(text("Discarded attempt output"), overflow)
	m := &scriptedModel{scripts: []script{
		provisional, response(text("First partial evidence"), overflow), summary,
		provisional, response(text("Second partial evidence"), overflow), summary,
		provisional, response(text("Third partial evidence"), overflow),
	}}
	f := newFixture(t, m)
	advanceRetryWaits(t, f)
	f.start()
	turn := f.submit("Task")
	f.waitRun(turn, protocol.ConversationStatusFailed)
	if m.count() != 8 {
		t.Fatalf("reactive request count=%d", m.count())
	}
	if n := f.readQuery("SELECT count(*) FROM agent_events WHERE json_extract(body,'$.kind')='compaction'"); n != 2 {
		t.Fatalf("compactions=%d", n)
	}
	if records, _ := json.Marshal(f.state().Records); strings.Contains(string(records), "Discarded attempt output") {
		t.Fatal("HTTP resend committed provisional output")
	}
}

func TestReactiveCompactionStopsWithoutNewMaterial(t *testing.T) {
	t.Parallel()
	overflow := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.ContextOverflow, Message: "context full"}}
	summary := response(text(`{"user_intent":["Continue task"]}`), finish())
	m := &scriptedModel{scripts: []script{response(overflow), summary, response(overflow)}}
	f := newFixture(t, m)
	f.start()
	f.waitRun(f.submit("Task"), protocol.ConversationStatusFailed)
	if m.count() != 3 {
		t.Fatalf("requests = %d, want two main attempts and one useful summary", m.count())
	}
	if count := f.readQuery("SELECT count(*) FROM agent_events WHERE json_extract(body,'$.kind')='compaction'"); count != 1 {
		t.Fatalf("compactions = %d, want no repeated compaction of the same handoff", count)
	}
}

func TestThresholdCompactionSkipsWhenAllHistoryIsRetained(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(call("probe", "probe", `{}`), finish()), response(text("Done"), finish())}}
	probe := objectTool("probe", true, true, func(context.Context, canonical.ToolRequest) ToolResult {
		return ToolResult{Value: "Tool completed"}
	})
	f := newFixture(t, m, probe)
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(f.ctx, "UPDATE providers SET body=json_set(body,'$.provider.models[0].compaction_tokens',200)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.start()
	f.waitRun(f.submit(strings.Repeat("Retain this exact requirement. ", 100)), protocol.ConversationStatusCompleted)
	if m.count() != 2 {
		t.Fatalf("requests = %d, want two main requests without a redundant summary", m.count())
	}
	if count := f.readQuery("SELECT count(*) FROM agent_events WHERE json_extract(body,'$.kind')='compaction'"); count != 0 {
		t.Fatalf("compactions = %d, want no summary without a compressible prefix", count)
	}
	mustHaveText(t, f.state().Records, "Done")
}

func TestThresholdCompactionKeepsReactiveRecoveryBounded(t *testing.T) {
	t.Parallel()
	overflow := response(text("New partial evidence"), fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.ContextOverflow, Message: "context full"}})
	summary := response(text(`{"user_intent":["Continue task"]}`), finish())
	m := &scriptedModel{scripts: []script{overflow, summary, overflow, summary, overflow}}
	f := newFixture(t, m)
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(f.ctx, "UPDATE providers SET body=json_set(body,'$.provider.models[0].compaction_tokens',200)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.start()
	f.waitRun(f.submit(strings.Repeat("Retain this exact requirement. ", 100)), protocol.ConversationStatusFailed)
	if m.count() != 5 {
		t.Fatalf("requests = %d, want two reactive summaries and three main requests", m.count())
	}
	if count := f.readQuery("SELECT count(*) FROM agent_events WHERE json_extract(body,'$.kind')='compaction'"); count != 2 {
		t.Fatalf("compactions = %d, want exactly two reactive summaries", count)
	}
}

func TestCompactionKeepsPendingAttachmentsWithoutReadingOldOnes(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Read the old note. "+strings.Repeat("Older completed evidence. ", 2000)), finish()),
		response(text(`{"user_intent":["Read the pending attachment"]}`), finish()),
		response(text("Read the pending note"), finish()),
	}}
	f := newFixture(t, m)
	attachments := map[protocol.AttachmentID]protocol.Attachment{}
	contents := map[protocol.AttachmentID]string{}
	reads := map[protocol.AttachmentID]int{}
	for _, name := range []string{"old", "pending"} {
		attachment := protocol.DefaultAttachment()
		attachment.ID = protocol.NewAttachmentID()
		attachment.Spec.Worktree = f.session.Worktree
		attachment.Spec.Name, attachment.Spec.MediaType = name+".txt", "text/plain"
		contents[attachment.ID] = name + " attachment body"
		attachment.Spec.Size = uint64(len(contents[attachment.ID]))
		attachments[attachment.ID] = attachment
		if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			return store.InsertAttachment(f.ctx, db, f.node, attachment)
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.r.attachment = func(_ context.Context, _ protocol.TurnID, id protocol.AttachmentID) (protocol.Attachment, bool, error) {
		return attachments[id], true, nil
	}
	f.r.attachmentBytes = func(_ context.Context, attachment protocol.Attachment) ([]byte, error) {
		reads[attachment.ID]++
		return []byte(contents[attachment.ID]), nil
	}
	submit := func(name, text string) {
		t.Helper()
		input := protocol.DefaultConversationInput()
		input.Text = text
		for id, attachment := range attachments {
			if attachment.Spec.Name == name+".txt" {
				input.Attachments = []protocol.AttachmentID{id}
			}
		}
		queued := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: input}).Data.(protocol.QueuedTurn)
		f.waitRun(queued.ID, protocol.ConversationStatusCompleted)
	}
	f.start()
	submit("old", "Read this note")
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(f.ctx, "UPDATE providers SET body=json_set(body,'$.provider.models[0].compaction_tokens',200)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	submit("pending", strings.Repeat("Inspect the newly attached note. ", 100))
	if m.count() != 3 {
		t.Fatalf("requests = %d, want main, summary, main", m.count())
	}
	for id, count := range reads {
		if count != 1 {
			t.Errorf("attachment %s read %d times", attachments[id].Spec.Name, count)
		}
	}
	if len(reads) != 2 {
		t.Fatalf("read %d attachments, want both", len(reads))
	}
	var summaryText, mainText strings.Builder
	for i, request := range m.calls[1:] {
		for _, message := range request.Prompt {
			for _, part := range message.Content {
				if value, ok := part.(fantasy.TextPart); ok {
					if i == 0 {
						summaryText.WriteString(value.Text)
					} else {
						mainText.WriteString(value.Text)
					}
				}
			}
		}
	}
	if !strings.Contains(summaryText.String(), attachmentPrefix) || strings.Contains(summaryText.String(), "attachment body") {
		t.Fatal("summary lost attachment references or included attachment contents")
	}
	if !strings.Contains(mainText.String(), "pending attachment body") || strings.Contains(mainText.String(), "old attachment body") {
		t.Fatal("the next main request lost pending attachment content or retained old content")
	}
}

func TestCompactionKeepsRecords(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(text("Original answer"), finish()), response(text(`{"user_intent":["Task"],"files":[{"path":"a.go","summary":"pending"}]}`), finish())}}
	f := newFixture(t, m)
	f.start()
	f.waitRun(f.submit("Original question"), protocol.ConversationStatusCompleted)
	before := f.readQuery("SELECT count(*) FROM agent_events")
	output := f.command("compact_context", &protocol.CommandCompactContextPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision})
	turn := output.Data.(protocol.QueuedTurn).ID
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	state := f.state()
	mustHaveText(t, state.Records, "Original question")
	mustHaveText(t, state.Records, "Original answer")
	if f.readQuery("SELECT count(*) FROM agent_events") <= before {
		t.Fatal("compaction removed immutable records")
	}
	for _, record := range state.Records {
		if record.Kind == "compaction" {
			raw, err := json.Marshal(record)
			if err != nil || !strings.Contains(string(raw), `"boundary"`) {
				t.Fatal("compaction boundary missing")
			}
			return
		}
	}
	t.Fatal("no compaction record")
}

func TestOrphanToolResultDoesNotSuppressCurrentEvidence(t *testing.T) {
	t.Parallel()
	page := map[string]any{"kind": "file_lines", "data": map[string]any{"path": "fixture.go", "lines": []any{map[string]any{"number": 1, "text": "first line\n"}}, "size": 11, "revision": "file-revision", "offset": 0, "truncated": false}}
	result := ToolResult{Value: page}
	m := &scriptedModel{scripts: []script{response(text("Earlier reply"), finish()), response(call("current", "read_file", `{}`), finish()), response(text("Done"), finish())}}
	f := newFixture(t, m, objectTool("read_file", true, true, func(context.Context, canonical.ToolRequest) ToolResult { return result }))
	f.start()
	previous := f.submit("Earlier task")
	f.waitRun(previous, protocol.ConversationStatusCompleted)
	orphan := canonical.NewRecord(previous, "message", canonical.NewMessage(canonical.User, responseBlock(0, canonical.ToolRequest{ID: "orphan", Name: "read_file"}, result)), f.r.clock.Now())
	if err := f.r.save(f.ctx, f.session.ID, orphan); err != nil {
		t.Fatal(err)
	}
	f.waitRun(f.submit("Read the file"), protocol.ConversationStatusCompleted)
	if m.count() != 3 {
		t.Fatalf("requests = %d, want 3", m.count())
	}
	var evidence string
	for _, message := range m.calls[2].Prompt {
		for _, part := range message.Content {
			if result, ok := part.(fantasy.ToolResultPart); ok && result.ToolCallID == "current" {
				evidence = result.Output.(fantasy.ToolResultOutputContentText).Text
			}
		}
	}
	if !strings.Contains(evidence, "first line") || strings.Contains(evidence, "are unchanged") {
		t.Fatalf("current evidence = %q", evidence)
	}
}

func TestSystemPromptByteStable(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(text("First"), finish()), response(text("Second"), finish())}}
	f := newFixture(t, m)
	f.start()
	f.waitRun(f.submit("One"), protocol.ConversationStatusCompleted)
	f.waitRun(f.submit("Two"), protocol.ConversationStatusCompleted)
	m.mu.Lock()
	defer m.mu.Unlock()
	first := m.calls[0].Prompt[0].Content[0].(fantasy.TextPart).Text
	second := m.calls[1].Prompt[0].Content[0].(fantasy.TextPart).Text
	if first != second {
		t.Fatal("system prompt changed across turns")
	}
	if strings.Contains(first, "Session environment") || strings.Contains(first, "Session title") {
		t.Fatal("dynamic turn state entered the system prompt")
	}
}
func TestTurnSettlement(t *testing.T) {
	t.Parallel()
	t.Run("stop closes the pending question as cancelled", func(t *testing.T) {
		m := &scriptedModel{scripts: []script{response(call("ask", "ask_user", `{"prompt":"Choose","input":{"kind":"choice","options":["First (Recommended)","Second"],"multiple":false}}`), finish())}}
		f := newFixture(t, m)
		f.start()
		turn := f.submit("Task")
		question := f.waitingQuestion()
		f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
		f.waitRun(turn, protocol.ConversationStatusCancelled)
		var after protocol.ConversationQuestion
		if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
			var err error
			after, err = store.ReadQuestion(f.ctx, db, question.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if after.State.Kind != "cancelled" {
			t.Fatalf("stopped question=%+v", after.State)
		}
		if f.readQuery("SELECT unread FROM session_attention WHERE session='"+f.session.ID.String()+"' UNION ALL SELECT 0 LIMIT 1") != 0 {
			t.Fatal("a stopped turn raised attention")
		}
	})
	t.Run("failed finishing write is repeated", func(t *testing.T) {
		m := &scriptedModel{scripts: []script{response(text("Answer"), finish())}}
		f := newFixture(t, m)
		// The store refuses the terminal write until the trigger is dropped.
		if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			_, err := db.ExecContext(f.ctx, "CREATE TRIGGER refuse_finish BEFORE UPDATE OF body ON agent_runs WHEN json_extract(NEW.body,'$.status')='completed' BEGIN SELECT RAISE(ABORT,'injected storage failure'); END")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		f.start()
		turn := f.submit("Task")
		timer := f.r.clock.(*manualClock)
		for range 2 {
			select {
			case wait := <-timer.waits:
				if wait.duration != settlementRetry {
					t.Fatalf("settlement wait=%s", wait.duration)
				}
				close(wait.advance)
			case <-f.ctx.Done():
				t.Fatal("the failed finishing write was not repeated")
			}
		}
		var run protocol.ConversationRun
		if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			var err error
			if run, err = store.ReadAgentRun(f.ctx, db, turn); err != nil {
				return err
			}
			_, err = db.ExecContext(f.ctx, "DROP TRIGGER refuse_finish")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if run.Status != protocol.ConversationStatusRunning {
			t.Fatalf("unsettled run is %s", run.Status)
		}
		// An attempt that began before the trigger was dropped waits once more.
		settled := make(chan struct{})
		defer close(settled)
		go func() {
			for {
				select {
				case wait := <-timer.waits:
					close(wait.advance)
				case <-settled:
					return
				}
			}
		}()
		f.waitRun(turn, protocol.ConversationStatusCompleted)
		if m.count() != 1 {
			t.Fatal("repeated settlement replayed the model")
		}
	})
}

func TestTurnEndHookStatus(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name    string
		scripts []script
		status  protocol.ConversationStatus
		want    []string
	}{
		{"completed turn", []script{response(text("Done"), finish())}, protocol.ConversationStatusCompleted, []string{"completed"}},
		{"failed turn", []script{response(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.InvalidResponse, Message: "fixture failure"}})}, protocol.ConversationStatusFailed, []string{"failed"}},
		{"stopped turn", nil, protocol.ConversationStatusCancelled, nil},
	} {
		t.Run(row.name, func(t *testing.T) {
			started := make(chan struct{}, 1)
			scripts := row.scripts
			if scripts == nil {
				scripts = []script{func(ctx context.Context, _ fantasy.Call, yield func(fantasy.StreamPart) bool) {
					started <- struct{}{}
					<-ctx.Done()
				}}
			}
			f := newFixture(t, &scriptedModel{scripts: scripts})
			var mu sync.Mutex
			var statuses []string
			f.r.hooksForTurn = func(ctx context.Context, inv *store.AgentInvocation) HookBinding {
				return hooks.New(hooks.Capture{
					Admitted: true,
					Turn:     inv.Run.Turn,
					Stop:     ctx,
					Settings: protocol.HooksSettings{Enabled: true, TurnEnd: &protocol.HooksScript{Enabled: true, Command: "fixture", TimeoutMs: 1000}},
					Claim:    func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
					Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
						return nil
					},
					Launch: func(_ context.Context, _ string, _ uint64, environment map[string]string, _ string) (protocol.ProcessCompletion, error) {
						mu.Lock()
						statuses = append(statuses, environment["SAILRY_HOOK_STATUS"])
						mu.Unlock()
						return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}}, nil
					},
				})
			}
			f.start()
			turn := f.submit("Initial")
			if row.scripts == nil {
				select {
				case <-started:
				case <-f.ctx.Done():
					t.Fatal("model step did not start")
				}
				f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
			}
			f.waitRun(turn, row.status)
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(statuses, row.want) {
				t.Fatalf("turn end hook statuses %v, want %v", statuses, row.want)
			}
		})
	}
}

func TestGuidanceBatch(t *testing.T) {
	t.Parallel()
	// prompt returns the user inputs of one model request, in order, leaving
	// out the context the engine adds around them.
	prompt := func(request fantasy.Call) []string {
		sent := map[string]bool{"Initial": true, "One": true, "Two": true, "Three": true, "Four": true}
		var out []string
		for _, message := range request.Prompt {
			if message.Role != fantasy.MessageRoleUser {
				continue
			}
			for _, part := range message.Content {
				if value, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok && sent[value.Text] {
					out = append(out, value.Text)
				}
			}
		}
		return out
	}
	guide := func(f *engineFixture, turn protocol.TurnID, value string) protocol.TurnID {
		input := protocol.DefaultConversationInput()
		input.Text = value
		return f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: turn, ExpectedRevision: f.session.Revision, Message: input}).Data.(protocol.QueuedTurn).ID
	}
	started := func(t *testing.T, f *engineFixture, requests <-chan fantasy.Call) fantasy.Call {
		t.Helper()
		select {
		case request := <-requests:
			return request
		case <-f.ctx.Done():
			t.Fatal("model step did not start")
			return fantasy.Call{}
		}
	}
	t.Run("pending guidance joins one model step", func(t *testing.T) {
		requests := make(chan fantasy.Call, 3)
		gateStarted := make(chan int, 2)
		first, second := make(chan struct{}), make(chan struct{})
		var gateCount atomic.Int32
		gate := objectTool("gate", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
			n := int(gateCount.Add(1))
			gateStarted <- n
			if n == 1 {
				<-first
			} else {
				<-second
			}
			return ToolResult{Value: "ok"}
		})
		observe := func(reply script) script {
			return func(ctx context.Context, request fantasy.Call, yield func(fantasy.StreamPart) bool) {
				requests <- request
				reply(ctx, request, yield)
			}
		}
		m := &scriptedModel{scripts: []script{
			observe(response(call("g1", "gate", `{}`), finish())),
			observe(response(call("g2", "gate", `{}`), finish())),
			observe(response(text("Done"), finish())),
		}}
		f := newFixture(t, m, gate)
		f.start()
		turn := f.submit("Initial")
		started(t, f, requests)
		select {
		case <-gateStarted:
		case <-f.ctx.Done():
			t.Fatal("first gate did not start")
		}
		guided := []protocol.TurnID{guide(f, turn, "One"), guide(f, turn, "Two"), guide(f, turn, "Three")}
		close(first)
		if got := prompt(started(t, f, requests)); !reflect.DeepEqual(got, []string{"Initial", "One", "Two", "Three"}) {
			t.Fatalf("second request carried %v", got)
		}
		select {
		case <-gateStarted:
		case <-f.ctx.Done():
			t.Fatal("second gate did not start")
		}
		// Guidance sent after the batch was taken joins the next step.
		late := guide(f, turn, "Four")
		close(second)
		f.waitRun(turn, protocol.ConversationStatusCompleted)
		if m.count() != 3 {
			t.Fatalf("requests=%d", m.count())
		}
		m.mu.Lock()
		last := prompt(m.calls[2])
		m.mu.Unlock()
		if !reflect.DeepEqual(last, []string{"Initial", "One", "Two", "Three", "Four"}) {
			t.Fatalf("third request carried %v", last)
		}
		// Each input stays its own record under its own turn.
		var owners []protocol.TurnID
		for _, record := range f.state().Records {
			if record.Provenance.Author == "user" {
				owners = append(owners, record.Turn)
			}
		}
		if !reflect.DeepEqual(owners, append([]protocol.TurnID{turn}, append(guided, late)...)) {
			t.Fatalf("input records belong to %v", owners)
		}
		for _, id := range append(guided, late) {
			if run := f.waitRun(id, protocol.ConversationStatusCompleted); run.Joined == nil || *run.Joined != turn {
				t.Fatal("guidance was not joined to its turn")
			}
		}
	})
	t.Run("guidance outliving a failed turn starts one turn", func(t *testing.T) {
		closing, release := make(chan struct{}), make(chan struct{})
		var closed atomic.Int32
		gate := objectTool("close_gate", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
			return ToolResult{Value: "ok"}
		})
		gate.Close = func() error {
			if closed.Add(1) == 1 {
				close(closing)
				<-release
			}
			return nil
		}
		failing := response(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.InvalidResponse, Message: "fixture failure"}})
		m := &scriptedModel{scripts: []script{failing, response(text("Handled together"), finish())}}
		f := newFixture(t, m, gate)
		f.start()
		turn := f.submit("Initial")
		select {
		case <-closing:
		case <-f.ctx.Done():
			t.Fatal("failed turn did not reach cleanup")
		}
		guided := []protocol.TurnID{guide(f, turn, "One"), guide(f, turn, "Two"), guide(f, turn, "Three")}
		close(release)
		// The failed step takes no guidance; the queue keeps running and the
		// three inputs start a single turn.
		f.waitRun(guided[0], protocol.ConversationStatusCompleted)
		if run := f.waitRun(turn, protocol.ConversationStatusFailed); run.Error == nil {
			t.Fatal("failed turn lost its error")
		}
		if m.count() != 2 {
			t.Fatalf("requests=%d", m.count())
		}
		m.mu.Lock()
		got := prompt(m.calls[1])
		m.mu.Unlock()
		if !reflect.DeepEqual(got, []string{"Initial", "One", "Two", "Three"}) {
			t.Fatalf("successor request carried %v", got)
		}
		for _, id := range guided[1:] {
			if run := f.waitRun(id, protocol.ConversationStatusCompleted); run.Joined == nil || *run.Joined != guided[0] {
				t.Fatal("outlived guidance was answered on its own")
			}
		}
	})
}

// TestGuidanceBatchOverflow covers a batch of guidance that overfills the
// context: the turn compacts and retries like any other overflow, fails on a
// context_overflow step when that cannot recover, and loses nothing. Joined inputs
// stay whole in history under their own turns; input sent while the failed last
// attempt settles goes back to the queue whole and starts its own turn.
func TestGuidanceBatchOverflow(t *testing.T) {
	t.Parallel()
	one, two, three := strings.Repeat("one ", 500), strings.Repeat("two ", 500), strings.Repeat("three ", 500)
	carried := func(request fantasy.Call) []string {
		var out []string
		for _, message := range request.Prompt {
			if message.Role != fantasy.MessageRoleUser {
				continue
			}
			for _, part := range message.Content {
				if value, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok {
					switch value.Text {
					case one:
						out = append(out, "one")
					case two:
						out = append(out, "two")
					case three:
						out = append(out, "three")
					}
				}
			}
		}
		return out
	}
	guide := func(f *engineFixture, turn protocol.TurnID, value string) protocol.TurnID {
		input := protocol.DefaultConversationInput()
		input.Text = value
		return f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: turn, ExpectedRevision: f.session.Revision, Message: input}).Data.(protocol.QueuedTurn).ID
	}
	firstStarted, first := make(chan struct{}), make(chan struct{})
	closing, second := make(chan struct{}), make(chan struct{})
	var closed atomic.Int32
	gate := objectTool("overflow_gate", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
		close(firstStarted)
		<-first
		return ToolResult{Value: "ok"}
	})
	gate.Close = func() error {
		if closed.Add(1) == 1 {
			close(closing)
			<-second
		}
		return nil
	}
	overflow := fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.ContextOverflow, Message: "context full"}}
	summary := response(text(`{"user_intent":["Continue task"],"pending_tasks":["Finish"]}`), finish())
	m := &scriptedModel{scripts: []script{
		response(call("g1", "overflow_gate", `{}`), finish()),
		response(text("First partial evidence"), overflow), summary, response(text("Second partial evidence"), overflow), summary, response(overflow),
		response(text("Answered"), finish()),
	}}
	f := newFixture(t, m, gate)
	f.start()
	turn := f.submit("Initial")
	select {
	case <-firstStarted:
	case <-f.ctx.Done():
		t.Fatal("overflow gate did not start")
	}
	joined := []protocol.TurnID{guide(f, turn, one), guide(f, turn, two)}
	close(first)
	// Both recoveries are spent and the final overflow has failed; guidance
	// arriving before settlement has no boundary left to join at.
	select {
	case <-closing:
	case <-f.ctx.Done():
		t.Fatal("failed overflow turn did not reach cleanup")
	}
	late := guide(f, turn, three)
	close(second)
	failed := f.waitRun(turn, protocol.ConversationStatusFailed)
	// The run's fault is a protocol code whose detail states the overflow;
	// the failed step's record names it too.
	if failed.Error == nil || failed.Error.Code != protocol.ErrorCodeUnavailable {
		t.Fatalf("turn error = %+v", failed.Error)
	}
	if encoded, err := json.Marshal(failed.Error.Details); err != nil || !strings.Contains(string(encoded), `"reason":"request"`) || !strings.Contains(string(encoded), `"context_overflow":true`) {
		t.Fatalf("turn error details = %s, %v", encoded, err)
	}
	// The run list, which a package reads, tells the overflow from an outage.
	var listed protocol.Output
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		listed, err = store.ReadAgentCommand(f.ctx, db, f.node, protocol.Command{Kind: "read_conversation_runs", Data: &protocol.CommandReadConversationRunsPayload{Session: f.session.ID, Limit: 100}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, run := range listed.Data.(protocol.ConversationRunsPage).Runs {
		if run.ContextOverflow != (run.Turn == turn) {
			t.Fatalf("run %s context_overflow = %v", run.Turn, run.ContextOverflow)
		}
	}
	if n := f.readQuery("SELECT count(*) FROM agent_events WHERE json_extract(body,'$.kind')='compaction'"); n != 2 {
		t.Fatalf("compactions=%d", n)
	}
	// Joined inputs are whole records of their own turns.
	for _, id := range joined {
		if run := f.waitRun(id, protocol.ConversationStatusCompleted); run.Joined == nil || *run.Joined != turn {
			t.Fatal("guidance was not joined to its turn")
		}
	}
	// The input that had not joined is an ordinary item again and runs whole.
	if run := f.waitRun(late, protocol.ConversationStatusCompleted); run.Joined != nil {
		t.Fatal("late guidance joined the failed turn")
	}
	if m.count() != 7 {
		t.Fatalf("requests=%d", m.count())
	}
	m.mu.Lock()
	batch, last := carried(m.calls[1]), carried(m.calls[6])
	recovered := [][]string{carried(m.calls[3]), carried(m.calls[5])}
	m.mu.Unlock()
	// The whole batch reached the model: nothing was cut to make it fit.
	if !reflect.DeepEqual(batch, []string{"one", "two"}) {
		t.Fatalf("overflowing request carried %v", batch)
	}
	for i, inputs := range recovered {
		if !reflect.DeepEqual(inputs, batch) {
			t.Errorf("recovery %d carried %v, want all pending inputs %v", i+1, inputs, batch)
		}
	}
	if len(last) == 0 || last[len(last)-1] != "three" {
		t.Fatalf("late guidance request carried %v", last)
	}
	state := f.state()
	owners := map[string]protocol.TurnID{}
	for _, record := range state.Records {
		if message := record.Message(); message != nil && record.Provenance.Author == "user" {
			for _, block := range message.Content {
				if value, ok := block.Data.(*canonical.TextContent); ok {
					owners[value.Text] = record.Turn
				}
			}
		}
	}
	if owners[one] != joined[0] || owners[two] != joined[1] || owners[three] != late {
		t.Fatal("an input was shortened or recorded under another turn")
	}
	code := ""
	for _, record := range state.Records {
		if message := record.Message(); message != nil && record.Turn == turn && message.Error != nil && message.Error.Code != nil {
			code = *message.Error.Code
		}
	}
	if code != "context_overflow" {
		t.Fatalf("failed step code = %q", code)
	}
}

func TestTurnPhases(t *testing.T) {
	t.Parallel()
	t.Run("an excluded wait removes only its owner's time", func(t *testing.T) {
		micros := func(value *uint64) uint64 {
			if value == nil {
				t.Fatal("a phase is unknown")
			}
			return *value
		}
		result := reducePhases(100, []timelineSpan{
			{0, 20, phaseWaiting, ""},
			{20, 40, phaseOutput, ""},
			{40, 90, phaseTool, "first"},
			{50, 90, phaseTool, "second"},
			{60, 80, phaseExcluded, "second"},
		})
		got := [5]uint64{micros(result.ActiveUs), micros(result.WaitingUs), micros(result.OutputUs), micros(result.ToolsUs), micros(result.OtherUs)}
		if got != [5]uint64{100, 20, 20, 50, 10} {
			t.Fatalf("active, waiting, output, tools, other = %v", got)
		}
		waiting := reducePhases(100, []timelineSpan{{0, 100, phaseTool, "call"}, {20, 80, phaseExcluded, "call"}})
		if micros(waiting.ActiveUs) != 40 || micros(waiting.ToolsUs) != 40 {
			t.Fatalf("a waiting tool is active for %d and runs for %d", micros(waiting.ActiveUs), micros(waiting.ToolsUs))
		}
	})
	t.Run("a finished turn stores its phases for the session's statistics", func(t *testing.T) {
		var timer *manualClock
		read := objectTool("read", true, false, func(context.Context, canonical.ToolRequest) ToolResult {
			timer.Now()
			return ToolResult{Value: map[string]bool{"ok": true}}
		})
		write := objectTool("write", false, false, func(context.Context, canonical.ToolRequest) ToolResult {
			return ToolResult{Value: map[string]bool{"ok": true}}
		})
		write.Approval = true
		m := &scriptedModel{scripts: []script{
			response(text("Reading"), call("read", "read", `{}`), call("write", "write", `{}`), finish()),
			response(text("Done"), finish()),
		}}
		f := newFixture(t, m, read, write)
		timer = f.r.clock.(*manualClock)
		f.start()
		turn := f.submit("Task")
		f.waitingApproval()
		// Nobody decides: the two minutes the turn waits are not its work.
		select {
		case wait := <-timer.waits:
			close(wait.advance)
		case <-f.ctx.Done():
			t.Fatal("no approval deadline")
		}
		f.waitRun(turn, protocol.ConversationStatusCompleted)
		var statistics protocol.ConversationStatistics
		err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
			var err error
			statistics, err = store.ReadAgentStatistics(f.ctx, db, f.session.ID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		phases := statistics.Observations.Phases
		if phases.ActiveUs == nil || phases.WaitingUs == nil || phases.OutputUs == nil || phases.ToolsUs == nil || phases.OtherUs == nil {
			t.Fatalf("the finished turn left unknown phases: %+v", phases)
		}
		if *phases.WaitingUs == 0 || *phases.OutputUs == 0 || *phases.ToolsUs == 0 {
			t.Fatalf("waiting %d, output %d, tools %d: each took time", *phases.WaitingUs, *phases.OutputUs, *phases.ToolsUs)
		}
		if sum := *phases.WaitingUs + *phases.OutputUs + *phases.ToolsUs + *phases.OtherUs; sum != *phases.ActiveUs {
			t.Fatalf("the phases add up to %d of %d active", sum, *phases.ActiveUs)
		}
		if limit := uint64((120 * time.Second).Microseconds()); *phases.ActiveUs >= limit {
			t.Fatalf("the active time %d includes the wait for a decision", *phases.ActiveUs)
		}
		for _, record := range f.state().Records {
			if record.Metadata.Execution != nil && record.Metadata.Execution.Phases != nil &&
				(record.Metadata.Runtime == nil || record.Metadata.Runtime.UserVisible || record.Metadata.Runtime.AgentVisible) {
				t.Fatalf("the phases record is visible: %+v", record.Metadata.Runtime)
			}
		}
	})
}

func TestRestartPreservesAdmittedToolWithUnconfirmedResult(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(text("Checked"), finish())}}
	f := newFixture(t, m)
	first := f.submit("Task")
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		now := f.r.clock.Now()
		inv, _, err := store.ClaimNext(f.ctx, db, now)
		if err != nil || inv == nil {
			return errors.Join(err, context.Canceled)
		}
		call := canonical.ToolRequest{ID: "writing", Name: "probe", Arguments: json.RawMessage(`{}`)}
		for _, record := range []canonical.Record{
			inputRecord(first, inv.Message, f.r),
			canonical.NewRecord(first, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now),
			f.r.executableRecord(&execution{inv: inv}, call, true),
		} {
			if _, _, err = store.AppendCanonical(f.ctx, db, f.session.ID, record); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.r.Recover(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	f.start()
	f.waitRun(first, protocol.ConversationStatusInterrupted)
	if m.count() != 0 {
		t.Fatal("replayed on restart")
	}
	f.waitRun(f.submit("Continue"), protocol.ConversationStatusCompleted)
	var calls, results int
	for _, message := range m.calls[0].Prompt {
		for _, part := range message.Content {
			switch part.GetType() {
			case fantasy.ContentTypeToolCall:
				calls++
			case fantasy.ContentTypeToolResult:
				results++
				if !strings.Contains(fmt.Sprint(part), "inspect the original operation") {
					t.Fatalf("missing verification instruction: %v", part)
				}
			}
		}
	}
	if calls != 1 || results != 1 || m.count() != 1 {
		t.Fatalf("next request saw %d calls, %d results, %d requests", calls, results, m.count())
	}
}
