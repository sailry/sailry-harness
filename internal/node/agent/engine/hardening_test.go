package engine

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/hooks"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestToolScopedHookPreservesReadConcurrency(t *testing.T) {
	t.Parallel()
	bothRunning := make(chan struct{})
	var active atomic.Int32
	read := objectTool("read_file", true, true, func(ctx context.Context, _ canonical.ToolRequest) ToolResult {
		if active.Add(1) == 2 {
			close(bothRunning)
		}
		select {
		case <-bothRunning:
		case <-time.After(3 * time.Second):
			return ToolResult{Failure: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "read calls did not execute concurrently"}}
		case <-ctx.Done():
			return ToolResult{Failure: &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "cancelled"}}
		}
		return ToolResult{Value: map[string]any{"ok": true}}
	})
	read.StreamRead = true

	var hookHits atomic.Int32
	hookSettings := protocol.DefaultHooksSettings()
	hookSettings.Enabled = true
	hookSettings.BeforeTool = &protocol.HooksScript{
		Command:   "guard-command",
		Enabled:   true,
		TimeoutMs: 5000,
		Tools:     []string{"run_command"},
	}

	model := &scriptedModel{scripts: []script{
		response(call("r1", "read_file", `{}`), call("r2", "read_file", `{}`), finish()),
		response(text("Done"), finish()),
	}}
	fixture := newFixture(t, model, read)
	fixture.r.hooksForTurn = func(_ context.Context, _ *store.AgentInvocation) *hooks.Binding {
		return hooks.New(hooks.Capture{
			Settings: hookSettings,
			Admitted: true,
			Claim:    func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
			Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
				return nil
			},
			Launch: func(context.Context, string, uint64, map[string]string, string) (protocol.ProcessCompletion, error) {
				hookHits.Add(1)
				return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}}, nil
			},
		})
	}
	fixture.start()
	fixture.waitRun(fixture.submit("Read concurrently with scoped hook"), protocol.ConversationStatusCompleted)
	if hookHits.Load() != 0 {
		t.Fatalf("scoped run_command hook fired %d times for read_file", hookHits.Load())
	}
}

func TestMainTurnDoomLoopGuard(t *testing.T) {
	t.Parallel()
	failing := objectTool("flaky_edit", false, false, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Failure: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "old text was not found in the file"}}
	})
	var scripts []script
	for i := range doomLoopAbortAt + 2 {
		scripts = append(scripts, response(call("c"+string(rune('a'+i)), "flaky_edit", `{"path":"a.go","old":"x"}`), finish()))
	}
	model := &scriptedModel{scripts: scripts}
	fixture := newFixture(t, model, failing)
	fixture.start()
	run := fixture.waitRun(fixture.submit("Try edit"), protocol.ConversationStatusFailed)
	if run.Error == nil || !strings.Contains(run.Error.Message, "consecutive identical failing tool calls") {
		t.Fatalf("expected doom-loop failure, got %+v", run.Error)
	}
	if len(model.calls) != doomLoopAbortAt {
		t.Fatalf("expected exactly %d model steps before doom-loop abort, got %d", doomLoopAbortAt, len(model.calls))
	}
	// Step 4 (index 3) should have seen the warning appended on step 3's tool failure.
	promptAfterWarn := promptText(model.calls[doomLoopWarnAt])
	if !strings.Contains(promptAfterWarn, "Repeated identical failure 3 times") {
		t.Fatalf("expected doom-loop recovery warning after 3rd identical failure, prompt:\n%s", promptAfterWarn)
	}
}

func TestMainTurnExploreStreakNudgeAndReset(t *testing.T) {
	t.Parallel()
	t.Run("nudges editing turn at step 5 and resets after edit", func(t *testing.T) {
		read := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
			return ToolResult{Value: map[string]any{"ok": true}}
		})
		readOp := protocol.ToolOperationReadFile
		read.Binding = &store.ApprovalBinding{Operation: &readOp}
		edit := objectTool("edit_file", false, false, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
			return ToolResult{Value: map[string]any{"edited": true}}
		})
		editOp := protocol.ToolOperationEditFile
		edit.Binding = &store.ApprovalBinding{Operation: &editOp}

		var scripts []script
		for i := range exploreEditWarnAt {
			scripts = append(scripts, response(call("r"+string(rune('a'+i)), "read_file", `{}`), finish()))
		}
		scripts = append(scripts,
			response(call("e1", "edit_file", `{}`), finish()),
			response(call("rafter", "read_file", `{}`), finish()),
			response(text("Done"), finish()),
		)
		model := &scriptedModel{scripts: scripts}
		fixture := newFixture(t, model, read, edit)
		fixture.start()
		fixture.waitRun(fixture.submit("Explore then edit"), protocol.ConversationStatusCompleted)

		for i := range exploreEditWarnAt {
			if strings.Contains(promptText(model.calls[i]), "Exploration check:") {
				t.Fatalf("unexpected exploration nudge on step %d", i+1)
			}
		}
		if got := promptText(model.calls[exploreEditWarnAt]); !strings.Contains(got, "If you already have enough evidence, start implementing on this step (or answer concisely if this is a read-only task) instead of broadening exploration.") {
			t.Fatalf("expected dual-mode exploration nudge after 5 read-only steps, prompt:\n%s", got)
		}
		// After edit_file on step 6, step 8 (after 1 more read_file) must not receive a second nudge.
		if strings.Count(promptText(model.calls[len(model.calls)-1]), "Exploration check:") != 1 {
			t.Fatalf("expected exploration streak to reset after edit_file, count=%d", strings.Count(promptText(model.calls[len(model.calls)-1]), "Exploration check:"))
		}
	})

	t.Run("nudges read-only turn at step 8 not step 5", func(t *testing.T) {
		read := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
			return ToolResult{Value: map[string]any{"ok": true}}
		})
		readOp := protocol.ToolOperationReadFile
		read.Binding = &store.ApprovalBinding{Operation: &readOp}

		var scripts []script
		for i := range exploreReadOnlyWarnAt {
			scripts = append(scripts, response(call("r"+string(rune('a'+i)), "read_file", `{}`), finish()))
		}
		scripts = append(scripts, response(text("Summary"), finish()))
		model := &scriptedModel{scripts: scripts}
		fixture := newFixture(t, model, read)
		fixture.start()
		fixture.waitRun(fixture.submit("Read-only audit"), protocol.ConversationStatusCompleted)

		if strings.Contains(promptText(model.calls[exploreEditWarnAt]), "Exploration check:") {
			t.Fatalf("read-only turn nudged too early at step %d", exploreEditWarnAt+1)
		}
		if got := promptText(model.calls[exploreReadOnlyWarnAt]); !strings.Contains(got, "Exploration check: you have spent 8 consecutive steps reading or searching (8 reads).") {
			t.Fatalf("expected read-only exploration nudge at step 9, prompt:\n%s", got)
		}
	})
}

func TestMainTurnDoomLoopResetsOnProgress(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	tool := objectTool("edit_step", false, false, func(_ context.Context, req canonical.ToolRequest) ToolResult {
		var args struct {
			OK bool `json:"ok"`
		}
		_ = json.Unmarshal(req.Arguments, &args)
		calls.Add(1)
		if args.OK {
			return ToolResult{Value: map[string]any{"ok": true}}
		}
		return ToolResult{Failure: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "bad"}}
	})
	model := &scriptedModel{scripts: []script{
		response(call("c1", "edit_step", `{"ok":false}`), finish()),
		response(call("c2", "edit_step", `{"ok":false}`), finish()),
		response(call("c3", "edit_step", `{"ok":false}`), finish()),
		response(call("c4", "edit_step", `{"ok":true}`), finish()), // resets streak
		response(call("c5", "edit_step", `{"ok":false}`), finish()),
		response(call("c6", "edit_step", `{"ok":false}`), finish()),
		response(call("c7", "edit_step", `{"ok":false}`), finish()),
		response(text("Recovered"), finish()),
	}}
	fixture := newFixture(t, model, tool)
	fixture.start()
	fixture.waitRun(fixture.submit("Recover"), protocol.ConversationStatusCompleted)
	if calls.Load() != 7 {
		t.Fatalf("expected all 7 tool calls to run after reset, got %d", calls.Load())
	}
}

func TestMainTurnStepLimit(t *testing.T) {
	t.Parallel()
	step := objectTool("tick", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"ok": true}}
	})
	var scripts []script
	for i := range 6 {
		scripts = append(scripts, response(call("t"+string(rune('0'+i)), "tick", `{}`), finish()))
	}
	model := &scriptedModel{scripts: scripts}
	fixture := newFixture(t, model, step)
	fixture.r.maxModelSteps = 3
	fixture.start()
	run := fixture.waitRun(fixture.submit("Loop forever"), protocol.ConversationStatusCompleted)
	if run.Error != nil {
		t.Fatalf("expected clean turn-limit completion, got error %+v", run.Error)
	}
	if len(model.calls) != 3 {
		t.Fatalf("expected exactly 3 model calls, got %d", len(model.calls))
	}
	foundNote := false
	for _, record := range fixture.state().Records {
		if record.Metadata.Runtime != nil && record.Metadata.Runtime.Notes != nil && record.Metadata.Runtime.Notes.TurnLimit {
			foundNote = true
		}
	}
	if !foundNote {
		t.Fatal("expected user-visible turn_limit note after reaching step limit")
	}
}

func TestMainTurnStepLimitResetsOnGuidanceAndCanDisable(t *testing.T) {
	t.Parallel()
	t.Run("guidance_resets_step_budget", func(t *testing.T) {
		t.Parallel()
		step2Started := make(chan struct{})
		releaseStep2 := make(chan struct{})
		step := objectTool("tick", true, true, func(_ context.Context, call canonical.ToolRequest) ToolResult {
			if call.ID == "t1" {
				close(step2Started)
				<-releaseStep2
			}
			return ToolResult{Value: map[string]any{"ok": true}}
		})
		model := &scriptedModel{scripts: []script{
			response(call("t0", "tick", `{}`), finish()),
			response(call("t1", "tick", `{}`), finish()),
			// Guidance joins here and resets x.modelSteps to 0.
			response(call("t2", "tick", `{}`), finish()),
			response(call("t3", "tick", `{}`), finish()),
			response(text("Completed after guidance"), finish()),
		}}
		fixture := newFixture(t, model, step)
		fixture.r.maxModelSteps = 3
		fixture.start()
		turn := fixture.submit("Start long work")
		select {
		case <-step2Started:
		case <-fixture.ctx.Done():
			t.Fatal("timed out waiting for step 2 tool")
		}
		fixture.command("guide_turn", &protocol.CommandGuideTurnPayload{
			Recipient: turn, ExpectedRevision: fixture.session.Revision, Message: protocol.ConversationInput{Text: "Keep going"},
		})
		close(releaseStep2)
		run := fixture.waitRun(turn, protocol.ConversationStatusCompleted)
		if run.Error != nil {
			t.Fatalf("unexpected error after guidance reset: %+v", run.Error)
		}
		if len(model.calls) != 5 {
			t.Fatalf("expected 5 model calls after guidance reset, got %d", len(model.calls))
		}
		for _, record := range fixture.state().Records {
			if record.Metadata.Runtime != nil && record.Metadata.Runtime.Notes != nil && record.Metadata.Runtime.Notes.TurnLimit {
				t.Fatal("guidance did not reset the model step counter")
			}
		}
	})

	t.Run("default_and_nonpositive_options_disable_limit", func(t *testing.T) {
		t.Parallel()
		def := New(nil, protocol.NodeID{}, "", nil, nil, Options{})
		if def.maxModelSteps != 0 {
			t.Fatalf("default MaxModelSteps = %d, want 0 (unlimited)", def.maxModelSteps)
		}
		neg := New(nil, protocol.NodeID{}, "", nil, nil, Options{MaxModelSteps: -1})
		if neg.maxModelSteps != 0 {
			t.Fatalf("negative MaxModelSteps should disable limit, got %d", neg.maxModelSteps)
		}
		explicit := New(nil, protocol.NodeID{}, "", nil, nil, Options{MaxModelSteps: 50})
		if explicit.maxModelSteps != 50 {
			t.Fatalf("explicit MaxModelSteps = %d, want 50", explicit.maxModelSteps)
		}
	})
}

func TestExplorationCallAndNudgeBranches(t *testing.T) {
	t.Parallel()
	// Deferred call_tool unwrapping.
	if exp, isRead := isExplorationCall(nil, canonical.ToolRequest{Name: "call_tool", Arguments: json.RawMessage(`{"name":"read_file"}`)}); !exp || !isRead {
		t.Fatalf("call_tool(read_file) = (%v, %v), want (true, true)", exp, isRead)
	}
	if exp, isRead := isExplorationCall(nil, canonical.ToolRequest{Name: "call_tool", Arguments: json.RawMessage(`{"name":"search_files"}`)}); !exp || isRead {
		t.Fatalf("call_tool(search_files) = (%v, %v), want (true, false)", exp, isRead)
	}
	if exp, _ := isExplorationCall(nil, canonical.ToolRequest{Name: "call_tool", Arguments: json.RawMessage(`{"name":"edit_file"}`)}); exp {
		t.Fatal("call_tool(edit_file) must not be classified as exploration")
	}

	// Plan mode / discussion forces read-only threshold and periodic repeat.
	x := &execution{
		tools: []Tool{objectTool("edit_file", false, false, nil)},
	}
	x.exploreStreak = exploreEditWarnAt
	if msg := exploreNudge(x, protocol.WorkModePlan, false); msg != "" {
		t.Fatalf("WorkModePlan should not nudge at edit threshold %d: %q", exploreEditWarnAt, msg)
	}
	if msg := exploreNudge(x, protocol.WorkModeCode, true); msg != "" {
		t.Fatalf("discussion should not nudge at edit threshold %d: %q", exploreEditWarnAt, msg)
	}
	x.exploreStreak = exploreReadOnlyWarnAt + exploreReadOnlyRepeatEvery
	if msg := exploreNudge(x, protocol.WorkModePlan, false); !strings.Contains(msg, "synthesize your findings") {
		t.Fatalf("expected repeat read-only nudge at streak %d, got %q", x.exploreStreak, msg)
	}
}

func TestTrackDoomLoopPayloadVariantsAndCancelExclusion(t *testing.T) {
	t.Parallel()
	calls := []canonical.ToolRequest{{Name: "tool_x", Arguments: json.RawMessage(`{"a":1}`)}}

	// Cancelled failures must never count toward doom loop.
	x := &execution{}
	cancelled := []ToolResult{{Failure: &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "cancelled"}}}
	for range doomLoopAbortAt + 1 {
		if trackDoomLoop(x, calls, cancelled) {
			t.Fatal("cancelled failure must not trigger doom loop")
		}
	}
	if x.doomStreak != 0 {
		t.Fatalf("doomStreak = %d after cancelled failures, want 0", x.doomStreak)
	}

	// map[string]any with nested error object gets warning appended at doomLoopWarnAt.
	xMap := &execution{}
	for i := 1; i <= doomLoopWarnAt; i++ {
		res := []ToolResult{{Error: true, Value: map[string]any{"error": map[string]any{"message": "boom"}}}}
		aborted := trackDoomLoop(xMap, calls, res)
		if aborted {
			t.Fatalf("unexpected abort at step %d", i)
		}
		if i == doomLoopWarnAt {
			m := res[0].Value.(map[string]any)
			if !strings.Contains(m["doom_loop_warning"].(string), "Repeated identical failure") {
				t.Fatalf("missing doom_loop_warning in %+v", m)
			}
			if !strings.Contains(m["error"].(map[string]any)["message"].(string), "Repeated identical failure") {
				t.Fatalf("missing appended error message in %+v", m)
			}
		}
	}

	// Generic scalar value falls back to structured warning map.
	xGen := &execution{}
	for i := 1; i <= doomLoopWarnAt; i++ {
		res := []ToolResult{{ReturnedError: true, Value: "raw-error"}}
		_ = trackDoomLoop(xGen, calls, res)
		if i == doomLoopWarnAt {
			m, ok := res[0].Value.(map[string]any)
			if !ok || m["result"] != "raw-error" || !strings.Contains(m["doom_loop_warning"].(string), "Repeated identical failure") {
				t.Fatalf("unexpected generic doom-loop wrapper: %#v", res[0].Value)
			}
		}
	}
}
