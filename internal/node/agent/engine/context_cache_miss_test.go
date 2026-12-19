package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func missBatch(i int, turn byte, input, cached uint64, size int) []canonical.Record {
	pair := pressureExchange(i, input, "sample.go")
	pair[0].Turn, pair[1].Turn = protocol.TurnID{turn}, protocol.TurnID{turn}
	x := pair[0].Metadata.Execution
	x.Observation.Turn = pair[0].Turn
	x.Observation.ContextLimit = new(uint32(400000))
	x.CostAwareAdmission = true
	m := pair[0].MutableMessage()
	m.Usage.CacheRead = &cached
	m.Usage.Pricing = costReceipt(input-cached, cached/20)
	call := m.Content[0].Data.(*canonical.ToolRequest)
	call.Name = "git_diff"
	pair[1].Message().Content[0] = responseBlock(0, *call, ToolResult{Value: map[string]any{"diff": fmt.Sprintf("start-%d:%s:end", i, strings.Repeat("x", size))}})
	return pair
}

func TestContextPressureCrossTurnMiss(t *testing.T) {
	var history []canonical.Record
	for i := range 51 {
		history = append(history, missBatch(i, 1, 155000, 10167, 5400)...)
	}
	// Final replies do not have a tool batch or the admission version bit.
	last := missBatch(51, 1, 162646, 151602, 0)[0]
	last.Metadata.Execution.CostAwareAdmission = false
	last.MutableMessage().Content = []canonical.Block{canonical.Text(0, "Done.")}
	history = append(history, last)
	var cache output.Cache
	before := pressureProjection(history, &cache, true)
	zero := missBatch(52, 2, 163834, 0, 50000)
	attempt := protocol.DefaultConversationObservationAttempt()
	attempt.Outcome = protocol.ConversationObservationOutcomeSucceeded
	attempt.CacheReported = true
	attempt.ResponsesBoundary = &protocol.ConversationResponsesBoundary{
		PreviousTurn: last.Turn, PreviousRequestID: last.Metadata.Execution.Observation.ID,
		InstructionsEqual: true, ToolsEqual: true, CacheOptionsEqual: true,
		SharedInputItems: 732, PreviousInputItems: 733, InputItems: 735,
	}
	zero[0].Metadata.Execution.Observation.Attempts = []protocol.ConversationObservationAttempt{attempt}
	extended := append(history, zero...)
	got := pressureProjection(extended, &cache, true)
	changes := 0
	for i := 1; i < len(before); i += 2 {
		if !reflect.DeepEqual(before[i], got[i]) {
			changes++
		}
	}
	t.Logf("after one measured zero: %d/51 previous tool results changed", changes)
	if changes != 0 || !reflect.DeepEqual(before, got[:len(before)]) {
		t.Fatal("cross-turn miss invalidated the paid prefix")
	}
	value := got[len(got)-1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
	if len(value) > 16<<10 || !bytes.Contains(value, []byte("read_tool_output")) || !bytes.Contains(value, []byte(":end")) {
		t.Fatal("missing reduced, recoverable admission")
	}
	raw, err := json.Marshal(extended)
	if err != nil {
		t.Fatal(err)
	}
	var replay []canonical.Record
	if err := json.Unmarshal(raw, &replay); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, pressureProjection(replay, new(output.Cache), true)) {
		t.Fatal("persisted replay changed the admission")
	}
	for _, tc := range []struct {
		name            string
		cached, removed uint64
		stable          bool
	}{
		{"recovery", 161000, 0, true},
		{"second zero", 0, 0, false},
		{"recorded old rewrite", 6400, 51, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := missBatch(53, 2, 165000, tc.cached, 5400)
			if tc.removed > 0 {
				attempt.ResponsesBoundary = &protocol.ConversationResponsesBoundary{
					PreviousRequestID: zero[0].Metadata.Execution.Observation.ID,
					InputChanges: []protocol.ConversationResponsesInputChange{{
						Kind:    protocol.ConversationResponsesInputToolOutput,
						Removed: protocol.ConversationResponsesInputSize{Items: tc.removed},
					}},
				}
				next[0].Metadata.Execution.Observation.Attempts = []protocol.ConversationObservationAttempt{attempt}
			}
			result := pressureProjection(append(extended, next...), new(output.Cache), true)
			if reflect.DeepEqual(before, result[:len(before)]) != tc.stable {
				t.Fatal("unexpected protection after a second request")
			}
			if tc.removed > 0 {
				// The legacy fold protected the zero-hit batch, not the next one.
				replay[len(history)].Metadata.Execution.CostAwareAdmission = false
				legacy := pressureProjection(replay, new(output.Cache), true)
				for i := 1; i < len(legacy); i++ {
					if i != len(history) && !reflect.DeepEqual(legacy[i], result[i]) {
						t.Fatalf("replayed output differs at %d", i)
					}
				}
			}
		})
	}
}

func TestContextPressureMissEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*canonical.Record, *canonical.Record)
		want   bool
	}{
		{"same scope", func(p, c *canonical.Record) {}, true},
		{"unpriced hot", func(p, c *canonical.Record) { p.MutableMessage().Usage.Pricing = nil }, true},
		{"full price", func(p, c *canonical.Record) { p.MutableMessage().Usage.Pricing = costReceipt(11044, 151602) }, false},
		{"stale model", func(p, c *canonical.Record) { p.Metadata.Execution.Observation.Model = "other" }, false},
		{"changed source", func(p, c *canonical.Record) {
			p.Metadata.Execution.Source = &canonical.ModelSource{Model: "fixture"}
			c.Metadata.Execution.Source = &canonical.ModelSource{Model: "fixture", Name: "alternate"}
		}, false},
		{"changed window", func(p, c *canonical.Record) { p.Metadata.Execution.Observation.ContextLimit = new(uint32(500000)) }, false},
		{"same turn", func(p, c *canonical.Record) { c.Turn = p.Turn }, false},
		{"old policy", func(p, c *canonical.Record) { c.Metadata.Execution.CostAwareAdmission = false }, false},
		{"unreported", func(p, c *canonical.Record) { c.MutableMessage().Usage.CacheRead = nil }, false},
		{"invalid counts", func(p, c *canonical.Record) { c.MutableMessage().Usage.CacheWrite = new(uint64(163835)) }, false},
		{"partial", func(p, c *canonical.Record) { c.MutableMessage().Usage.CacheRead = new(uint64(6400)) }, false},
		{"interrupted", func(p, c *canonical.Record) { c.MutableMessage().Finish = new(canonical.Interrupted) }, false},
		{"failed previous", func(p, c *canonical.Record) { p.MutableMessage().Finish = new(canonical.Failed) }, false},
		{"no previous", func(p, c *canonical.Record) { *p = canonical.Record{} }, false},
		{"restart diagnostics preserve zero-hit fallback", func(p, c *canonical.Record) {
			b := &protocol.ConversationResponsesBoundary{AfterRestart: true, PreviousTurn: p.Turn, PreviousRequestID: p.Metadata.Execution.Observation.ID}
			c.Metadata.Execution.Observation.Attempts = []protocol.ConversationObservationAttempt{{CacheReported: true, ResponsesBoundary: b}}
		}, true},
		{"changed prefix", func(p, c *canonical.Record) {
			boundary := &protocol.ConversationResponsesBoundary{
				PreviousTurn: p.Turn, PreviousRequestID: p.Metadata.Execution.Observation.ID,
				SharedInputItems: 4, PreviousInputItems: 733, InstructionsEqual: true, ToolsEqual: true, CacheOptionsEqual: true,
			}
			c.Metadata.Execution.Observation.Attempts = []protocol.ConversationObservationAttempt{{CacheReported: true, ResponsesBoundary: boundary}}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prior := missBatch(10, 1, 162646, 151602, 10)[0]
			current := missBatch(11, 2, 163834, 0, 10)[0]
			tc.change(&prior, &current)
			if got := protectCrossTurnMiss(prior, current, current.Message()); got != tc.want {
				t.Fatalf("protection=%t, want %t", got, tc.want)
			}
		})
	}
}

func TestContextPressureCrossTurnMissHardLimit(t *testing.T) {
	var records []canonical.Record
	// Under window pressure every hot batch is admitted at 16 KiB. The
	// zero-hit batch must still cross the 512 KiB limit on batch 32.
	for i := range 31 {
		records = append(records, missBatch(i, 1, 300000, 290000, 50000)...)
	}
	before := pressureProjection(records, new(output.Cache), true)
	if !bytes.Contains(before[1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value, []byte("start-0")) {
		t.Fatal("fixture folded before the hard limit")
	}
	after := pressureProjection(append(records, missBatch(31, 2, 301000, 0, 50000)...), new(output.Cache), true)
	if reflect.DeepEqual(before[1], after[1]) {
		t.Fatal("one miss overrode the admitted-byte limit")
	}
}

func TestContextPressureDelegatedPrefix(t *testing.T) {
	// Repeated small hits do not, by themselves, trigger any rewrite. Compare
	// the actual model prompt as well as the engine projection, without I/O.
	var records []canonical.Record
	var cache output.Cache
	var prior []canonical.Record
	var previous []byte
	for i := range 12 {
		records = append(records, missBatch(i, 1, 30000+uint64(i)*2000, 10167, 5400)...)
		projected := pressureProjection(records, &cache, true)
		if i > 0 && !reflect.DeepEqual(prior, projected[:len(prior)]) {
			t.Fatalf("changed child projection at batch %d", i)
		}
		call, err := model.BuildVisibleProjectedCall(model.Binding{}, model.Request{Delegated: true, Records: projected, System: "Fixed delegated task"})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(call.Prompt)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && !bytes.HasPrefix(encoded, previous[:len(previous)-1]) {
			t.Fatalf("changed child prompt at batch %d", i)
		}
		previous = encoded
		prior = projected
	}
	t.Logf("12 delegated batches with cache_read=10167: no prefix changes, final prompt JSON %d bytes", len(previous))
}
