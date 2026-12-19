package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func measuredBatch(step int, input, cached uint64, size int) []canonical.Record {
	batch := missBatch(step, 2, input, cached, size)
	x := batch[0].Metadata.Execution
	x.Observation.Attempts = []protocol.ConversationObservationAttempt{{
		Index: 1, Outcome: protocol.ConversationObservationOutcomeSucceeded, CacheReported: true,
		Usage: &protocol.ConversationUsage{Input: input, CachedInput: cached},
	}}
	x.HotPrefixReserve = hotPrefixReserve(batch[0], batch[0].Message())
	return batch
}

// A long existing segment followed by a successful, heavily cached tool call.
// Only the incoming batch opts in; old records cannot be rewritten on upgrade.
func TestContextPressurePaidSegment(t *testing.T) {
	t.Parallel()
	var history []canonical.Record
	for i := range 107 {
		history = append(history, missBatch(i, 1, 140000, 130000, 4850)...)
	}
	var cache output.Cache
	before := pressureProjection(history, &cache, true)
	previous := admissionPrompt(t, before, false)
	dip := measuredBatch(107, 150000, 134700, 50000)
	if got := pressureProjection(append(history, dip...), new(output.Cache), true); reflect.DeepEqual(before[1], got[1]) {
		t.Fatal("89.8% hit started a new reserve")
	}
	batch := measuredBatch(107, 143474, 133072, 50000)
	history = append(history, batch...)
	after := pressureProjection(history, &cache, true)
	changed := 0
	for i := 1; i < len(before); i += 2 {
		if !reflect.DeepEqual(before[i], after[i]) {
			changed++
		}
	}
	next := admissionPrompt(t, after, false)
	t.Logf("changed old results: %d/107; prompt JSON bytes: %d -> %d", changed, len(previous), len(next))
	if changed != 0 || !bytes.HasPrefix(next, previous[:len(previous)-1]) {
		t.Fatal("crossing the normal byte threshold invalidated the paid prompt")
	}
	if !reflect.DeepEqual(after, pressureProjection(history, new(output.Cache), true)) {
		t.Fatal("fresh replay disagrees")
	}
	preview := after[len(after)-1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
	if len(preview) > 8<<10 || !json.Valid(preview) || !bytes.Contains(preview, []byte("read_tool_output")) || !bytes.Contains(preview, []byte("start-107")) || !bytes.Contains(preview, []byte(":end")) {
		t.Fatalf("new result needs a bounded recoverable preview, got %d bytes", len(preview))
	}
	var page struct {
		Output protocol.ToolOutputOutputReference `json:"output"`
	}
	source := batch[1].Message().Content[0].Data.(*canonical.ToolResponse)
	if json.Unmarshal(preview, &page) != nil || page.Output.Call != source.ID || page.Output.Revision != source.Revision || len(source.Result.Value) < 50000 {
		t.Fatal("missing original or recovery reference")
	}
	normal := new(output.Cache).Project(model.VisibleAnsweredRecords(history))
	if noRead := pressureProjection(history, new(output.Cache), false); !reflect.DeepEqual(noRead, normal) {
		t.Fatal("changed the standard renderer without a recovery tool")
	}
	data, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	var restored []canonical.Record
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(next, admissionPrompt(t, pressureProjection(restored, new(output.Cache), true), false)) {
		t.Fatal("stored policy did not survive replay")
	}
	// Older builds never reserved extra space. A later hit must not expand
	// results already replaced by receipts under the original policy.
	batch[0].Metadata.Execution.HotPrefixReserve = false
	legacy := pressureProjection(history, new(output.Cache), true)
	if reflect.DeepEqual(before[1], legacy[1]) {
		t.Fatal("legacy projection did not fold at 512 KiB")
	}
	later := pressureProjection(append(history, measuredBatch(108, 145000, 134000, 50000)...), new(output.Cache), true)
	if !reflect.DeepEqual(legacy, later[:len(legacy)]) {
		t.Fatal("reopened a legacy receipt")
	}
}

func TestContextPressureReserveBounds(t *testing.T) {
	t.Parallel()
	var history []canonical.Record
	// Six 50 KB results cross 256 KiB of raw work. Charge the first six
	// at 32 KiB, then 51 at 16 KiB, leaving 16 KiB in the reserve.
	for i := range 57 {
		history = append(history, measuredBatch(i, 143474, 133072, 50000)...)
	}
	before := pressureProjection(history, new(output.Cache), true)
	if !bytes.Contains(before[1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value, []byte("start-0")) {
		t.Fatal("hot segment folded prematurely")
	}
	for _, tc := range []struct {
		name          string
		input, cached uint64
		size          int
		keep          bool
	}{
		{"below cap", 144000, 135000, 1500, true},
		{"small dip", 150000, 134700, 1500, true},
		{"continuation floor", 150000, 127500, 1500, true},
		{"below floor", 150000, 127499, 1500, false},
		{"absolute byte cap", 144000, 135000, 50000, false},
		{"window pressure", 260000, 250000, 1500, false},
		{"cold", 144000, 0, 1500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			more := append(history, measuredBatch(57, tc.input, tc.cached, tc.size)...)
			got := pressureProjection(more, new(output.Cache), true)
			if reflect.DeepEqual(before, got[:len(before)]) != tc.keep {
				t.Fatal("wrong reserve boundary")
			}
		})
	}
}

func TestContextPressureReserveEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*canonical.Record)
	}{
		{"retry", func(r *canonical.Record) { r.Metadata.Execution.Observation.Attempts[0].Index++ }},
		{"missing counter", func(r *canonical.Record) { r.Metadata.Execution.Observation.Attempts[0].CacheReported = false }},
		{"conflicting usage", func(r *canonical.Record) { r.Metadata.Execution.Observation.Attempts[0].Usage.Input++ }},
		{"small window", func(r *canonical.Record) { r.Metadata.Execution.Observation.ContextLimit = new(uint32(256000)) }},
		{"full price", func(r *canonical.Record) { r.MutableMessage().Usage.Pricing = costReceipt(10402, 133072) }},
		{"interrupted", func(r *canonical.Record) { r.MutableMessage().Finish = new(canonical.Interrupted) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := measuredBatch(0, 143474, 133072, 4000)[0]
			tc.edit(&r)
			if hotPrefixReserve(r, r.Message()) {
				t.Fatal("granted reserve without a valuable hit")
			}
		})
	}
}

func TestContextPressureReservePersisted(t *testing.T) {
	t.Parallel()
	part := finish()
	part.ProviderMetadata = fantasy.ProviderMetadata{model.UsageMetadataKey: &model.UsageMetadata{
		Reported: true, Precise: true, Input: new(int64(143474)), Output: new(int64(504)), Total: new(int64(143978)), CacheRead: new(int64(133072)),
	}}
	scripted := &scriptedModel{scripts: []script{
		response(call("reserve-probe", "probe", `{}`), part), response(text("Done."), finish()),
	}}
	probe := objectTool("probe", true, true, func(context.Context, canonical.ToolRequest) ToolResult {
		return ToolResult{Format: canonical.JSON, Value: "ok"}
	})
	f := newFixture(t, scripted, probe)
	setWorkingSetWindow(t, f)
	f.start()
	turn := f.submit("Run the probe.")
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	for _, r := range f.state().Records {
		if x := r.Metadata.Execution; r.Turn == turn && x != nil && x.CostAwareAdmission {
			if !x.HotPrefixReserve || !x.FoldAtCompaction || x.ColdPreviewBytes != 0 {
				t.Fatal("missing persisted hot prefix decision")
			}
			return
		}
	}
	t.Fatal("no measured tool batch")
}
