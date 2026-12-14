package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/hooks"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func delegationFixture(t *testing.T, models ...*scriptedModel) (*engineFixture, *execution) {
	t.Helper()
	language := &scriptedModel{}
	if len(models) > 0 {
		language = models[0]
	}
	f := newFixture(t, language)
	turn := f.submit("Delegate bounded work")
	var inv *store.AgentInvocation
	err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		var err error
		inv, _, err = store.ClaimNext(f.ctx, db, f.r.clock.Now())
		return err
	})
	if err != nil || inv == nil || inv.Run.Turn != turn {
		t.Fatal(inv, err)
	}
	if err := core.PrivateDirectory(inv.Worktree.Path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	x := &execution{inv: inv, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), guidance: make(chan struct{}, 1)}
	f.r.active[turn] = x
	t.Cleanup(func() { cancel(); f.r.cancel(); f.r.workers.Wait() })
	if err := f.r.save(ctx, inv.Session.ID, inputRecord(turn, inv.Message, f.r)); err != nil {
		t.Fatal(err)
	}
	if err := f.r.captureTools(x); err != nil {
		t.Fatal(err)
	}
	return f, x
}

func saveDelegationCall(t *testing.T, f *engineFixture, x *execution, id string, background bool) canonical.ToolRequest {
	t.Helper()
	args, _ := json.Marshal(map[string]any{"task": "Inspect the captured resource", "background": background})
	call := canonical.ToolRequest{ID: id, Name: "spawn_agent", Arguments: args}
	record := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Index: 0, Kind: "tool_request", Data: &call}), f.r.clock.Now())
	record.Provenance.Author = "assistant"
	if err := f.r.save(x.ctx, x.inv.Session.ID, record); err != nil {
		t.Fatal(err)
	}
	return call
}

func TestGuideAgentCanOverlapOutsideCollaborate(t *testing.T) {
	t.Parallel()
	f, parent := delegationFixture(t, &scriptedModel{scripts: []script{response(text("First result"), finish())}})
	spawn := saveDelegationCall(t, f, parent, "initial", true)
	admitted := f.r.spawnChild(parent, spawn, spawn.Arguments)
	if admitted.Failure != nil {
		t.Fatal(admitted.Failure)
	}
	child := admitted.Value.(map[string]any)
	f.start()
	f.waitRun(child["turn"].(protocol.TurnID), protocol.ConversationStatusCompleted)

	args, err := json.Marshal(map[string]any{"session": child["session"], "message": "Check the second result", "overlap": true})
	if err != nil {
		t.Fatal(err)
	}
	guide := canonical.ToolRequest{ID: "follow-up", Name: "guide_agent", Arguments: args}
	record := canonical.NewRecord(parent.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Index: 0, Kind: "tool_request", Data: &guide}), f.r.clock.Now())
	record.Provenance.Author = "assistant"
	if err := f.r.save(parent.ctx, parent.inv.Session.ID, record); err != nil {
		t.Fatal(err)
	}
	result := f.r.guideChild(parent, guide, args)
	if result.Failure != nil {
		t.Fatal(result.Failure)
	}
	if parent.inv.Turn.Config.Mode == protocol.WorkModeFlagship || len(parent.foreground) != 1 ||
		!parent.foreground[0].overlap || parent.foreground[0].session != child["session"] {
		t.Fatal("guidance did not admit an overlapping task for the original child")
	}
}

func TestStopAgentStopsAndCollectsChild(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	blocker := func(ctx context.Context, _ fantasy.Call, _ func(fantasy.StreamPart) bool) {
		close(started)
		<-ctx.Done()
	}
	f, x := delegationFixture(t, &scriptedModel{scripts: []script{blocker}})
	spawn := saveDelegationCall(t, f, x, "background", true)
	if result := f.r.spawnChild(x, spawn, spawn.Arguments); result.Failure != nil {
		t.Fatal(result.Failure)
	}
	f.r.workers.Wait()
	turns := f.childTurns()
	if len(turns) != 1 {
		t.Fatalf("admitted children=%d", len(turns))
	}
	f.start()
	select {
	case <-started:
	case <-f.ctx.Done():
		t.Fatal("child did not start")
	}
	var session protocol.SessionID
	for _, child := range f.r.children {
		session = child.session
	}
	args, _ := json.Marshal(map[string]any{"session": session})
	for _, attempt := range []string{"running", "already ended"} {
		result := f.r.stopChild(x, canonical.ToolRequest{ID: "stop " + attempt, Name: "stop_agent", Arguments: args})
		value, ok := result.Value.(map[string]any)
		if !ok || result.Failure != nil || value["status"] != protocol.ConversationStatusCancelled || value["turn"] != turns[0] || result.Collect == nil {
			t.Fatalf("%s: stop returned %+v", attempt, result)
		}
	}
	if f.readQuery("SELECT count(*) FROM agent_delegations WHERE stop_requested=1 AND turn='"+turns[0].String()+"'") != 1 {
		t.Fatal("the parent's stop was not recorded as an explicit stop")
	}
}

func TestChildTurnLimitIsRuntimeNote(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	if err := f.r.recordChildTurnLimit(x); err != nil {
		t.Fatal(err)
	}
	state := f.state()
	last := state.Records[len(state.Records)-1]
	if last.Kind != "operation" || last.Provenance.Author != "system" || last.Metadata.Runtime == nil || last.Metadata.Runtime.Notes == nil || !last.Metadata.Runtime.Notes.TurnLimit {
		t.Fatalf("turn limit record = %+v", last)
	}
	if message := lastMessage(state.Records); message != nil && message.Role == canonical.Assistant {
		t.Fatal("the turn limit became an assistant reply")
	}
	if f.readQuery("SELECT count(*) FROM agent_events WHERE json_extract(body,'$.metadata.runtime.notes.turn_limit')=1") != 1 {
		t.Fatal("the turn limit note was not stored")
	}
}

func TestWaitAgent(t *testing.T) {
	t.Parallel()
	for _, guidance := range []bool{false, true} {
		name := "bounded observation keeps queued child"
		if guidance {
			name = "actual main guidance returns early"
		}
		t.Run(name, func(t *testing.T) {
			f, x := delegationFixture(t)
			spawn := saveDelegationCall(t, f, x, "background", true)
			result := f.r.spawnChild(x, spawn, spawn.Arguments)
			if result.Failure != nil {
				t.Fatal(result.Failure)
			}
			f.r.workers.Wait()
			var child *delegatedChild
			for _, value := range f.r.children {
				child = value
			}
			if child == nil {
				t.Fatal("no admitted child owner")
			}
			args, _ := json.Marshal(map[string]any{"session": child.session})
			returned := make(chan ToolResult, 1)
			go func() {
				returned <- f.r.waitChild(x, canonical.ToolRequest{ID: "wait", Name: "wait_agent", Arguments: args})
			}()
			clock := f.r.clock.(*manualClock)
			var wait clockWait
			select {
			case wait = <-clock.waits:
			case <-f.ctx.Done():
				t.Fatal(f.ctx.Err())
			}
			if wait.duration != 150*time.Second {
				t.Fatal("observation window", wait.duration)
			}
			f.r.Wake()
			select {
			case <-returned:
				t.Fatal("invalidation was treated as guidance or completion")
			default:
			}
			if guidance {
				f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: x.inv.Run.Turn, ExpectedRevision: x.inv.Run.Revision, Message: protocol.ConversationInput{Text: "Apply my new direction"}})
			} else {
				close(wait.advance)
			}
			select {
			case result = <-returned:
			case <-f.ctx.Done():
				t.Fatal(f.ctx.Err())
			}
			value, ok := result.Value.(map[string]any)
			if !ok || result.Failure != nil || value["session"] != child.session || value["turn"] != child.turn {
				t.Fatal(result)
			}
			if guidance {
				if value["guidance_pending"] != true {
					t.Fatal(value)
				}
			} else if value["admitted"] != true || value["pending"] != true {
				t.Fatal(value)
			}
			if child.ctx.Err() != nil {
				t.Fatal("observation stopped durable child work")
			}
		})
	}
}

func TestDelegationHandoff(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"completed", "failed recipient", "cancelled successor", "cancelled queued successor"} {
		t.Run("final boundary guidance "+outcome, func(t *testing.T) {
			successorStarted := make(chan struct{})
			successorRelease := make(chan struct{})
			var successorReleased sync.Once
			releaseSuccessor := func() { successorReleased.Do(func() { close(successorRelease) }) }
			t.Cleanup(releaseSuccessor)
			language := &scriptedModel{scripts: []script{
				response(text("Initial child response"), finish()),
				func(ctx context.Context, input fantasy.Call, yield func(fantasy.StreamPart) bool) {
					close(successorStarted)
					if outcome == "cancelled successor" {
						<-ctx.Done()
						return
					}
					select {
					case <-successorRelease:
					case <-ctx.Done():
						return
					}
					response(text("Final successor response"), finish())(ctx, input, yield)
				},
			}}
			f, parent := delegationFixture(t, language)
			stopped := make(chan protocol.SessionID, 4)
			f.r.stopCommands = func(session protocol.SessionID) { stopped <- session }
			spawn := saveDelegationCall(t, f, parent, "late guidance", false)
			result := f.r.spawnChild(parent, spawn, spawn.Arguments)
			if result.Failure != nil {
				t.Fatal(result.Failure)
			}
			f.r.workers.Wait()
			child := parent.foreground[0]
			queuedStop := make(chan error, 1)
			if outcome == "cancelled queued successor" {
				publish := f.r.publish
				var cancelled sync.Once
				f.r.publish = func() {
					f.r.mu.Lock()
					next := child.successor
					f.r.mu.Unlock()
					if next != nil {
						cancelled.Do(func() {
							// The handoff still holds publication ownership, so the
							// successor cannot be claimed before this controller stop.
							queuedStop <- f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
								request := protocol.NewRequest(f.node, protocol.Command{Kind: "stop_turn", Data: &protocol.CommandStopTurnPayload{Turn: next.turn}})
								_, events, err := store.ExecuteAgentCommand(f.ctx, db, f.node, f.r.profile, f.node, request, f.r.clock.Now())
								if err != nil {
									return err
								}
								_, err = store.RecordEvents(f.ctx, db, f.node, events)
								return err
							})
						})
					}
					publish()
				}
			}
			batch := canonical.NewRecord(parent.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, responseBlock(0, spawn, result)), f.r.clock.Now())
			batch.Provenance.Author = "tool"
			if err := f.r.save(parent.ctx, parent.inv.Session.ID, batch); err != nil {
				t.Fatal(err)
			}
			boundary := make(chan protocol.ConversationRun, 1)
			release := make(chan struct{})
			var released sync.Once
			unblock := func() { released.Do(func() { close(release) }) }
			f.r.hooksForTurn = func(_ context.Context, inv *store.AgentInvocation) HookBinding {
				if inv.Run.Turn != child.turn {
					return nil
				}
				return hooks.New(hooks.Capture{
					Admitted: true,
					Turn:     inv.Run.Turn,
					Settings: protocol.HooksSettings{Enabled: true, TurnEnd: &protocol.HooksScript{Enabled: true, Command: "fixture", TimeoutMs: 1000}},
					Claim:    func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
					Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
						return nil
					},
					Launch: func(context.Context, string, uint64, map[string]string, string) (protocol.ProcessCompletion, error) {
						boundary <- inv.Run
						select {
						case <-release:
						case <-f.ctx.Done():
							return protocol.ProcessCompletion{}, f.ctx.Err()
						}
						if outcome == "failed recipient" {
							return protocol.ProcessCompletion{}, errors.New("fixture turn completion failed")
						}
						return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}}, nil
					},
				})
			}
			f.start()
			t.Cleanup(func() { unblock(); parent.cancel() })
			collected := make(chan error, 1)
			go func() {
				delivered, err := f.r.foregroundStep(parent, true)
				if err == nil && !delivered {
					err = errors.New("foreground child ended without a result")
				}
				collected <- err
			}()
			var recipient protocol.ConversationRun
			select {
			case recipient = <-boundary:
			case <-f.ctx.Done():
				t.Fatal(f.ctx.Err())
			}
			args, _ := json.Marshal(map[string]any{"session": child.session, "message": "First final-boundary input"})
			guide := canonical.ToolRequest{ID: "late guide", Name: "guide_agent", Arguments: args}
			record := canonical.NewRecord(parent.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Index: 0, Kind: "tool_request", Data: &guide}), f.r.clock.Now())
			record.Provenance.Author = "assistant"
			if err := f.r.save(parent.ctx, parent.inv.Session.ID, record); err != nil {
				t.Fatal(err)
			}
			receipt := f.r.guideChild(parent, guide, guide.Arguments)
			value, ok := receipt.Value.(map[string]any)
			if !ok || receipt.Failure != nil || value["recipient"] != recipient.Turn || value["session"] != child.session || value["turn"] == recipient.Turn {
				t.Fatalf("running guidance receipt: %+v", receipt)
			}
			successor, ok := value["turn"].(protocol.TurnID)
			if !ok {
				t.Fatal("guidance receipt lost its queued identity")
			}
			record = canonical.NewRecord(parent.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, responseBlock(0, guide, receipt)), f.r.clock.Now())
			record.Provenance.Author = "tool"
			if err := f.r.save(parent.ctx, parent.inv.Session.ID, record); err != nil {
				t.Fatal(err)
			}
			followup := f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: recipient.Turn, ExpectedRevision: recipient.Revision, Message: protocol.ConversationInput{Text: "Second final-boundary input"}}).Data.(protocol.QueuedTurn)
			if calls := language.count(); calls != 1 {
				t.Fatalf("expected only the recipient's model call before settlement, got %d calls", calls)
			}
			f.r.mu.Lock()
			owner := f.r.active[recipient.Turn]
			f.r.mu.Unlock()
			if owner == nil {
				t.Fatal("recipient lost its execution owner before settlement")
			}
			unblock()
			select {
			case <-owner.done:
			case <-f.ctx.Done():
				t.Fatal("recipient did not settle")
			}
			if outcome == "completed" || outcome == "cancelled successor" {
				select {
				case <-stopped:
					t.Fatal("recipient stopped commands handed to its successor")
				default:
				}
			}
			releaseSuccessor()
			if outcome == "cancelled successor" {
				select {
				case <-successorStarted:
				case <-f.ctx.Done():
					t.Fatal(f.ctx.Err())
				}
				// stopChildren and settleChildren find a child by its root.
				f.r.mu.Lock()
				next := f.r.children[successor]
				f.r.mu.Unlock()
				if next == nil || next.root != parent.inv.Session.ID {
					t.Fatalf("guided successor is not a child of its parent session: %+v", next)
				}
				parent.cancel()
				f.waitRun(successor, protocol.ConversationStatusCancelled)
			}
			select {
			case err := <-collected:
				if outcome == "cancelled successor" {
					if !errors.Is(err, context.Canceled) {
						t.Fatal("foreground cancellation", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			case <-f.ctx.Done():
				t.Fatal(f.ctx.Err())
			}
			select {
			case session := <-stopped:
				if session != child.session || len(stopped) != 0 {
					t.Fatalf("terminal child stopped commands for %s and %d more sessions", session, len(stopped))
				}
			case <-f.ctx.Done():
				t.Fatal("terminal child did not stop its commands")
			}
			if outcome == "cancelled queued successor" {
				select {
				case err := <-queuedStop:
					if err != nil {
						t.Fatal(err)
					}
				case <-f.ctx.Done():
					t.Fatal("queued successor was not stopped")
				}
				cancelled := f.waitRun(successor, protocol.ConversationStatusCancelled)
				if cancelled.StartedMs != nil || language.count() != 1 {
					t.Fatal("cancelled queued successor started before command cleanup")
				}
				return
			}
			if outcome == "failed recipient" {
				f.waitRun(recipient.Turn, protocol.ConversationStatusFailed)
				if language.count() != 1 {
					t.Fatal("failed recipient restarted queued guidance")
				}
				var queue protocol.ConversationQueue
				if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
					var err error
					queue, err = store.ReadQueue(f.ctx, db, child.session)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				// Nothing resumes a child's queue, so the guidance it never
				// joined ends with it instead of holding the conversation busy.
				if !queue.Paused || len(queue.Items) != 0 {
					t.Fatalf("failed child kept guidance queued: %+v", queue)
				}
				for _, turn := range []protocol.TurnID{successor, followup.ID} {
					if run := f.waitRun(turn, protocol.ConversationStatusCancelled); run.StartedMs != nil {
						t.Fatalf("unjoined guidance started: %+v", run)
					}
				}
				if f.readQuery("SELECT count(*) FROM agent_pending WHERE recipient IS NOT NULL") != 0 {
					t.Fatal("failed owner retained guidance targets")
				}
				return
			}
			if outcome == "completed" {
				finished := f.waitRun(successor, protocol.ConversationStatusCompleted)
				if finished.Session != child.session || finished.Worktree != recipient.Worktree {
					t.Fatal("successor changed the admitted child scope")
				}
				result := mustHaveCallback(t, f.state().Records, child.session, successor, protocol.ConversationBackgroundOutcomeCompleted)
				if result.Response == nil || *result.Response != "Final successor response" {
					t.Fatalf("callback lost the successor response: %+v", result)
				}
			}
			joined := f.waitRun(followup.ID, protocol.ConversationStatusCompleted)
			if joined.Joined == nil || *joined.Joined != successor || language.count() != 2 {
				t.Fatal("same-boundary guidance did not share one successor")
			}
			state, err := f.r.load(f.ctx, child.session)
			if err != nil {
				t.Fatal(err)
			}
			mustHaveText(t, state.Records, "First final-boundary input")
			mustHaveText(t, state.Records, "Second final-boundary input")
			if f.readQuery("SELECT count(*) FROM agent_pending") != 0 {
				t.Fatal("successful guidance input remained queued")
			}
		})
	}
	t.Run("detached background releases parent drain", func(t *testing.T) {
		f, x := delegationFixture(t)
		call := saveDelegationCall(t, f, x, "detached", true)
		result := f.r.spawnChild(x, call, call.Arguments)
		if result.Failure != nil {
			t.Fatal(result.Failure)
		}
		f.r.drainOperations(x)
		x.cancel()
		for _, child := range f.r.children {
			if child.ctx.Err() != nil {
				t.Fatal("background child retained the parent lifetime")
			}
		}
		if f.readQuery("SELECT count(*) FROM agent_delegations") != 1 {
			t.Fatal("child admission did not remain durable")
		}
	})
	t.Run("cancelled tool retains exactly one committed handoff", func(t *testing.T) {
		f, x := delegationFixture(t)
		call := saveDelegationCall(t, f, x, "cancelled handoff", false)
		entered, release := make(chan struct{}), make(chan struct{})
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }
		t.Cleanup(unblock)
		returned := make(chan ToolResult, 1)
		go func() {
			returned <- f.r.admitChild(x, call.Arguments, childForeground, func(ctx context.Context, db *sql.Conn) (*store.AgentInvocation, []protocol.Event, error) {
				inv, events, err := store.DelegateAgent(ctx, db, f.node, x.inv.Run.Turn, toolIdentity(call), nil, false, f.r.clock.Now())
				if err != nil {
					return nil, nil, err
				}
				close(entered)
				<-release
				return &inv, events, nil
			})
		}()
		select {
		case <-entered:
		case <-f.ctx.Done():
			t.Fatal(f.ctx.Err())
		}
		x.cancel()
		result := <-returned
		if result.Failure == nil || result.Failure.Code != protocol.ErrorCodeOutcomeUnknown {
			t.Fatal(result)
		}
		unblock()
		f.r.workers.Wait()
		if f.readQuery("SELECT count(*) FROM agent_delegations") != 1 {
			t.Fatal("cancelled receipt lost durable admission")
		}
		for _, child := range f.r.children {
			if child.ctx.Err() == nil {
				t.Fatal("foreground handoff ignored parent cancellation")
			}
		}
	})
}

// settled waits for a run to leave the active statuses, whatever its outcome.
func (f *engineFixture) settled(turn protocol.TurnID) protocol.ConversationRun {
	f.t.Helper()
	for {
		var run protocol.ConversationRun
		err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error { var err error; run, err = store.ReadAgentRun(f.ctx, db, turn); return err })
		if err != nil {
			f.t.Fatal(err)
		}
		if !childActive(run.Status) {
			return run
		}
		select {
		case <-f.changed:
		case <-f.ctx.Done():
			f.t.Fatalf("run did not settle: %+v", run)
		}
	}
}

func (f *engineFixture) childTurns() []protocol.TurnID {
	f.t.Helper()
	var turns []protocol.TurnID
	err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		rows, err := db.QueryContext(f.ctx, "SELECT d.turn FROM agent_delegations d JOIN turns t ON t.id=d.turn ORDER BY t.rowid")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				return err
			}
			turn, err := protocol.ParseTurnID(id)
			if err != nil {
				return err
			}
			turns = append(turns, turn)
		}
		return rows.Err()
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return turns
}

func TestCollaborateWithOneModelRunsChildrenInParallel(t *testing.T) {
	t.Parallel()
	started := make(chan fantasy.Call, 2)
	release := make(chan struct{})
	child := func(ctx context.Context, request fantasy.Call, yield func(fantasy.StreamPart) bool) {
		started <- request
		select {
		case <-ctx.Done():
			return
		case <-release:
			response(text("Delegated result"), finish())(ctx, request, yield)
		}
	}
	language := &scriptedModel{scripts: []script{
		response(
			call("first", "spawn_agent", `{"task":"Investigate the first question","overlap":false}`),
			call("second", "spawn_agent", `{"task":"Investigate the second question","overlap":false}`),
			call("missing-role", "spawn_agent", `{"task":"Refuse unknown role","role":"reviewer"}`),
			finish(),
		),
		child,
		child,
		response(text("Integrated results"), finish()),
	}}
	f := newFixture(t, language)
	var bindingMutex sync.Mutex
	bindings := make(map[protocol.SessionID]model.Binding)
	f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
		bindingMutex.Lock()
		defer bindingMutex.Unlock()
		bindings[binding.Session] = binding
		return language, nil
	}
	config := f.session.Config
	config.Mode = protocol.WorkModeFlagship
	input := protocol.DefaultConversationStart()
	input.Config, input.Execution, input.Message.Text = &config, protocol.ConversationExecutionModel, "Answer two independent questions"
	turn := f.command("start_session", &input).Data.(protocol.QueuedTurn)
	if turn.Roles.Execution != protocol.ConversationExecutionModel || len(turn.Roles.Profiles) != 0 {
		t.Fatalf("the turn changed the selected single-model execution: %+v", turn.Roles)
	}
	f.start()
	for range 2 {
		select {
		case request := <-started:
			if slices.Contains(offeredNames(request), "spawn_agent") {
				t.Fatal("a child was allowed to delegate")
			}
		case <-f.ctx.Done():
			t.Fatal("both inherited-model children did not start together")
		}
	}
	close(release)
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
	children := f.childTurns()
	f.r.workers.Wait()
	if len(children) != 2 {
		t.Fatalf("expected two anonymous children without admitting the unknown role, got %d", len(children))
	}
	if !slices.Contains(offeredNames(language.calls[0]), "spawn_agent") {
		t.Fatal("the parent did not receive the delegation tool")
	}
	if len(bindings) != 3 {
		t.Fatalf("expected the parent and two distinct child sessions, got %d", len(bindings))
	}
	for session, binding := range bindings {
		if binding.Config.Provider != config.Provider || binding.Config.Model != config.Model || binding.Config.Permission != config.Permission {
			t.Fatalf("session %s did not inherit the chosen model and permission", session)
		}
	}
}

func TestParentEndSettlesChildren(t *testing.T) {
	t.Parallel()
	for _, ending := range []string{"user stop", "user stop during hook", "user stop while closing", "failed parent"} {
		t.Run(ending, func(t *testing.T) {
			childStarted, parentWaiting := make(chan struct{}), make(chan struct{})
			closing := ending == "user stop while closing" || ending == "user stop during hook"
			var childOnce, parentOnce sync.Once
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
				case strings.Contains(prompt, "Follow-up"):
					_ = yield(text("Follow-up answer")) && yield(finish())
				case !strings.Contains(prompt, "Parent task"):
					childOnce.Do(func() { close(childStarted) })
					<-ctx.Done()
				case results == 0:
					_ = yield(call("first", "spawn_agent", `{"task":"First background child","background":true}`)) &&
						yield(call("second", "spawn_agent", `{"task":"Second background child","background":true}`)) && yield(finish())
				default:
					if !closing {
						parentOnce.Do(func() { close(parentWaiting) })
					}
					select {
					case <-childStarted:
					case <-ctx.Done():
						return
					}
					if ending == "failed parent" {
						yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &model.Failure{Kind: model.InvalidResponse, Message: "fixture failure"}})
						return
					}
					if closing {
						_ = yield(text("Parent response")) && yield(finish())
						return
					}
					<-ctx.Done()
				}
			}
			language := &scriptedModel{scripts: []script{step, step, step, step, step}}
			f := newFixture(t, language)
			releaseClosing := make(chan struct{})
			if closing {
				f.r.hooksForTurn = func(_ context.Context, inv *store.AgentInvocation) HookBinding {
					if inv.Session.ID != f.session.ID {
						return nil
					}
					return hooks.New(hooks.Capture{
						Admitted: true,
						Turn:     inv.Run.Turn,
						Settings: protocol.HooksSettings{Enabled: true, TurnEnd: &protocol.HooksScript{Enabled: true, Command: "fixture", TimeoutMs: 1000}},
						Claim:    func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
						Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
							return nil
						},
						Launch: func(ctx context.Context, _ string, _ uint64, _ map[string]string, _ string) (protocol.ProcessCompletion, error) {
							parentOnce.Do(func() { close(parentWaiting) })
							select {
							case <-ctx.Done():
								return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "cancelled"}}, ctx.Err()
							case <-releaseClosing:
								return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}}, nil
							case <-f.ctx.Done():
								return protocol.ProcessCompletion{}, f.ctx.Err()
							}
						},
					})
				}
			}
			// One slot keeps the second child queued while the first runs.
			if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
				settings, err := store.ReadTeamSettings(f.ctx, db)
				if err != nil {
					return err
				}
				settings.ChildConcurrency = 1
				_, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "save_team_settings", Data: &settings})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			f.start()
			parent := f.submit("Parent task")
			for _, signal := range []chan struct{}{childStarted, parentWaiting} {
				select {
				case <-signal:
				case <-f.ctx.Done():
					t.Fatal("parent and its background child did not both start")
				}
			}
			children := f.childTurns()
			if len(children) != 2 {
				t.Fatalf("admitted children=%d", len(children))
			}
			if ending == "user stop" || ending == "user stop during hook" {
				f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: parent})
			}
			if ending == "user stop while closing" {
				// Let the finishing owner see the committed Stop before the
				// controller's wake reaches it, as can happen on a busy Node.
				unlock := f.r.LockPublication()
				err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
					request := protocol.NewRequest(f.node, protocol.Command{Kind: "stop_turn", Data: &protocol.CommandStopTurnPayload{Turn: parent}})
					_, _, err := store.ExecuteAgentCommand(f.ctx, db, f.node, f.r.profile, f.node, request, f.r.clock.Now())
					return err
				})
				unlock()
				close(releaseClosing)
				if err != nil {
					t.Fatal(err)
				}
			}
			ended := f.settled(parent)
			if ending == "user stop during hook" {
				// The first hook had to exit by cancellation. Let the follow-up finish normally.
				close(releaseClosing)
			}
			if ending == "failed parent" && ended.Status != protocol.ConversationStatusFailed {
				t.Fatalf("parent status=%s", ended.Status)
			}
			if ending != "failed parent" && ended.Status != protocol.ConversationStatusCancelled {
				t.Fatalf("stopped parent status=%s", ended.Status)
			}
			// The parent finished, so every child must already be terminal.
			for index, turn := range children {
				var run protocol.ConversationRun
				if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error { var err error; run, err = store.ReadAgentRun(f.ctx, db, turn); return err }); err != nil {
					t.Fatal(err)
				}
				// A child stopped through its parent is cancelled, never a result.
				if run.Status != protocol.ConversationStatusCancelled {
					t.Fatalf("child %d outlived its parent or reported a result: %+v", index, run)
				}
				if run.FinishedMs == nil || ended.FinishedMs == nil || *run.FinishedMs > *ended.FinishedMs {
					t.Fatalf("parent finished before child %d settled: %+v", index, run)
				}
				if index == 1 && (run.StartedMs != nil || run.Status != protocol.ConversationStatusCancelled) {
					t.Fatalf("queued child was not cancelled unstarted: %+v", run)
				}
			}
			if len(f.r.children) != 0 {
				t.Fatal("cancelled children kept their owners")
			}
			if f.readQuery("SELECT count(*) FROM agent_background WHERE kind='agent' AND state!='consumed'") != 0 || f.readQuery("SELECT count(*) FROM agent_background WHERE kind='agent'") != 2 {
				t.Fatal("cancelled children left unreported completion records")
			}
			// New input reopens the queue: nothing the user stopped comes back.
			input := protocol.DefaultConversationInput()
			input.Text = "Follow-up"
			next := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: input}).Data.(protocol.QueuedTurn).ID
			if run := f.waitRun(next, protocol.ConversationStatusCompleted); len(run.Notices) != 0 {
				t.Fatalf("stopped children were delivered again: %+v", run.Notices)
			}
			if f.readQuery("SELECT count(*) FROM agent_runs WHERE coalesce(json_extract(body,'$.notice'),0)=1") != 0 {
				t.Fatal("a cancelled child started a notice turn")
			}
			if language.count() != 4 {
				t.Fatalf("model requests=%d", language.count())
			}
		})
	}
}

func TestChildSettlementPublishesAgedDelegation(t *testing.T) {
	t.Parallel()
	f, parent := delegationFixture(t)
	spawn := saveDelegationCall(t, f, parent, "child", false)
	if result := f.r.spawnChild(parent, spawn, spawn.Arguments); result.Failure != nil {
		t.Fatal(result.Failure)
	}
	f.r.workers.Wait()
	child := parent.foreground[0]
	history := func() protocol.ConversationHistory {
		t.Helper()
		var h protocol.ConversationHistory
		if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
			var err error
			h, err = store.ReadConversation(f.ctx, db, f.session.ID, nil, 20)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return h
	}
	initial := history()
	if len(initial.Page.Children) != 1 || initial.Page.Children[0].Run.Turn != child.turn {
		t.Fatal("initial history did not include the delegated child")
	}
	f.r.feed.Publish(f.session.ID, protocol.ConversationChange{Kind: "run", Data: parent.inv.Run})
	draft := protocol.ConversationDraft{ID: "parent-draft", Turn: parent.inv.Run.Turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Partial reply"}}}
	if err := f.r.feed.Delta(f.session.ID, draft); err != nil {
		t.Fatal(err)
	}
	reservation := f.r.feed.Reserve(f.session.ID, make(chan struct{}))
	t.Cleanup(func() { _ = reservation.Close() })
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Page = initial.Page
	stream := reservation.Subscribe(snapshot)
	if _, err := stream.Next(f.ctx); err != nil {
		t.Fatal(err)
	}
	// Advance stored history beyond the origin of the still-loaded child.
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		for range 101 {
			record := canonical.NewRecord(parent.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Later entry")), f.r.clock.Now())
			record.Provenance.Author = "assistant"
			if _, _, err := store.AppendCanonical(f.ctx, db, f.session.ID, record); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(history().Page.Children) != 0 {
		t.Fatal("the delegation did not age out of the newest history page")
	}
	child.cancel()
	if err := f.r.finishQueued(f.ctx, []*delegatedChild{child}); err != nil {
		t.Fatal(err)
	}
	// The aged child's settlement reaches subscribers that loaded its call
	// without reloading the parent's conversation.
	for {
		update, err := stream.Next(f.ctx)
		if err != nil {
			t.Fatalf("aged delegation was not published to the parent feed: %v", err)
		}
		if update.Kind == "reset_required" {
			t.Fatal("an aged child's settlement reloaded the parent's conversation")
		}
		frame, ok := update.Data.(*protocol.ConversationFrame)
		if !ok {
			t.Fatalf("unexpected update: %+v", update)
		}
		if frame.Change.Kind != "child" {
			continue
		}
		published, ok := frame.Change.Data.(*protocol.ConversationChild)
		if !ok || published.Run.Turn != child.turn || published.Run.Status != protocol.ConversationStatusCancelled {
			t.Fatalf("unexpected child frame: %+v", frame.Change.Data)
		}
		break
	}
	resumed := f.r.feed.Reserve(f.session.ID, make(chan struct{}))
	t.Cleanup(func() { _ = resumed.Close() })
	if len(resumed.Drafts) != 1 || resumed.Drafts[0].ID != draft.ID {
		t.Fatal("refresh dropped the parent's draft")
	}
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		h, err := store.ReadConversationTurn(f.ctx, db, f.session.ID, parent.inv.Run.Turn, initial.Page.Revision, nil, 500)
		if err == nil && (len(h.Children) != 1 || h.Children[0].Run.Turn != child.turn || h.Children[0].Run.Status != protocol.ConversationStatusCancelled) {
			t.Fatalf("restored parent history lacks child cancellation: %+v", h.Children)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStopSingleChild(t *testing.T) {
	t.Parallel()
	childStarted := make(chan struct{})
	var once sync.Once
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
			_ = yield(call("first", "spawn_agent", `{"task":"First child","overlap":false}`)) && yield(call("second", "spawn_agent", `{"task":"Second child","overlap":false}`)) && yield(finish())
		default:
			_ = yield(text("Parent continued")) && yield(finish())
		}
	}
	language := &scriptedModel{scripts: []script{step, step, step}}
	f := newFixture(t, language)
	// One slot keeps the second child queued while the first runs.
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		settings, err := store.ReadTeamSettings(f.ctx, db)
		if err != nil {
			return err
		}
		settings.ChildConcurrency = 1
		_, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "save_team_settings", Data: &settings})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan protocol.SessionID, 4)
	f.r.stopCommands = func(session protocol.SessionID) { stopped <- session }
	f.start()
	parent := f.submit("Parent task")
	select {
	case <-childStarted:
	case <-f.ctx.Done():
		t.Fatal("first child did not start")
	}
	children := f.childTurns()
	if len(children) != 2 {
		t.Fatalf("admitted children=%d", len(children))
	}
	read := func(turn protocol.TurnID) protocol.ConversationRun {
		t.Helper()
		var run protocol.ConversationRun
		if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error { var err error; run, err = store.ReadAgentRun(f.ctx, db, turn); return err }); err != nil {
			t.Fatal(err)
		}
		return run
	}
	t.Run("a queued child is settled without starting", func(t *testing.T) {
		f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: children[1]})
		for {
			run := read(children[1])
			if run.FinishedMs != nil {
				if run.Status != protocol.ConversationStatusCancelled || run.StartedMs != nil {
					t.Fatalf("stopped queued child: %+v", run)
				}
				break
			}
			select {
			case <-f.changed:
			case <-f.ctx.Done():
				t.Fatalf("stopped queued child was never settled: %+v", run)
			}
		}
		if f.readQuery("SELECT count(*) FROM agent_background WHERE kind='agent' AND state='running'") != 1 {
			t.Fatal("stopped queued child left its completion record running")
		}
		if read(children[0]).Status != protocol.ConversationStatusRunning || read(parent).Status != protocol.ConversationStatusRunning {
			t.Fatal("stopping one child stopped its sibling or its parent")
		}
	})
	t.Run("a running child stops alone and the parent continues", func(t *testing.T) {
		f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: children[0]})
		if run := f.settled(children[0]); run.Status != protocol.ConversationStatusCancelled {
			t.Fatalf("stopped running child: %+v", run)
		}
		f.waitRun(parent, protocol.ConversationStatusCompleted)
		records := f.state().Records
		for _, turn := range children {
			mustHaveCallback(t, records, read(turn).Session, turn, protocol.ConversationBackgroundOutcomeCancelled)
		}
		mustHaveText(t, records, "Parent continued")
		if f.readQuery("SELECT count(*) FROM agent_background WHERE kind='agent' AND state!='consumed'") != 0 {
			t.Fatal("collected children left unreported completion records")
		}
		if language.count() != 3 {
			t.Fatalf("model requests=%d", language.count())
		}
		// Only the child that ran can own commands; they end with its run.
		select {
		case session := <-stopped:
			if session != read(children[0]).Session || len(stopped) != 0 {
				t.Fatalf("commands stopped for %s and %d more sessions", session, len(stopped))
			}
		case <-f.ctx.Done():
			t.Fatal("the ended child's commands were not stopped")
		}
	})
}

func TestChildWorkspacePreflight(t *testing.T) {
	t.Parallel()
	// A package tool bound to agents.delegate or agents.guide sends its own
	// arguments; its host script prepares the ones that describe the child.
	record := func(f *engineFixture) *[]protocol.WorktreeID {
		var checked []protocol.WorktreeID
		f.r.validateWorktree = func(_ context.Context, id protocol.WorktreeID) error {
			checked = append(checked, id)
			return nil
		}
		return &checked
	}
	packaged := func(t *testing.T, f *engineFixture, x *execution, id string, arguments string) canonical.ToolRequest {
		t.Helper()
		call := canonical.ToolRequest{ID: id, Name: "spawn_agent", Arguments: json.RawMessage(arguments)}
		entry := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Index: 0, Kind: "tool_request", Data: &call}), f.r.clock.Now())
		entry.Provenance.Author = "assistant"
		if err := f.r.save(x.ctx, x.inv.Session.ID, entry); err != nil {
			t.Fatal(err)
		}
		return call
	}
	t.Run("the model's own fields do not refuse the child", func(t *testing.T) {
		f, x := delegationFixture(t)
		checked := record(f)
		call := packaged(t, f, x, "own schema", `{"session":"release branch","worktree":{"path":"src"}}`)
		prepared, _ := json.Marshal(map[string]any{"task": "Review the release branch"})
		result := f.r.spawnChild(x, call, prepared)
		if result.Failure != nil {
			t.Fatalf("prepared child was refused: %+v", result.Failure)
		}
		if len(*checked) != 1 || (*checked)[0] != x.inv.Run.Worktree {
			t.Fatalf("checked worktrees=%v", *checked)
		}
	})
	t.Run("the prepared worktree is the one checked", func(t *testing.T) {
		f, x := delegationFixture(t)
		checked := record(f)
		other := protocol.NewWorktreeID()
		call := packaged(t, f, x, "prepared worktree", `{"scope":"release"}`)
		prepared, _ := json.Marshal(map[string]any{"task": "Review the release branch", "worktree": other})
		// Admission then refuses the unregistered worktree; the preflight
		// must already have looked at it rather than at the parent's.
		f.r.spawnChild(x, call, prepared)
		if len(*checked) != 1 || (*checked)[0] != other {
			t.Fatalf("checked worktrees=%v, prepared %s", *checked, other)
		}
	})
	t.Run("a prepared session resolves to the child's worktree", func(t *testing.T) {
		f, x := delegationFixture(t)
		spawn := saveDelegationCall(t, f, x, "existing", true)
		if result := f.r.spawnChild(x, spawn, spawn.Arguments); result.Failure != nil {
			t.Fatal(result.Failure)
		}
		f.r.workers.Wait()
		var child *delegatedChild
		for _, value := range f.r.children {
			child = value
		}
		checked := record(f)
		call := canonical.ToolRequest{ID: "guide", Name: "guide_agent", Arguments: json.RawMessage(`{"session":"the reviewer","note":"continue"}`)}
		prepared, _ := json.Marshal(map[string]any{"session": child.session, "message": "Continue the review"})
		if err := f.r.preflightChildWorkspace(x.ctx, x, prepared); err != nil {
			t.Fatal(err)
		}
		if len(*checked) != 1 || (*checked)[0] != x.inv.Run.Worktree {
			t.Fatalf("checked worktrees=%v", *checked)
		}
		if err := f.r.preflightChildWorkspace(x.ctx, x, call.Arguments); err == nil {
			t.Fatal("the model's own guidance fields passed the workspace preflight")
		}
	})
}

func TestTeamRosterDescribesRolesAndAllowsGenericSpawn(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	call := saveDelegationCall(t, f, x, "team-child", false)
	x.inv.Turn.Roles.Profiles = []protocol.RoleProfile{{Key: "reviewer", Name: "Reviewer", ReadOnly: true, Description: "Review code"}}
	roster := f.r.delegationRoster(x, store.AgentState{})
	if !strings.Contains(roster, "reviewer (Reviewer) [read only]: Review code") || strings.Contains(roster, "Follow the team instructions") {
		t.Fatalf("unexpected team routing guidance without team instructions: %s", roster)
	}
	x.inv.Turn.Roles.Instructions = "Use reviewer for code checks."
	rosterWithLead := f.r.delegationRoster(x, store.AgentState{})
	if !strings.Contains(rosterWithLead, "Follow the team instructions") || !strings.Contains(rosterWithLead, "reviewer (Reviewer) [read only]: Review code") {
		t.Fatalf("unexpected team routing guidance with team instructions: %s", rosterWithLead)
	}
	if result := f.r.spawnChild(x, call, call.Arguments); result.Failure != nil {
		t.Fatalf("roleless team spawn: %+v", result)
	}
}

func TestRoleTurnLimitOnlyAppliesToDelegatedChildren(t *testing.T) {
	t.Parallel()
	_, x := delegationFixture(t)
	role := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 1, Name: "Worker", MaxTurns: new(uint32(1))}
	ref := &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
	x.inv.Turn.Roles.Profiles = []protocol.RoleProfile{role}
	x.inv.ProjectTask = &protocol.ProjectTaskWork{Role: ref}
	if x.inv.ProjectTaskRole() == nil {
		t.Fatal("fixture did not resolve the task role")
	}
	check := func() {
		t.Helper()
		b := childBudgetFor(x, store.AgentState{})
		if b.limit != 0 || b.handoff() || b.exhausted() || b.context() != "" {
			t.Fatalf("non-delegated turn inherited a child budget: %+v", b)
		}
	}
	check()
	x.inv.ProjectTask = nil
	x.inv.Run.Kind = protocol.ConversationRunKindTask
	x.inv.Session.Association = &protocol.ConversationAssociation{Namespace: "fixture", Kind: protocol.GroupChatAssociationKind, ID: "room"}
	x.inv.Turn.Roles.ReplySpeaker = role.Name
	x.inv.Message.References = []protocol.ConversationReference{{Label: "@Worker", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: ref}}}
	if member, _ := x.inv.DiscussionRole(); member == nil || !store.DiscussionOnly(x.inv.Session) {
		t.Fatal("fixture did not resolve the discussion role")
	}
	check()
	x.inv.Session.Association = nil
	x.inv.ChildRole = &role
	check()
	delegation := &protocol.Delegation{Session: protocol.NewSessionID(), Turn: protocol.NewTurnID(), Entry: "call"}
	x.inv.Session.Delegation = &delegation
	if b := childBudgetFor(x, store.AgentState{}); !b.handoff() || b.limit != 1 {
		t.Fatalf("delegated child lost its role limit: %+v", b)
	}
}

func TestDefaultChildTurnBudgetsAndWrapUpCue(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	if limit, bounded := effectiveChildMaxTurns(x); bounded || limit != 0 {
		t.Fatalf("parent turn should not have a child turn limit: %d, %t", limit, bounded)
	}
	delegation := &protocol.Delegation{Session: protocol.NewSessionID(), Turn: protocol.NewTurnID(), Entry: "call-1"}
	x.inv.Session.Delegation = &delegation

	for _, role := range []*protocol.RoleProfile{nil, {Key: "writer"}} {
		x.inv.ChildRole = role
		if limit, bounded := effectiveChildMaxTurns(x); !bounded || limit != defaultChildMaxTurns {
			t.Fatalf("write child with role %+v: limit = %d (%t), want %d", role, limit, bounded, defaultChildMaxTurns)
		}
	}
	x.inv.ChildRole = &protocol.RoleProfile{Key: "reader", ReadOnly: true}
	if limit, bounded := effectiveChildMaxTurns(x); !bounded || limit != defaultReadOnlyChildMaxTurns {
		t.Fatalf("read-only role limit = %d (%t), want %d", limit, bounded, defaultReadOnlyChildMaxTurns)
	}
	x.inv.ChildRole = nil
	x.inv.Turn.Config.Mode = protocol.WorkModePlan
	if limit, bounded := effectiveChildMaxTurns(x); !bounded || limit != defaultReadOnlyChildMaxTurns {
		t.Fatalf("read-only child limit = %d (%t), want %d", limit, bounded, defaultReadOnlyChildMaxTurns)
	}
	explicit := uint32(6)
	x.inv.ChildRole = &protocol.RoleProfile{Key: "custom", MaxTurns: &explicit}
	if limit, bounded := effectiveChildMaxTurns(x); !bounded || limit != 6 {
		t.Fatalf("explicit role limit = %d (%t), want 6", limit, bounded)
	}

	makeState := func(steps int) store.AgentState {
		records := make([]canonical.Record, 0, steps)
		for range steps {
			records = append(records, canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, "step")), f.r.clock.Now()))
		}
		return store.AgentState{Records: records}
	}
	if got := childBudgetFor(x, makeState(2)).context(); got != "" {
		t.Fatalf("early child step emitted budget: %q", got)
	}
	if got := childBudgetFor(x, makeState(3)).context(); got != "<turn-budget>3/6 used</turn-budget>" {
		t.Fatalf("mid child step budget = %q", got)
	}
	if got := childBudgetFor(x, makeState(4)).context(); !strings.Contains(got, "4/6 used") || !strings.Contains(got, "wrap up") {
		t.Fatalf("near-limit child step missing wrap-up cue: %q", got)
	}
}

func TestReadOnlyChildRoleRefusesMutatingToolWithRoleMessage(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	delegation := &protocol.Delegation{
		Session: protocol.NewSessionID(),
		Turn:    protocol.NewTurnID(),
		Entry:   "call-1",
	}
	x.inv.Session.Delegation = &delegation
	x.inv.Turn.Config.Mode = protocol.WorkModePlan
	x.inv.ChildRole = &protocol.RoleProfile{Key: "review", Name: "Code review", ReadOnly: true}
	x.tools = append(x.tools, Tool{
		Definition: fantasy.FunctionTool{Name: "mutate_file", Description: "Mutate"},
		ReadOnly:   false,
		Execute: func(context.Context, canonical.ToolRequest) ToolResult {
			t.Fatal("mutating tool must not execute in a read-only role")
			return ToolResult{}
		},
	})
	call := canonical.ToolRequest{ID: "mut-1", Name: "mutate_file", Arguments: json.RawMessage(`{}`)}
	if err := f.r.runToolBatch(x, x.ctx, store.AgentState{}, []canonical.ToolRequest{call}); err != nil {
		t.Fatal(err)
	}
	var got *canonical.ToolResponse
	for _, rec := range f.state().Records {
		if msg := rec.Message(); msg != nil {
			for _, block := range msg.Content {
				if resp, ok := block.Data.(*canonical.ToolResponse); ok && resp.ID == call.ID {
					got = resp
				}
			}
		}
	}
	if got == nil || got.Status != canonical.ToolErrorStatus {
		t.Fatalf("unexpected read-only role response: %+v", got)
	}
	var payload struct {
		Message string         `json:"message"`
		Data    protocol.Fault `json:"data"`
	}
	if err := json.Unmarshal(got.Result.Value, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Code != protocol.ErrorCodePermissionDenied || payload.Data.Message != "read-only role permits read-only tools" || payload.Message != "read-only role permits read-only tools" {
		t.Fatalf("unexpected read-only role fault: %+v", payload)
	}
}

func TestReadOnlyChildRefusesRunCommandWithoutSandboxApproval(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	op := protocol.ToolOperationRunCommand
	cmdTool := objectTool("run_command", false, false, func(_ context.Context, call canonical.ToolRequest) ToolResult {
		t.Errorf("command %s ran without its sandbox approval", call.ID)
		return ToolResult{}
	})
	cmdTool.Binding = &store.ApprovalBinding{Tool: "run_command", Operation: &op}
	f.r.tools = append(f.r.tools, cmdTool)
	if err := f.r.captureTools(x); err != nil {
		t.Fatal(err)
	}
	delegation := &protocol.Delegation{
		Session: protocol.NewSessionID(),
		Turn:    protocol.NewTurnID(),
		Entry:   "call-1",
	}
	x.inv.Session.Delegation = &delegation
	x.inv.Turn.Config.Mode = protocol.WorkModePlan
	x.inv.ChildRole = &protocol.RoleProfile{Key: "review", Name: "Code review", ReadOnly: true}
	calls := []canonical.ToolRequest{
		{ID: "ro-git", Name: "run_command", Arguments: json.RawMessage(`{"command":"git --no-pager diff --stat"}`)},
		{ID: "mut-cmd", Name: "run_command", Arguments: json.RawMessage(`{"command":"git commit -m nope"}`)},
	}
	if err := f.r.runToolBatch(x, x.ctx, store.AgentState{}, calls); err != nil {
		t.Fatal(err)
	}
	responses := map[string]*canonical.ToolResponse{}
	for _, rec := range f.state().Records {
		if msg := rec.Message(); msg != nil {
			for _, block := range msg.Content {
				if resp, ok := block.Data.(*canonical.ToolResponse); ok {
					responses[resp.ID] = resp
				}
			}
		}
	}
	for _, call := range calls {
		if got := responses[call.ID]; got == nil || got.Status != canonical.ToolErrorStatus || !strings.Contains(string(got.Result.Value), string(protocol.ErrorCodePermissionDenied)) {
			t.Fatalf("command %s without sandbox approval was not refused: %+v", call.ID, got)
		}
	}
}

func TestSpawnSchemaAndRoleValidation(t *testing.T) {
	t.Parallel()
	decodeJSON := func(t *testing.T, raw string) any {
		t.Helper()
		var value any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			t.Fatal(err)
		}
		return value
	}

	t.Run("legacy model flagship turn without captured helpers accepts null and normalizes blank role", func(t *testing.T) {
		f, x := delegationFixture(t)
		x.inv.Turn.Config.Mode = protocol.WorkModeFlagship
		x.inv.Turn.Roles.Execution = protocol.ConversationExecutionModel
		x.inv.Turn.Roles.Profiles = nil
		if err := f.r.captureTools(x); err != nil {
			t.Fatal(err)
		}
		spawn := findTool(x.tools, "spawn_agent")
		if spawn == nil {
			t.Fatal("missing spawn_agent tool")
		}
		if !strings.Contains(spawn.Definition.Description, "No team roles are configured for this turn") {
			t.Fatalf("unexpected description: %q", spawn.Definition.Description)
		}
		for _, args := range []string{`{"task":"Inspect logs"}`, `{"task":"Inspect logs","role":null}`, `{"task":"Inspect logs","role":"  "}`, `{"task":"Inspect logs","role":"coder"}`} {
			if err := schemasFor(spawn).Local.Validate(decodeJSON(t, args)); err != nil {
				t.Fatalf("schema rejected %s before role handling: %v", args, err)
			}
		}

		unknownCall := saveDelegationCall(t, f, x, "unknown-role", true)
		unknownResult := f.r.spawnChild(x, unknownCall, json.RawMessage(`{"task":"Inspect logs","role":"coder"}`))
		if unknownResult.Failure == nil || !strings.Contains(unknownResult.Failure.Message, "no available roles") || !strings.Contains(unknownResult.Failure.Message, "omit role") {
			t.Fatalf("unexpected unknown-role failure: %+v", unknownResult.Failure)
		}

		blankCall := saveDelegationCall(t, f, x, "blank-role", true)
		blankResult := f.r.spawnChild(x, blankCall, json.RawMessage(`{"task":"Inspect logs","role":"  "}`))
		if blankResult.Failure != nil {
			t.Fatalf("blank role should normalize to omitted for new child: %+v", blankResult.Failure)
		}
	})

	t.Run("team turn diagnoses missing or unknown roles", func(t *testing.T) {
		f, x := delegationFixture(t)
		x.inv.Turn.Roles.Execution = protocol.ConversationExecutionTeam
		x.inv.Turn.Roles.Profiles = []protocol.RoleProfile{
			{ID: protocol.NewRoleID(), Revision: 1, Key: "explore", Name: "Explore", Description: "Read files"},
			{ID: protocol.NewRoleID(), Revision: 1, Key: "reviewer", Name: "Reviewer", ReadOnly: true, Description: "Review diffs"},
			{ID: protocol.NewRoleID(), Revision: 1, Key: "research", Name: "Research", Skills: []string{"web-search:research"}},
		}
		if err := f.r.captureTools(x); err != nil {
			t.Fatal(err)
		}
		spawn := findTool(x.tools, "spawn_agent")
		if spawn == nil {
			t.Fatal("missing spawn_agent tool")
		}
		for _, valid := range []string{
			`{"task":"Inspect repo","role":"explore"}`,
			`{"task":"Review patch","role":"reviewer"}`,
			`{"task":"Inherit model","role":null}`,
			`{"task":"Omit role"}`,
		} {
			if err := schemasFor(spawn).Local.Validate(decodeJSON(t, valid)); err != nil {
				t.Fatalf("schema rejected valid input %s: %v", valid, err)
			}
		}
		for _, args := range []string{
			`{"task":"Bad role","role":"unknown"}`,
			`{"task":"Missing skill","role":"research"}`,
			`{"task":"Empty role","role":""}`,
		} {
			if err := schemasFor(spawn).Local.Validate(decodeJSON(t, args)); err != nil {
				t.Fatalf("schema intercepted role diagnosis for %s: %v", args, err)
			}
		}
		roster := f.r.delegationRoster(x, store.AgentState{})
		if !strings.Contains(roster, "Unavailable roles (missing required skills): research (missing: web-search:research)") {
			t.Fatalf("roster did not explain missing-skill role: %s", roster)
		}

		missingSkillCall := saveDelegationCall(t, f, x, "missing-skill", true)
		missingSkillResult := f.r.spawnChild(x, missingSkillCall, json.RawMessage(`{"task":"Search web","role":"research"}`))
		if missingSkillResult.Failure == nil || !strings.Contains(missingSkillResult.Failure.Message, "required skills are missing: web-search:research") {
			t.Fatalf("unexpected missing-skill failure: %+v", missingSkillResult.Failure)
		}

		unknownCall := saveDelegationCall(t, f, x, "unknown-team-role", true)
		unknownResult := f.r.spawnChild(x, unknownCall, json.RawMessage(`{"task":"Review","role":"coder"}`))
		if unknownResult.Failure == nil || !strings.Contains(unknownResult.Failure.Message, "available roles: explore, reviewer") {
			t.Fatalf("unexpected unknown-role failure: %+v", unknownResult.Failure)
		}
	})

	t.Run("continuing an idle child rejects blank role", func(t *testing.T) {
		f, x := delegationFixture(t)
		spawn := saveDelegationCall(t, f, x, "initial-child", true)
		admitted := f.r.spawnChild(x, spawn, spawn.Arguments)
		if admitted.Failure != nil {
			t.Fatal(admitted.Failure)
		}
		childID := admitted.Value.(map[string]any)["session"].(protocol.SessionID)
		follow := saveDelegationCall(t, f, x, "continue-blank-role", true)
		args, _ := json.Marshal(map[string]any{"session": childID, "role": "", "task": "Continue"})
		res := f.r.spawnChild(x, follow, args)
		if res.Failure == nil || !strings.Contains(res.Failure.Message, "omit role when continuing an existing child session") {
			t.Fatalf("unexpected continue blank-role failure: %+v", res.Failure)
		}
	})
}
