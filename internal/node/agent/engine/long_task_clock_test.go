package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func submitClockTurn(f *engineFixture) protocol.TurnID {
	in := protocol.DefaultConversationInput()
	in.Text, in.LongTask = "Check the job when ready", true
	out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: in})
	return out.Data.(protocol.QueuedTurn).ID
}

func TestLongTaskClockLifecycle(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Ready"), finish()),
		response(call("now", clockTimeTool, "{}"), finish()),
		response(call("pause", clockSleepTool, `{"duration_ms":60000}`), finish()),
		response(text("Done"), finish()),
		response(text("Next"), finish()),
	}}
	f := newFixture(t, m)
	f.start()
	f.waitRun(f.submit("Start"), protocol.ConversationStatusCompleted)
	turn := submitClockTurn(f)
	select {
	case wait := <-f.r.clock.(*manualClock).waits:
		if wait.duration != time.Minute || m.count() != 3 {
			t.Fatalf("wait=%v, calls=%d", wait.duration, m.count())
		}
		close(wait.advance)
	case <-f.ctx.Done():
		t.Fatal("no clock wait")
	}
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if _, ok := lastWorkReceipt(currentTaskRecords(f.state().Records, turn)); ok {
		t.Fatal("a clock reading or sleep counted as work")
	}
	f.waitRun(f.submit("Ordinary"), protocol.ConversationStatusCompleted)
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) != 5 {
		t.Fatal(len(m.calls))
	}
	for i, c := range m.calls {
		active := i > 0 && i < 4
		for _, tool := range []string{clockTimeTool, clockSleepTool} {
			if slices.Contains(offeredNames(c), tool) != active {
				t.Fatalf("step %d wrong exposure of %s", i, tool)
			}
		}
		if systemMessageText(c) != systemMessageText(m.calls[0]) {
			t.Fatal("system prefix changed")
		}
		p := promptText(c)
		if strings.Count(p, "Long task for this turn only") != []int{0, 1, 1, 1, 1}[i] || strings.Contains(p, "name=\"long_task\">\nCleared") != (i == 4) {
			t.Fatalf("step %d directive scope", i)
		}
		if i == 3 {
			for _, needle := range []string{"current_time", "remaining_ms", "elapsed_ms", "step: 3", "elapsed: 60s", "remaining: 86339s"} {
				if !strings.Contains(p, needle) {
					t.Errorf("missing %q in step 3", needle)
				}
			}
			if strings.Count(p, "<runtime-meter>") != 1 {
				t.Error("expected a single meter")
			}
		} else if strings.Contains(p, "remaining: ") {
			t.Errorf("unexpected time budget at step %d", i)
		}
	}
}

func TestLongTaskClockInterrupt(t *testing.T) {
	for _, kind := range []string{"guide", "queue", "stop"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			m := &scriptedModel{scripts: []script{
				response(call("wait", clockSleepTool, `{"duration_ms":3600000}`), finish()),
				response(text("Redirected"), finish()),
			}}
			f := newFixture(t, m)
			f.start()
			turn := submitClockTurn(f)
			select {
			case <-f.r.clock.(*manualClock).waits:
			case <-f.ctx.Done():
				t.Fatal("sleep never started")
			}
			switch kind {
			case "stop":
				f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn})
				f.waitRun(turn, protocol.ConversationStatusCancelled)
				if m.count() != 1 {
					t.Fatal("stopped turn restarted")
				}
				return
			case "guide":
				f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: turn, ExpectedRevision: f.session.Revision, Message: protocol.ConversationInput{Text: "Summarize now"}})
			case "queue":
				f.steerQueued(turn, f.queueForSteering("Summarize now"))
			}
			f.waitRun(turn, protocol.ConversationStatusCompleted)
			m.mu.Lock()
			defer m.mu.Unlock()
			if len(m.calls) != 2 || !strings.Contains(promptText(m.calls[1]), "Summarize now") || !strings.Contains(promptText(m.calls[1]), `"interrupted":true`) {
				t.Fatal("guidance did not replace the wait")
			}
		})
	}
}

func TestLongTaskClockBudget(t *testing.T) {
	t.Parallel()
	c := &manualClock{}
	r := &Runtime{clock: c}
	x := &execution{persistence: longTask{mode: model.PersistentCodex, deadline: c.Now().Add(time.Minute)}}
	tools := r.clockTools(x)
	sleep := findTool(tools, clockSleepTool)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for _, arg := range []string{`{}`, `{"duration_ms":-1}`, `{"duration_ms":0}`, `{"duration_ms":60000}`, `{"duration_ms":9223372036854775807}`} {
		result := sleep.Execute(ctx, canonical.ToolRequest{Arguments: json.RawMessage(arg)})
		if ctx.Err() != nil {
			t.Fatalf("invalid delay reached the clock for %s", arg)
		}
		if result.Failure == nil && !result.Error {
			t.Fatalf("unexpected success for %s", arg)
		}
	}
	x.persistence.mode = model.PersistentResponses
	if res := findTool(tools, clockTimeTool).Execute(t.Context(), canonical.ToolRequest{}); res.Failure == nil && !res.Error {
		t.Fatal("hosted clock exposed local tool")
	}
}
