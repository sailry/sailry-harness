package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestColdPreviewPersisted(t *testing.T) {
	part := finish()
	part.ProviderMetadata = fantasy.ProviderMetadata{model.UsageMetadataKey: &model.UsageMetadata{
		Reported: true, Precise: true, Input: new(int64(115308)), Output: new(int64(184)), CacheRead: new(int64(6400)),
	}}
	scripted := &scriptedModel{scripts: []script{
		response(call("cold-probe", "probe", `{}`), part), response(text("Done."), finish()),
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
			if x.ColdPreviewBytes != 12<<10 {
				t.Fatal("missing cold preview budget", x.ColdPreviewBytes)
			}
			return
		}
	}
	t.Fatal("no persisted cold batch")
}

func TestColdPreviewEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*canonical.Record)
		want uint32
	}{
		{"unknown", func(r *canonical.Record) { r.MutableMessage().Usage.CacheRead = nil }, 0},
		{"write", func(r *canonical.Record) { r.MutableMessage().Usage.CacheWrite = new(uint64(80000)) }, 0},
		{"small", func(r *canonical.Record) { r.MutableMessage().Usage.Input = new(uint64(21000)) }, 0},
		{"invalid", func(r *canonical.Record) { r.MutableMessage().Usage.CacheRead = new(^uint64(0)) }, 0},
		{"interrupted", func(r *canonical.Record) { r.MutableMessage().Finish = new(canonical.Interrupted) }, 0},
		{"unreported", func(r *canonical.Record) {
			r.Metadata.Execution.Observation.Attempts = []protocol.ConversationObservationAttempt{{CacheReported: false}}
		}, 0},
		{"parallel", func(r *canonical.Record) {
			m := r.MutableMessage()
			for range 3 {
				m.Content = append(m.Content, m.Content[0])
			}
		}, 8 << 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := missBatch(1, 1, 115308, 6400, 0)[0]
			tc.edit(&r)
			if got := coldPreviewBytes(r, r.Message()); got != tc.want {
				t.Fatalf("budget=%d want %d", got, tc.want)
			}
		})
	}
}

func admissionPrompt(t *testing.T, records []canonical.Record, delegated bool) []byte {
	t.Helper()
	call, err := model.BuildVisibleProjectedCall(model.Binding{}, model.Request{Records: records, Delegated: delegated, System: "Fixed task"})
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := json.Marshal(call.Prompt)
	if err != nil {
		t.Fatal(err)
	}
	return prompt
}

func TestCacheLossAdmission(t *testing.T) {
	var history []canonical.Record
	var cache output.Cache
	var previous []canonical.Record
	for i, hit := range []uint64{112685, 0, 6400, 0, 108544, 111000} {
		pair := pressureExchange(i, uint64(119249+i*1000), fmt.Sprintf("src/%0120d.go", i))
		pair[0].Metadata.Execution.CostAwareAdmission = true
		pair[0].Metadata.Execution.Observation.ContextLimit = new(uint32(400000))
		pair[0].MutableMessage().Usage.CacheRead = &hit
		pair[0].Metadata.Execution.ColdPreviewBytes = coldPreviewBytes(pair[0], pair[0].Message())
		history = append(history, pair...)
		current := pressureProjection(history, &cache, true)
		if len(previous) > 0 && !reflect.DeepEqual(previous, current[:len(previous)]) {
			t.Errorf("batch %d changed earlier records", i)
		}
		value := current[len(current)-1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
		t.Logf("batch %d hit=%d bytes=%d", i, hit, len(value))
		if i >= 1 && i <= 3 && (len(value) > 12<<10 || !bytes.Contains(value, []byte("Next file page: read_file with offset="))) {
			t.Errorf("batch %d missing bounded, recoverable preview", i)
		}
		if (i == 0 || i >= 4) && !bytes.Contains(value, []byte("item160")) {
			t.Error("healthy hit did not recover normal preview")
		}
		previous = current
	}
	data, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	var restored []canonical.Record
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(previous, pressureProjection(restored, new(output.Cache), true)) {
		t.Fatal("replay changed admission")
	}
	for i := 0; i < len(history); i += 2 {
		history[i].Metadata.Execution.ColdPreviewBytes = 0
	}
	baseline := pressureProjection(history, new(output.Cache), true)
	for _, delegated := range []bool{false, true} {
		oldSize := len(admissionPrompt(t, baseline, delegated))
		newSize := len(admissionPrompt(t, previous, delegated))
		t.Logf("delegated=%t six-batch prompt bytes: %d -> %d", delegated, oldSize, newSize)
		if newSize >= oldSize {
			t.Fatal("model input did not shrink")
		}
	}
	for _, i := range []int{3, 5, 7} {
		full := baseline[i].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
		if !bytes.Contains(full, []byte("item160")) {
			t.Fatal("legacy preview changed")
		}
	}
	noRecovery := pressureProjection(restored, new(output.Cache), false)
	for _, i := range []int{3, 5, 7} {
		if !reflect.DeepEqual(noRecovery[i], baseline[i]) {
			t.Fatal("reduced result without recovery tool")
		}
	}
}

func stalledBoundary(previous, cached uint64) *protocol.ConversationResponsesBoundary {
	return &protocol.ConversationResponsesBoundary{
		PreviousRequestID: "previous", PreviousInputTokens: &previous, PreviousCachedInput: &cached,
		InstructionsEqual: true, ToolsEqual: true, CacheOptionsEqual: true, OtherFieldsEqual: true, CacheKeyState: "equal",
		SharedInputItems: 220, PreviousInputItems: 220, InputItems: 224,
		SharedInputBytes: new(uint64(350000)), InputItemBytes: &protocol.ConversationResponsesFieldBytes{Previous: 350000, Current: 365000},
	}
}

func TestStalledCacheNeedsEvidence(t *testing.T) {
	metered := stalledBoundary(88000, 72000)
	metered.InstructionsEqual = false
	if stalledCacheTail(metered, 96000, 72000) {
		t.Fatal("ignored changed request instructions")
	}
	metered.RuntimeMeterOnly = true
	if !stalledCacheTail(metered, 96000, 72000) {
		t.Fatal("request-only meter disabled cache protection")
	}
	for _, tc := range []struct {
		name   string
		change func(*protocol.ConversationResponsesBoundary)
	}{
		{"new turn", func(b *protocol.ConversationResponsesBoundary) { b.PreviousTurn = protocol.NewTurnID() }},
		{"new cache", func(b *protocol.ConversationResponsesBoundary) { b.CacheKeyState = "changed" }},
		{"changed tools", func(b *protocol.ConversationResponsesBoundary) { b.ToolsEqual = false }},
		{"changed old item", func(b *protocol.ConversationResponsesBoundary) { b.SharedInputItems-- }},
		{"changed model", func(b *protocol.ConversationResponsesBoundary) { b.OtherFieldsEqual = false }},
		{"unstable route", func(b *protocol.ConversationResponsesBoundary) {
			b.Transport = &protocol.ConversationResponsesTransport{PreviousStatus: 200, AffinityEqual: true}
		}},
		{"missing usage", func(b *protocol.ConversationResponsesBoundary) { b.PreviousInputTokens = nil }},
		{"cache advancing", func(b *protocol.ConversationResponsesBoundary) { *b.PreviousCachedInput -= 4096 }},
		{"small prior tail", func(b *protocol.ConversationResponsesBoundary) { *b.PreviousInputTokens = 74000 }},
		{"invalid prior usage", func(b *protocol.ConversationResponsesBoundary) { *b.PreviousInputTokens = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := stalledBoundary(88000, 72000)
			tc.change(b)
			if stalledCacheTail(b, 96000, 72000) {
				t.Fatal("incorrect stall detection")
			}
		})
	}
}

func parallelPreviewBatch(input, cached uint64, calls int) []canonical.Record {
	pair := measuredBatch(2, input, cached, 32000)
	m, results := pair[0].MutableMessage(), pair[1].MutableMessage()
	for i := 1; i < calls; i++ {
		extra := measuredBatch(i+2, input, cached, 32000)
		call, result := extra[0].Message().Content[0], extra[1].Message().Content[0]
		call.Index, result.Index = uint64(i), uint64(i)
		m.Content = append(m.Content, call)
		results.Content = append(results.Content, result)
	}
	m.PartCount, results.PartCount = uint64(len(m.Content)), uint64(len(results.Content))
	return pair
}

func TestRegressingCacheParallelAdmission(t *testing.T) {
	t.Parallel()
	// A stable prefix with fewer cache reads despite growth. Bound only
	// incoming parallel previews, not small conversations or isolated reads.
	for _, tc := range []struct {
		name                         string
		previous, hit, input, cached uint64
		calls                        int
		want                         uint32
	}{
		{"large regression", 250420, 239075, 255236, 238798, 4, 6 << 10},
		{"lower hit fallback", 250420, 239075, 266000, 180000, 4, 8 << 10},
		{"small conversation", 12000, 3000, 15500, 3300, 4, 0},
		{"small append large prior gap", 250420, 231075, 250450, 230950, 4, 8 << 10},
		{"flat gap too small", 100000, 93000, 104000, 93000, 4, 0},
		{"advancing but near full reuse", 166254, 155563, 183655, 164000, 4, 0},
		{"steady recovery", 166254, 155563, 171654, 158464, 4, 0},
		{"small increase", 166254, 155563, 168254, 155700, 4, 0},
		{"slow advance", 166254, 155563, 169655, 156506, 4, 6 << 10},
		{"slow advance single", 166254, 155563, 169655, 156506, 1, 0},
		{"stable gap", 166254, 155563, 169655, 158964, 4, 0},
		{"new work dominates", 166254, 155563, 184000, 158900, 4, 0},
		{"single read", 250420, 239075, 255236, 238798, 1, 0},
		{"small tail", 3042, 2917, 3058, 2915, 4, 0},
		{"recovering", 250420, 239075, 255236, 242000, 4, 0},
		{"new work only", 250420, 249000, 268000, 248500, 4, 0},
		{"zero reads below cold threshold", 21000, 0, 25000, 0, 4, 0},
		{"drop to zero below cold threshold", 21000, 10000, 25000, 0, 4, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := parallelPreviewBatch(tc.input, tc.cached, tc.calls)
			m := batch[0].Message()
			b := stalledBoundary(tc.previous, tc.hit)
			b.Transport = &protocol.ConversationResponsesTransport{PreviousStatus: 200, RouteEqual: true, AffinityEqual: true}
			batch[0].Metadata.Execution.Observation.Attempts[0].ResponsesBoundary = b
			if got := coldPreviewBytes(batch[0], m); got != tc.want {
				t.Fatalf("budget %d, want %d", got, tc.want)
			}
			b.AfterRestart = true
			if coldPreviewBytes(batch[0], m) != 0 {
				t.Fatal("used restart-only evidence")
			}
			b.AfterRestart, b.Transport = false, nil
			if coldPreviewBytes(batch[0], m) != 0 {
				t.Fatal("shortened without transport evidence")
			}
			b.Transport = &protocol.ConversationResponsesTransport{PreviousStatus: 200, RouteEqual: true, AffinityEqual: true}
			b.SharedInputItems--
			if coldPreviewBytes(batch[0], m) != 0 {
				t.Fatal("shortened a divergent prefix")
			}
		})
	}
}

func TestRegressingCacheDoesNotGrantGrace(t *testing.T) {
	t.Parallel()
	previous := measuredBatch(0, 250420, 239075, 4200)
	previous[0].Metadata.Execution.FoldAtCompaction = true
	admit := func(history, pair []canonical.Record) {
		prior := history[len(history)-2]
		usage := prior.Message().Usage
		b := stalledBoundary(*usage.Input, *usage.CacheRead)
		b.PreviousRequestID = prior.Metadata.Execution.Observation.ID
		b.Transport = &protocol.ConversationResponsesTransport{PreviousStatus: 200, RouteEqual: true, AffinityEqual: true}
		x := pair[0].Metadata.Execution
		x.Observation.Attempts[0].ResponsesBoundary = b
		x.FoldAtCompaction = true
		x.ColdPreviewBytes = coldPreviewBytes(pair[0], pair[0].Message())
		x.PreservePaidSegment = preservePaidSegment(history, pair[0])
	}
	for _, cached := range []uint64{238798, 202000, 80000} {
		pair := parallelPreviewBatch(255236, cached, 4)
		admit(previous, pair)
		x := pair[0].Metadata.Execution
		if x.ColdPreviewBytes == 0 || x.PreservePaidSegment {
			t.Errorf("cached=%d: preview-only regression changed the paid segment policy", cached)
		}
		if cached == 238798 {
			miss := measuredBatch(6, 260000, 0, 4200)
			admit(append(previous, pair...), miss)
			if !miss[0].Metadata.Execution.PreservePaidSegment {
				t.Fatal("high hit consumed the next cold batch's protection")
			}
		}
	}
}

func TestRegressingCachePreviewReplay(t *testing.T) {
	t.Parallel()
	history := measuredBatch(0, 250420, 239075, 4200)
	before := pressureProjection(history, new(output.Cache), true)
	pair := parallelPreviewBatch(255236, 238798, 4)
	m := pair[0].Message()
	x := pair[0].Metadata.Execution
	b := stalledBoundary(250420, 239075)
	b.Transport = &protocol.ConversationResponsesTransport{PreviousStatus: 200, RouteEqual: true, AffinityEqual: true}
	x.Observation.Attempts[0].ResponsesBoundary = b
	history = append(history, pair...)
	// Replaying a batch admitted by the previous policy must retain its 8 KiB
	// previews even when the new policy would select a smaller budget.
	x.ColdPreviewBytes = 8 << 10
	baseline := pressureProjection(history, new(output.Cache), true)
	legacy := baseline[len(baseline)-1].Message().Content[0].Data.(*canonical.ToolResponse)
	if n := len(legacy.Result.Value); n <= 6<<10 || n > 8<<10 {
		t.Fatalf("changed the stored legacy budget: %d bytes", n)
	}
	withoutRecovery := admissionPrompt(t, pressureProjection(history, new(output.Cache), false), false)
	x.ColdPreviewBytes = coldPreviewBytes(pair[0], m)
	if !bytes.Equal(withoutRecovery, admissionPrompt(t, pressureProjection(history, new(output.Cache), false), false)) {
		t.Fatal("reduced a parallel batch without recovery")
	}
	projected := pressureProjection(history, new(output.Cache), true)
	if !reflect.DeepEqual(before, projected[:len(before)]) {
		t.Fatal("previous input changed")
	}
	if len(projected[len(projected)-1].Message().Content) != 4 {
		t.Fatal("lost a parallel result")
	}
	for i, block := range projected[len(projected)-1].Message().Content {
		value := block.Data.(*canonical.ToolResponse).Result.Value
		source := pair[1].Message().Content[i].Data.(*canonical.ToolResponse)
		var page struct {
			Output protocol.ToolOutputOutputReference `json:"output"`
		}
		if len(value) > 6<<10 || json.Unmarshal(value, &page) != nil || page.Output.Call != source.ID || page.Output.Revision != source.Revision || len(source.Result.Value) < 32000 {
			t.Fatal("lost recoverable preview")
		}
	}
	data, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	var restored []canonical.Record
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	want := admissionPrompt(t, projected, false)
	if !bytes.Equal(want, admissionPrompt(t, pressureProjection(restored, new(output.Cache), true), false)) {
		t.Fatal("replay changed model input")
	}
	original := admissionPrompt(t, baseline, false)
	if len(want) >= len(original) {
		t.Fatal("no preview saving")
	}
	t.Logf("four parallel results: serialized model prompt %d -> %d bytes", len(original), len(want))
}

func TestStalledCacheAdmission(t *testing.T) {
	const cached = 72192
	var history, prior []canonical.Record
	var cache output.Cache
	var previousInput, previousHit uint64
	for i, tail := range []uint64{15116, 23209, 26210, 31912, 2500} {
		hit := uint64(cached)
		if i == 4 {
			hit = previousInput
		}
		input := hit + tail
		pair := pressureExchange(i, input, fmt.Sprintf("src/%0120d.go", i))
		x := pair[0].Metadata.Execution
		x.CostAwareAdmission = true
		x.Observation.ContextLimit = new(uint32(400000))
		pair[0].MutableMessage().Usage.CacheRead = &hit
		if i > 0 {
			x.Observation.Attempts = []protocol.ConversationObservationAttempt{{CacheReported: true, Outcome: protocol.ConversationObservationOutcomeSucceeded, ResponsesBoundary: stalledBoundary(previousInput, previousHit)}}
		}
		x.ColdPreviewBytes = coldPreviewBytes(pair[0], pair[0].Message())
		history = append(history, pair...)
		current := pressureProjection(history, &cache, true)
		if len(prior) > 0 && !reflect.DeepEqual(prior, current[:len(prior)]) {
			t.Fatal("previous results changed")
		}
		value := current[len(current)-1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
		t.Logf("batch %d: cached=%d tail=%d preview bytes=%d", i, hit, tail, len(value))
		if i > 0 && i < 4 {
			if len(value) > 12<<10 || !bytes.Contains(value, []byte("Next file page: read_file with offset=")) {
				t.Error("unbounded or unrecoverable stalled preview")
			}
		} else if !bytes.Contains(value, []byte("item160")) {
			t.Error("healthy or initial preview shortened")
		}
		prior, previousInput, previousHit = current, input, hit
	}
	data, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	var replay []canonical.Record
	if err = json.Unmarshal(data, &replay); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(prior, pressureProjection(replay, new(output.Cache), true)) {
		t.Fatal("reopened history changed preview sizes")
	}
	for i := 0; i < len(replay); i += 2 {
		replay[i].Metadata.Execution.ColdPreviewBytes = 0
	}
	baseline := pressureProjection(replay, new(output.Cache), true)
	before, after := len(admissionPrompt(t, baseline, false)), len(admissionPrompt(t, prior, false))
	t.Logf("serialized prompt bytes %d -> %d", before, after)
	if after >= before {
		t.Error("stalled batches did not save any input")
	}
	// Compare model input, not local receipts: only history records the new budget.
	noRecovery := pressureProjection(history, new(output.Cache), false)
	if !bytes.Equal(admissionPrompt(t, baseline, false), admissionPrompt(t, noRecovery, false)) {
		t.Error("reduced model input without a recovery tool")
	}
}

func TestPartialMissStablePrefix(t *testing.T) {
	var records []canonical.Record
	for i := range 51 {
		records = append(records, missBatch(i, 1, 110000, 99000, 5400)...)
	}
	previous := records[len(records)-2]
	before := pressureProjection(records, new(output.Cache), true)
	low := missBatch(51, 2, 115308, 6400, 32000)
	x := low[0].Metadata.Execution
	b := &protocol.ConversationResponsesBoundary{
		PreviousTurn: previous.Turn, PreviousRequestID: previous.Metadata.Execution.Observation.ID,
		InstructionsEqual: true, ToolsEqual: true, CacheOptionsEqual: true, CacheKeyState: "equal",
		SharedInputItems: 220, PreviousInputItems: 221, InputItems: 225,
		SharedInputBytes: new(uint64(799847)), InputItemBytes: &protocol.ConversationResponsesFieldBytes{Previous: 800000, Current: 820000},
	}
	x.Observation.Attempts = []protocol.ConversationObservationAttempt{{CacheReported: true, Outcome: protocol.ConversationObservationOutcomeSucceeded, ResponsesBoundary: b}}
	x.ColdPreviewBytes = coldPreviewBytes(low[0], low[0].Message())
	extended := append(records, low...)
	got := pressureProjection(extended, new(output.Cache), true)
	changed := 0
	for i := 1; i < len(before); i += 2 {
		if !reflect.DeepEqual(before[i], got[i]) {
			changed++
		}
	}
	t.Logf("stable prefix, partial miss: %d/51 historical results changed", changed)
	if changed != 0 {
		t.Error("rewrote old outputs on a transient partial miss")
	}
	oldPrompt := admissionPrompt(t, before, false)
	if !bytes.HasPrefix(admissionPrompt(t, got, false), oldPrompt[:len(oldPrompt)-1]) {
		t.Error("model prompt lost its earlier prefix")
	}
	for _, hit := range []uint64{6400, 112000} {
		later := missBatch(52, 2, 119000, hit, 5400)
		replay := pressureProjection(append(extended, later...), new(output.Cache), true)
		if reflect.DeepEqual(before[1], replay[1]) != (hit == 112000) {
			t.Error("incorrect grace expiry", hit)
		}
	}
	x.ColdPreviewBytes = 0
	if protectCrossTurnMiss(previous, low[0], low[0].Message()) {
		t.Error("changed legacy admission")
	}
	x.ColdPreviewBytes = coldPreviewBytes(low[0], low[0].Message())
	b.AfterRestart = true
	if protectCrossTurnMiss(previous, low[0], low[0].Message()) {
		t.Error("restart diagnostics changed partial miss admission")
	}
	b.AfterRestart = false
	b.CacheKeyState = "changed"
	if protectCrossTurnMiss(previous, low[0], low[0].Message()) {
		t.Error("protected a different key")
	}
	b.CacheKeyState = "equal"
	b.SharedInputBytes = new(uint64(10000))
	if protectCrossTurnMiss(previous, low[0], low[0].Message()) {
		t.Error("protected a replaced prefix")
	}
}
