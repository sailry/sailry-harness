package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/hooks"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func stripEphemeralRuntimeMeter(p fantasy.Prompt) fantasy.Prompt {
	if len(p) == 0 {
		return p
	}
	last := p[len(p)-1]
	if last.Role != fantasy.MessageRoleUser || len(last.Content) != 1 || len(last.ProviderOptions) != 0 {
		return p
	}
	if part, ok := last.Content[0].(fantasy.TextPart); ok &&
		strings.HasPrefix(part.Text, "<runtime-meter>") &&
		strings.HasSuffix(part.Text, "</runtime-meter>") {
		return p[:len(p)-1]
	}
	return p
}

func TestRuntimeMeterAndAttach(t *testing.T) {
	now := time.Unix(1_700_000_050, 0)
	provider := protocol.DefaultConversationProvider()
	provider.ID = protocol.NewProviderID()
	m := protocol.DefaultConversationModel()
	m.ID = "frontier"
	m.Context = 200_000
	provider.Models = []protocol.ConversationModel{m}
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider = provider.ID
	cfg.Model = m.ID
	binding := model.Binding{Provider: provider, Config: cfg}

	x := &execution{
		startedAt:     now.Add(-42 * time.Second),
		modelSteps:    1,
		exploreStreak: 3,
		tools:         []Tool{{Definition: fantasy.FunctionTool{Name: manageContextToolName}}},
	}
	// Initial model call of a turn (step 1) must not emit a meter.
	if got := runtimeMeter(x, binding, store.AgentState{}, now); got != "" {
		t.Fatalf("step 1 (initial) meter = %q, want empty", got)
	}
	// External session routes must not emit a meter.
	x.modelSteps = 3
	x.sessionRoute = true
	if got := runtimeMeter(x, binding, store.AgentState{}, now); got != "" {
		t.Fatalf("sessionRoute meter = %q, want empty", got)
	}
	x.sessionRoute = false

	// First tool follow-up (step 2) with low context and low explore streak must stay quiet.
	x.modelSteps = 2
	x.exploreStreak = 1
	if got := runtimeMeter(x, binding, store.AgentState{}, now); got != "" {
		t.Fatalf("low-pressure step 2 meter = %q, want empty", got)
	}
	// First tool follow-up (step 2) with high context (>=50%) emits the meter immediately.
	turn := protocol.NewTurnID()
	total := uint64(120_000)
	msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "ok"))
	fin := canonical.Completed
	msg.Finish = &fin
	msg.Usage = &canonical.Usage{Total: &total}
	rec := canonical.NewRecord(turn, "message", msg, now)
	if got := runtimeMeter(x, binding, store.AgentState{Records: []canonical.Record{rec}}, now); !strings.Contains(got, "ctx: 120k/200k (60%)") {
		t.Fatalf("high-pressure step 2 meter = %q, want context percentage", got)
	}

	// Simulate ~120k context usage (>50%) on step 3 with read streak.
	x.modelSteps = 3
	x.exploreStreak = 3
	meter := runtimeMeter(x, binding, store.AgentState{Records: []canonical.Record{rec}}, now)
	for _, want := range []string{"<runtime-meter>", "ctx: 120k/200k (60%)", "step: 3", "elapsed: 42s", "read_streak: 3", "manage_context"} {
		if !strings.Contains(meter, want) {
			t.Fatalf("meter %q missing %q", meter, want)
		}
	}

	// attachRuntimeMeter appends a standalone trailing User message after Tool without mutating earlier messages.
	call := fantasy.Call{
		Prompt: fantasy.Prompt{
			{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: "initial"}}},
			{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{fantasy.TextPart{Text: "tool-out"}}},
		},
	}
	attachRuntimeMeter(&call, meter)
	if len(call.Prompt) != 3 || call.Prompt[0].Content[0].(fantasy.TextPart).Text != "initial" || call.Prompt[2].Role != fantasy.MessageRoleUser {
		t.Fatalf("attachRuntimeMeter after Tool mutated prefix or wrong tail: %+v", call.Prompt)
	}
	// Appending when trailing message is User with cache ProviderOptions leaves that User message untouched.
	cachedOpts := fantasy.ProviderOptions{"cache": nil}
	call2 := fantasy.Call{
		Prompt: fantasy.Prompt{
			{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: "persisted"}}, ProviderOptions: cachedOpts},
		},
	}
	attachRuntimeMeter(&call2, "<runtime-meter>second</runtime-meter>")
	if len(call2.Prompt) != 2 || len(call2.Prompt[0].Content) != 1 || len(call2.Prompt[0].ProviderOptions) != 1 || len(call2.Prompt[1].ProviderOptions) != 0 {
		t.Fatalf("attachRuntimeMeter on trailing User mutated cached message: %+v", call2.Prompt)
	}
	if got := stripEphemeralRuntimeMeter(call2.Prompt); len(got) != 1 {
		t.Fatalf("stripEphemeralRuntimeMeter len = %d, want 1", len(got))
	}
}

func TestTrackExploreStreakIgnoresMetaOnlyBatches(t *testing.T) {
	x := &execution{
		tools: []Tool{
			{Definition: fantasy.FunctionTool{Name: "read_file"}, ReadOnly: true},
			{Definition: fantasy.FunctionTool{Name: "edit_file"}},
			{Definition: fantasy.FunctionTool{Name: manageContextToolName}, ReadOnly: true},
		},
	}
	for range exploreEditWarnAt {
		trackExploreStreak(x, []canonical.ToolRequest{{ID: "r", Name: "read_file"}})
	}
	if x.exploreStreak != exploreEditWarnAt {
		t.Fatalf("exploreStreak = %d, want %d", x.exploreStreak, exploreEditWarnAt)
	}
	if nudge := exploreNudge(x, protocol.WorkModeCode, false); !strings.Contains(nudge, "start implementing") {
		t.Fatalf("expected edit nudge at streak %d, got %q", exploreEditWarnAt, nudge)
	}
	// Meta-only manage_context batch must neither reset nor inflate exploreStreak.
	trackExploreStreak(x, []canonical.ToolRequest{{ID: "m", Name: manageContextToolName}})
	if x.exploreStreak != exploreEditWarnAt {
		t.Fatalf("meta batch changed exploreStreak to %d, want %d", x.exploreStreak, exploreEditWarnAt)
	}
	// Edit resets streak.
	trackExploreStreak(x, []canonical.ToolRequest{{ID: "e", Name: "edit_file"}})
	if x.exploreStreak != 0 {
		t.Fatalf("edit did not reset exploreStreak: %d", x.exploreStreak)
	}
}

func TestManageContextExplicitFoldOutputs(t *testing.T) {
	turn := protocol.NewTurnID()
	now := time.Unix(1_700_000_000, 0)
	rev := strings.Repeat("a", 64)
	largeVal, _ := json.Marshal(map[string]any{"content": strings.Repeat("line\n", 400)})
	siblingVal, _ := json.Marshal(map[string]any{"content": strings.Repeat("keep\n", 400)})

	reqMsg := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
		canonical.Block{Index: 0, Kind: "tool_request", Data: &canonical.ToolRequest{ID: "call-fold", Name: "read_file"}},
		canonical.Block{Index: 1, Kind: "tool_request", Data: &canonical.ToolRequest{ID: "call-keep", Name: "read_file"}},
	), now)
	resMsg := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
		canonical.Block{Index: 0, Kind: "tool_response", Data: &canonical.ToolResponse{
			ID: "call-fold", Name: "read_file", Revision: rev, Status: canonical.ToolSuccess,
			Format: canonical.JSON, Result: canonical.Payload{Value: largeVal},
		}},
		canonical.Block{Index: 1, Kind: "tool_response", Data: &canonical.ToolResponse{
			ID: "call-keep", Name: "read_file", Revision: rev, Status: canonical.ToolSuccess,
			Format: canonical.JSON, Result: canonical.Payload{Value: siblingVal},
		}},
	), now)
	foldResultVal, _ := json.Marshal(map[string]any{"action": "fold_outputs", "folded": []string{"call-fold"}})
	manageMsg := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
		canonical.Block{Index: 0, Kind: "tool_response", Data: &canonical.ToolResponse{
			ID: "call-mc", Name: manageContextToolName, Revision: rev, Status: canonical.ToolSuccess,
			Format: canonical.JSON, Result: canonical.Payload{Value: foldResultVal},
		}},
	), now)

	history := []canonical.Record{reqMsg, resMsg, manageMsg}
	projected := append([]canonical.Record(nil), history...)
	tools := []fantasy.FunctionTool{{Name: "read_tool_output"}, {Name: manageContextToolName}}
	projectContextPressure(projected, history, tools)

	gotRes := projected[1].Message()
	foldedBlock := gotRes.Content[0].Data.(*canonical.ToolResponse)
	keptBlock := gotRes.Content[1].Data.(*canonical.ToolResponse)
	if !strings.Contains(string(foldedBlock.Result.Value), "read_tool_output") {
		t.Fatalf("call-fold was not folded into read_tool_output receipt: %s", foldedBlock.Result.Value)
	}
	if string(keptBlock.Result.Value) != string(siblingVal) {
		t.Fatalf("call-keep sibling output was unexpectedly modified")
	}
}

func TestManageContextCompactNowSchedulesAndCaps(t *testing.T) {
	r := &Runtime{}
	x := &execution{ctx: context.Background()}
	tool := r.manageContextTool(x)

	res1 := tool.Execute(t.Context(), canonical.ToolRequest{
		ID:        "mc-1",
		Name:      manageContextToolName,
		Arguments: json.RawMessage(`{"action":"compact_now","focus":"keep auth migration"}`),
	})
	if res1.Failure != nil || !x.compactRequested || x.compactFocus != "keep auth migration" || x.compactRequests != 1 {
		t.Fatalf("compact_now #1 unexpected state: res=%+v req=%v focus=%q count=%d", res1, x.compactRequested, x.compactFocus, x.compactRequests)
	}

	// Second voluntary compaction succeeds; third hits per-turn cap.
	x.compactRequested = false
	_ = tool.Execute(t.Context(), canonical.ToolRequest{
		ID:        "mc-2",
		Name:      manageContextToolName,
		Arguments: json.RawMessage(`{"action":"compact_now"}`),
	})
	x.compactRequested = false
	res3 := tool.Execute(t.Context(), canonical.ToolRequest{
		ID:        "mc-3",
		Name:      manageContextToolName,
		Arguments: json.RawMessage(`{"action":"compact_now"}`),
	})
	if res3.Failure != nil || x.compactRequested {
		t.Fatalf("compact_now #3 should be capped without scheduling: res=%+v req=%v", res3, x.compactRequested)
	}

	// External session route must not schedule host compaction.
	ext := &execution{ctx: context.Background(), sessionRoute: true}
	extTool := r.manageContextTool(ext)
	extRes := extTool.Execute(t.Context(), canonical.ToolRequest{
		ID:        "mc-ext",
		Name:      manageContextToolName,
		Arguments: json.RawMessage(`{"action":"compact_now","focus":"ignored"}`),
	})
	if extRes.Failure != nil || ext.compactRequested || ext.compactRequests != 0 {
		t.Fatalf("sessionRoute compact_now should not schedule: res=%+v req=%v count=%d", extRes, ext.compactRequested, ext.compactRequests)
	}
}

func TestConstrainedContextExploreWarnThreshold(t *testing.T) {
	small := &execution{
		contextLimit: 16_384,
		tools:        []Tool{{Definition: fantasy.FunctionTool{Name: "edit_file"}}},
	}
	if got := exploreEditWarnAtFor(small); got != exploreEditWarnConstrained {
		t.Fatalf("constrained exploreEditWarnAtFor = %d, want %d", got, exploreEditWarnConstrained)
	}
	small.exploreStreak = exploreEditWarnConstrained
	if msg := exploreNudge(small, protocol.WorkModeCode, false); !strings.Contains(msg, "start implementing") {
		t.Fatalf("constrained context did not nudge at streak %d: %q", exploreEditWarnConstrained, msg)
	}
	frontier := &execution{
		contextLimit: 200_000,
		tools:        []Tool{{Definition: fantasy.FunctionTool{Name: "edit_file"}}},
	}
	if got := exploreEditWarnAtFor(frontier); got != exploreEditWarnAt {
		t.Fatalf("frontier exploreEditWarnAtFor = %d, want %d", got, exploreEditWarnAt)
	}
}

func TestVerificationGateExit2TriggersSelfRepairAndSettlesOnce(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Done before fix"), finish()),
		response(text("Fixed and verified"), finish()),
	}}
	f := newFixture(t, m)
	var calls int
	f.r.hooksForTurn = func(ctx context.Context, inv *store.AgentInvocation) *hooks.Binding {
		return hooks.New(hooks.Capture{
			Admitted: true,
			Turn:     inv.Run.Turn,
			Stop:     ctx,
			Settings: protocol.HooksSettings{
				Enabled: true,
				TurnEnd: &protocol.HooksScript{Enabled: true, Command: "go vet ./...", TimeoutMs: 1000},
			},
			Claim: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
			Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
				return nil
			},
			Launch: func(_ context.Context, _ string, _ uint64, _ map[string]string, _ string) (protocol.ProcessCompletion, error) {
				calls++
				if calls == 1 {
					return protocol.ProcessCompletion{
						Outcome: protocol.ProcessOutcome{Kind: "exited", Data: hooks.BlockingExitCode},
						Stderr:  protocol.ProcessCapture{Text: "auth.go:12: undefined: checkToken"},
					}, nil
				}
				return protocol.ProcessCompletion{
					Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)},
				}, nil
			},
		})
	}
	f.start()
	turn := f.submit("Implement auth fix")
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if calls != 2 {
		t.Fatalf("turn_end hook calls = %d, want 2 (1 exit-2 block + 1 exit-0 pass, no duplicate in Complete)", calls)
	}
	if m.count() != 2 {
		t.Fatalf("model calls = %d, want 2", m.count())
	}
	secondPrompt := promptText(m.calls[1])
	if !strings.Contains(secondPrompt, "<verification-gate>") || !strings.Contains(secondPrompt, "auth.go:12: undefined: checkToken") {
		t.Fatalf("second model call did not receive verification-gate feedback:\n%s", secondPrompt)
	}
}

func TestMultiTurnSessionBoundedRuntimeStateAndGoroutines(t *testing.T) {
	const turns = 25
	payload := strings.Repeat("package demo // 4KB chunk\n", 150)
	scripts := make([]script, 0, (turns+1)*2)
	for i := range turns + 1 {
		scripts = append(scripts,
			response(call(fmt.Sprintf("r-%d", i), "read_file", `{}`), workingSetUsage(1500)),
			response(text(fmt.Sprintf("Done %d", i)), workingSetUsage(1600)),
		)
	}
	m := &scriptedModel{scripts: scripts}
	readTool := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"content": payload}}
	})
	f := newFixtureWithTimeout(t, m, 45*time.Second, readTool)
	f.start()

	// Warm-up turn.
	f.waitRun(f.submit("Warm-up"), protocol.ConversationStatusCompleted)
	m.mu.Lock()
	m.calls = nil
	m.mu.Unlock()
	runtime.GC()
	runtime.GC()
	var beforeMem runtime.MemStats
	runtime.ReadMemStats(&beforeMem)
	beforeGoroutines := runtime.NumGoroutine()

	for i := range turns {
		f.waitRun(f.submit(fmt.Sprintf("Turn %d", i)), protocol.ConversationStatusCompleted)
		m.mu.Lock()
		m.calls = nil
		m.mu.Unlock()
	}

	runtime.GC()
	runtime.GC()
	var afterMem runtime.MemStats
	runtime.ReadMemStats(&afterMem)
	afterGoroutines := runtime.NumGoroutine()

	f.r.mu.Lock()
	activeCount := len(f.r.active)
	childrenCount := len(f.r.children)
	f.r.mu.Unlock()
	if activeCount != 0 || childrenCount != 0 {
		t.Fatalf("runtime retained state after %d turns: active=%d children=%d", turns, activeCount, childrenCount)
	}
	if delta := afterGoroutines - beforeGoroutines; delta > 4 {
		t.Fatalf("goroutine count grew by %d after %d turns (before=%d after=%d)", delta, turns, beforeGoroutines, afterGoroutines)
	}
	if afterMem.HeapAlloc > beforeMem.HeapAlloc {
		kbPerTurn := float64(afterMem.HeapAlloc-beforeMem.HeapAlloc) / 1024.0 / float64(turns)
		if kbPerTurn > 256 {
			t.Fatalf("excessive live heap retention: %.1f KB/turn across %d turns", kbPerTurn, turns)
		}
	}
}

func TestConcurrentSessionsSubagentsAndHooksRace(t *testing.T) {
	const (
		sessionCount = 4
		turnsPerSess = 3
	)
	payload := strings.Repeat("package race // 2KB payload\n", 75)
	var callSeq atomic.Int64
	var stopGateTriggered atomic.Bool

	bm := &benchLanguageModel{
		run: func(_ context.Context, c fantasy.Call, yield func(fantasy.StreamPart) bool) {
			if len(c.Tools) == 0 {
				_ = yield(text(`{"user_intent":["Concurrent handoff"]}`)) && yield(finish())
				return
			}
			isParent := slices.ContainsFunc(c.Tools, func(tool fantasy.Tool) bool { return tool.GetName() == "spawn_agent" })
			if !isParent {
				if promptEndsAfterTool(c.Prompt) {
					_ = yield(text("Child done.")) && yield(workingSetUsage(1200))
					return
				}
				id := fmt.Sprintf("child-r-%d", callSeq.Add(1))
				_ = yield(call(id, "read_file", `{}`)) && yield(workingSetUsage(1200))
				return
			}
			if promptEndsAfterTool(c.Prompt) || strings.Contains(promptText(c), "<verification-gate>") || strings.Contains(promptText(c), "Child done.") {
				_ = yield(text("Parent turn complete.")) && yield(workingSetUsage(1500))
				return
			}
			n := callSeq.Add(1)
			if n%2 == 0 {
				_ = yield(call(fmt.Sprintf("sp-a-%d", n), "spawn_agent", `{"task":"Child A","overlap":false}`)) &&
					yield(call(fmt.Sprintf("sp-b-%d", n), "spawn_agent", `{"task":"Child B","overlap":false}`)) &&
					yield(workingSetUsage(1500))
				return
			}
			_ = yield(call(fmt.Sprintf("pr-%d", n), "read_file", `{}`)) &&
				yield(call(fmt.Sprintf("mc-%d", n), manageContextToolName, `{"action":"compact_now","focus":"keep race invariants"}`)) &&
				yield(workingSetUsage(1500))
		},
	}

	readTool := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"content": payload}}
	})
	f := newFixtureWithTimeout(t, nil, 60*time.Second, readTool)
	f.r.model = func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return bm, nil }
	f.r.hooksForTurn = func(ctx context.Context, inv *store.AgentInvocation) *hooks.Binding {
		return hooks.New(hooks.Capture{
			Admitted: true,
			Turn:     inv.Run.Turn,
			Stop:     ctx,
			Settings: protocol.HooksSettings{
				Enabled:   true,
				AfterTool: &protocol.HooksScript{Enabled: true, Command: "lint", TimeoutMs: 1000, Tools: []string{"read_file"}},
				TurnEnd:   &protocol.HooksScript{Enabled: true, Command: "verify", TimeoutMs: 1000},
			},
			Claim: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
			Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
				return nil
			},
			Launch: func(_ context.Context, command string, _ uint64, _ map[string]string, _ string) (protocol.ProcessCompletion, error) {
				if command == "lint" {
					return protocol.ProcessCompletion{
						Outcome: protocol.ProcessOutcome{Kind: "exited", Data: hooks.BlockingExitCode},
						Stderr:  protocol.ProcessCapture{Text: "style hint"},
					}, nil
				}
				if inv.Session.Delegation == nil && stopGateTriggered.CompareAndSwap(false, true) {
					return protocol.ProcessCompletion{
						Outcome: protocol.ProcessOutcome{Kind: "exited", Data: hooks.BlockingExitCode},
						Stderr:  protocol.ProcessCapture{Text: "retry once under concurrent load"},
					}, nil
				}
				return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}}, nil
			},
		})
	}
	f.start()

	// Create 4 distinct sessions on the shared Runtime.
	sessions := make([]protocol.Session, sessionCount)
	sessions[0] = f.session
	for i := 1; i < sessionCount; i++ {
		cfg := f.session.Config
		var created protocol.Session
		err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			req := protocol.NewRequest(f.node, protocol.Command{Kind: "create_session", Data: &protocol.CommandCreateSessionPayload{Config: &cfg}})
			out, _, err := store.ExecuteCommand(f.ctx, db, f.node, f.node, f.r.profile, req, store.PreparedPaths{})
			if err != nil {
				return err
			}
			created = out.Data.(protocol.Session)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		sessions[i] = created
	}

	runtime.GC()
	beforeGoroutines := runtime.NumGoroutine()

	var cmdMu sync.Mutex
	submitOn := func(sess protocol.Session, msg string) protocol.TurnID {
		cmdMu.Lock()
		defer cmdMu.Unlock()
		input := protocol.DefaultConversationInput()
		input.Text = msg
		out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
			Session:          sess.ID,
			ExpectedRevision: sess.Revision,
			Message:          input,
		})
		return out.Data.(protocol.QueuedTurn).ID
	}
	waitOn := func(turn protocol.TurnID) error {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var run protocol.ConversationRun
			err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
				var e error
				run, e = store.ReadAgentRun(f.ctx, db, turn)
				return e
			})
			if err != nil {
				return err
			}
			if run.Status == protocol.ConversationStatusCompleted {
				return nil
			}
			if run.Status == protocol.ConversationStatusFailed {
				return fmt.Errorf("turn %s failed: %+v", turn, run.Error)
			}
			select {
			case <-ticker.C:
			case <-f.ctx.Done():
				return fmt.Errorf("timeout waiting for turn %s: %+v", turn, run)
			}
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, sessionCount)
	for sIdx := range sessionCount {
		wg.Add(1)
		go func(sess protocol.Session, id int) {
			defer wg.Done()
			for turnIdx := range turnsPerSess {
				turnID := submitOn(sess, fmt.Sprintf("session %d turn %d", id, turnIdx))
				if err := waitOn(turnID); err != nil {
					errs <- err
					return
				}
			}
		}(sessions[sIdx], sIdx)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	runtime.GC()
	runtime.GC()
	f.r.mu.Lock()
	activeCount, childrenCount := len(f.r.active), len(f.r.children)
	f.r.mu.Unlock()
	if activeCount != 0 || childrenCount != 0 {
		t.Fatalf("retained runtime state after concurrent sessions: active=%d children=%d", activeCount, childrenCount)
	}
	if delta := runtime.NumGoroutine() - beforeGoroutines; delta > 4 {
		t.Fatalf("goroutine leak after concurrent sessions: delta=%d", delta)
	}
	if !stopGateTriggered.Load() {
		t.Fatal("expected concurrent VerifyStop exit-2 self-repair path to execute")
	}
}

func TestSpawnAgentIsolateCreatesAndBindsWorktree(t *testing.T) {
	t.Parallel()
	var childSawWorktree atomic.Value
	bm := &benchLanguageModel{
		run: func(_ context.Context, c fantasy.Call, yield func(fantasy.StreamPart) bool) {
			isParent := slices.ContainsFunc(c.Tools, func(tool fantasy.Tool) bool { return tool.GetName() == "spawn_agent" })
			if !isParent {
				_ = yield(text("Isolated child finished.")) && yield(workingSetUsage(1200))
				return
			}
			if strings.Contains(promptText(c), "Isolated child finished.") {
				_ = yield(text("Parent received isolated child result.")) && yield(workingSetUsage(1500))
				return
			}
			_ = yield(call("iso-1", "spawn_agent", `{"task":"Refactor auth in isolated branch","title":"auth-refactor","isolate":true,"overlap":false}`)) && yield(workingSetUsage(1500))
		},
	}
	f := newFixtureWithTimeout(t, nil, 30*time.Second)
	f.r.model = func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return bm, nil }

	// Bind fixture session to a project so isolate=true is permitted.
	projID := protocol.NewProjectID()
	projDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	isoDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	isoWT := protocol.NewWorktreeID()
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		if _, err := db.ExecContext(f.ctx, "INSERT INTO projects(id,name,path,appearance,visibility) VALUES(?1,'Demo',?2,'{}','shared')", projID.String(), projDir); err != nil {
			return err
		}
		if _, err := db.ExecContext(f.ctx, "UPDATE worktrees SET project=?1, path=?2 WHERE id=?3", projID.String(), projDir, f.session.Worktree.String()); err != nil {
			return err
		}
		if _, err := db.ExecContext(f.ctx, "UPDATE sessions SET project=?1 WHERE id=?2", projID.String(), f.session.ID.String()); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var preparedLabel string
	f.r.prepareIsolatedWorktree = func(ctx context.Context, project protocol.ProjectID, sourceWorktree protocol.WorktreeID, label string) (IsolatedWorktree, error) {
		preparedLabel = label
		if project != projID || sourceWorktree != f.session.Worktree {
			return IsolatedWorktree{}, fmt.Errorf("unexpected project/worktree: %s / %s", project, sourceWorktree)
		}
		if err := f.db.Node.Write(ctx, func(db *sql.Conn) error {
			_, _, err := store.RegisterCreatedWorktree(ctx, db, protocol.Worktree{ID: isoWT, Project: &projID, Path: isoDir}, false)
			return err
		}); err != nil {
			return IsolatedWorktree{}, err
		}
		return IsolatedWorktree{
			ID:      isoWT,
			Path:    isoDir,
			Branch:  "sailry/subagent-auth-refactor",
			Discard: func(context.Context) error { return nil },
		}, nil
	}
	f.r.toolsForTurn = func(_ context.Context, inv *store.AgentInvocation) ([]Tool, error) {
		if inv.Session.Delegation != nil {
			childSawWorktree.Store(inv.Run.Worktree)
		}
		return nil, nil
	}
	f.start()

	turn := f.submit("Spawn isolated child")
	f.waitRun(turn, protocol.ConversationStatusCompleted)

	if preparedLabel != "auth-refactor" {
		t.Fatalf("preparedLabel = %q, want auth-refactor", preparedLabel)
	}
	if got, _ := childSawWorktree.Load().(protocol.WorktreeID); got != isoWT {
		t.Fatalf("child ran in worktree %s, want isolated %s", got, isoWT)
	}
	// Verify tool response includes isolated_worktree and branch metadata.
	foundMeta := false
	for _, rec := range f.state().Records {
		m := rec.Message()
		if m == nil {
			continue
		}
		for _, blk := range m.Content {
			if tr, ok := blk.Data.(*canonical.ToolResponse); ok && tr.Name == "spawn_agent" {
				if strings.Contains(string(tr.Result.Value), isoWT.String()) && strings.Contains(string(tr.Result.Value), "sailry/subagent-auth-refactor") {
					foundMeta = true
				}
			}
		}
	}
	if !foundMeta {
		t.Fatal("spawn_agent result did not include isolated_worktree and branch")
	}

	// Verify invalid combinations are rejected cleanly before provisioning.
	x := &execution{inv: &store.AgentInvocation{Worktree: protocol.Worktree{ID: f.session.Worktree, Project: &projID}}}
	badCombo := f.r.spawnChild(x, canonical.ToolRequest{ID: "bad1", Name: "spawn_agent"}, json.RawMessage(`{"task":"x","isolate":true,"worktree":"`+isoWT.String()+`"}`))
	if badCombo.Failure == nil {
		t.Fatal("isolate + worktree should be rejected")
	}
}
