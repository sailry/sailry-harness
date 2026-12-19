package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestContextPressureSingleCheckpoint(t *testing.T) {
	t.Parallel()
	binding := model.Binding{Config: protocol.SessionConfig{Model: "fixture"}, Provider: protocol.ConversationProvider{Models: []protocol.ConversationModel{{ID: "fixture", Context: 400000}}}}
	policy := store.CompactionPolicy{Percent: 80}
	var history []canonical.Record
	var cache output.Cache
	for i := range 57 {
		history = append(history, measuredBatch(i, 143474, 133072, 50000)...)
	}
	before := pressureProjection(history, &cache, true)
	for _, cached := range []uint64{0, 141000} {
		batch := measuredBatch(57, 150000, cached, 50000)
		m := batch[0].MutableMessage()
		m.Usage.Total = new(uint64(150000))
		m.Usage.Pricing = nil
		batch[0].Metadata.Execution.FoldAtCompaction = deferToolFold(binding, policy, history, batch[0])
		// Price is added after inference. A full-price read is not a saving.
		m.Usage.Pricing = costReceipt(150000-cached, cached)
		got := pressureProjection(append(history, batch...), &cache, true)
		if reflect.DeepEqual(before, got[:len(before)]) {
			t.Fatal("delayed pressure for a cold or full-price read")
		}
	}
	for _, step := range []struct{ input, cached uint64 }{{150000, 141000}, {160000, 102528}, {260000, 245000}, {311000, 300000}} {
		batch := measuredBatch(len(history)/2, step.input, step.cached, 50000)
		batch[0].MutableMessage().Usage.Total = &step.input
		batch[0].Metadata.Execution.FoldAtCompaction = deferToolFold(binding, policy, history, batch[0])
		history = append(history, batch...)
		if shouldCompact(binding, store.AgentState{Records: history}, policy) {
			t.Fatal("unexpected summary request")
		}
		got := pressureProjection(history, &cache, true)
		if !reflect.DeepEqual(before, got[:len(before)]) {
			t.Fatalf("old results folded independently of compaction at %d input tokens", step.input)
		}
		before = got
	}
	if !reflect.DeepEqual(before, pressureProjection(history, new(output.Cache), true)) {
		t.Fatal("replay changed the pre-summary prefix")
	}
	last := measuredBatch(len(history)/2, 320000, 300000, 7000)
	last[0].MutableMessage().Usage.Total = new(uint64(320000))
	last[0].Metadata.Execution.FoldAtCompaction = deferToolFold(binding, policy, history, last[0])
	history = append(history, last...)
	if !shouldCompact(binding, store.AgentState{Records: history}, policy) {
		t.Fatal("missed configured threshold")
	}
	if got := pressureProjection(history, &cache, true); !reflect.DeepEqual(before, got[:len(before)]) {
		t.Fatal("changed prefix on the way to the summary")
	}
	checkpoint := canonical.NewRecord(last[0].Turn, "compaction", &canonical.Compaction{Boundary: history[len(history)-7].ID, Summary: canonical.NewMessage(canonical.User, canonical.Text(0, "Saved summary"))}, manualNow())
	history = append(history, checkpoint)
	got := pressureProjection(history, &cache, true)
	if len(got) != 7 {
		t.Fatalf("retained records: %d", len(got))
	}
	for i := 2; i <= 6; i += 2 {
		result := got[i].Message().Content[0].Data.(*canonical.ToolResponse)
		if i == 6 {
			if !bytes.Contains(result.Result.Value, []byte("start-61")) {
				t.Fatal("lost newest evidence")
			}
			continue
		}
		var receipt struct {
			Output protocol.ToolOutputOutputReference `json:"output"`
		}
		source := history[len(history)-8+i].Message().Content[0].Data.(*canonical.ToolResponse)
		if json.Unmarshal(result.Result.Value, &receipt) != nil || receipt.Output.Call != source.ID || receipt.Output.Revision != source.Revision || len(result.Result.Value) > 1024 {
			t.Fatal("retained older result did not fold at the checkpoint")
		}
	}
	more := append(history, measuredBatch(62, 30000, 27000, 7000)...)
	if later := pressureProjection(more, new(output.Cache), true); !reflect.DeepEqual(got, later[:len(got)]) {
		t.Fatal("first post-summary step changed the new baseline")
	}
	stored, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	var restored []canonical.Record
	if err = json.Unmarshal(stored, &restored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(admissionPrompt(t, got, false), admissionPrompt(t, pressureProjection(restored, new(output.Cache), true), false)) {
		t.Fatal("checkpoint did not survive restart")
	}
	if !reflect.DeepEqual(pressureProjection(history, new(output.Cache), false), new(output.Cache).Project(model.VisibleAnsweredRecords(history))) {
		t.Fatal("folded without recovery tool")
	}
}

func TestContextPressureTransientMissAboveOrdinaryCap(t *testing.T) {
	t.Parallel()
	var history []canonical.Record
	for i := range 110 {
		batch := measuredBatch(i, 218257, 209483, 5400)
		x := batch[0].Metadata.Execution
		x.FoldAtCompaction = true
		history = append(history, batch...)
	}
	prior := history[len(history)-2]
	before := pressureProjection(history, new(output.Cache), true)
	miss := measuredBatch(110, 220349, 0, 5400)
	x := miss[0].Metadata.Execution
	x.FoldAtCompaction = true
	x.Observation.Attempts[0].ResponsesBoundary = &protocol.ConversationResponsesBoundary{
		PreviousRequestID: prior.Metadata.Execution.Observation.ID, PreviousInputTokens: new(uint64(218257)), PreviousCachedInput: new(uint64(209483)),
		PreviousInputItems: 782, SharedInputItems: 782, InputItems: 784, CacheKeyState: "equal",
		InputItemBytes: &protocol.ConversationResponsesFieldBytes{Previous: 2968190, Current: 2968686}, SharedInputBytes: new(uint64(2968190)),
		ToolsEqual: true, CacheOptionsEqual: true, OtherFieldsEqual: true, RuntimeMeterOnly: true,
		Transport: &protocol.ConversationResponsesTransport{RouteEqual: true, AffinityEqual: true, PreviousStatus: 200},
	}
	x.ColdPreviewBytes = coldPreviewBytes(miss[0], miss[0].Message())
	extended := append(history, miss...)
	stable := func(records []canonical.Record) bool {
		got := pressureProjection(records, new(output.Cache), true)
		return reflect.DeepEqual(before, got[:len(before)])
	}
	if stable(extended) {
		t.Fatal("changed pre-upgrade replay without a marker")
	}
	x.PreservePaidSegment = preservePaidSegment(history, miss[0])
	if !stable(extended) {
		t.Fatal("one append-only miss rewrote the paid segment")
	}
	data, err := json.Marshal(extended)
	if err != nil {
		t.Fatal(err)
	}
	var restored []canonical.Record
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(admissionPrompt(t, pressureProjection(restored, new(output.Cache), true), false), admissionPrompt(t, pressureProjection(extended, new(output.Cache), true), false)) {
		t.Fatal("changed paid segment on replay")
	}
	for _, cached := range []uint64{0, 212000} {
		batch := measuredBatch(111, 223000, cached, 5400)
		batch[0].Metadata.Execution.FoldAtCompaction = true
		batch[0].Metadata.Execution.ColdPreviewBytes = coldPreviewBytes(batch[0], batch[0].Message())
		batch[0].Metadata.Execution.PreservePaidSegment = preservePaidSegment(extended, batch[0])
		if stable(append(extended, batch...)) != (cached != 0) {
			t.Fatalf("unexpected grace after cached=%d", cached)
		}
	}
	b := x.Observation.Attempts[0].ResponsesBoundary
	b.ToolsEqual = false
	if preservePaidSegment(history, miss[0]) {
		t.Error("protected different tool declarations")
	}
	b.ToolsEqual = true
	b.InputItemBytes.Previous++
	if preservePaidSegment(history, miss[0]) {
		t.Error("protected a partially replaced prefix")
	}
	b.InputItemBytes.Previous--
	prior.MutableMessage().Usage.Pricing = costReceipt(218257-209483, 209483)
	if preservePaidSegment(history, miss[0]) {
		t.Error("protected a full-price read")
	}
	prior.MutableMessage().Usage.Pricing = nil
	b.AfterRestart = true
	if preservePaidSegment(history, miss[0]) {
		t.Error("used restart-only evidence to change replay")
	}
}

func TestContextPressureCheckpointBackstop(t *testing.T) {
	t.Parallel()
	// Deliberately hold the token counter flat while tool data grows. A
	// missing threshold crossing must not grow the segment without bound.
	var history []canonical.Record
	for i := range 250 {
		pair := measuredBatch(i, 140000, 130000, 17000)
		pair[0].Metadata.Execution.FoldAtCompaction = true
		history = append(history, pair...)
	}
	// The first 16 results charge just over 17 KB each; subsequent batches
	// use the ordinary 16 KiB charge, not the smaller preview length.
	before := pressureProjection(history, new(output.Cache), true)
	for i := 250; i < 260; i++ {
		pair := measuredBatch(i, 140000, 130000, 17000)
		pair[0].Metadata.Execution.FoldAtCompaction = true
		history = append(history, pair...)
	}
	after := pressureProjection(history, new(output.Cache), true)
	if reflect.DeepEqual(before[1], after[1]) || !bytes.Contains(after[1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value, []byte("read_tool_output")) {
		t.Fatal("admission backstop did not fold older results")
	}
	if !bytes.Contains(after[len(after)-1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value, []byte("start-259")) {
		t.Fatal("admission backstop lost the latest result")
	}
}

func TestContextPressureCheckpointGuards(t *testing.T) {
	binding := model.Binding{Config: protocol.SessionConfig{Model: "fixture"}, Provider: protocol.ConversationProvider{Models: []protocol.ConversationModel{{ID: "fixture", Context: 400000}}}}
	for _, scenario := range []string{"disabled", "paused", "missing total", "inconsistent total", "retry", "missing cache counter"} {
		t.Run(scenario, func(t *testing.T) {
			r := measuredBatch(3, 140000, 130000, 5000)[0]
			m := r.MutableMessage()
			m.Usage.Total = new(uint64(141000))
			policy := store.CompactionPolicy{Percent: 80}
			var history []canonical.Record
			switch scenario {
			case "disabled":
				policy.Percent = 0
			case "paused":
				for range pauseAfter {
					history = append(history, canonical.Record{Metadata: canonical.Metadata{Compaction: &canonical.Maintenance{Failure: &protocol.ConversationCompactionFailure{Source: protocol.ConversationCompactionSourceAutomatic}}}})
				}
			case "missing total":
				m.Usage.Total = nil
			case "inconsistent total":
				m.Usage.Total = new(uint64(139999))
			case "retry":
				r.Metadata.Execution.Observation.Attempts[0].Index = 2
			case "missing cache counter":
				r.Metadata.Execution.Observation.Attempts[0].CacheReported = false
			}
			if deferToolFold(binding, policy, history, r) {
				t.Fatal("relaxed the fallback pressure policy")
			}
		})
	}
}

// Force a real threshold crossing after two retained tool exchanges. The
// summary sees the unmodified calls, the next main step sees one receipt,
// and the model can page the original without starting another summary.
func TestContextPressureCheckpointFlow(t *testing.T) {
	t.Parallel()
	batch := func(id string, input int64) script {
		part := finish()
		part.ProviderMetadata = fantasy.ProviderMetadata{model.UsageMetadataKey: &model.UsageMetadata{Reported: true, Precise: true, Input: &input, Output: new(int64(100)), Total: new(input + 100), CacheRead: new(input - 6000)}}
		return response(call(id, "probe", `{}`), part)
	}
	const first = "earlier-tool"
	const latest = "latest-tool"
	modelScript := &scriptedModel{scripts: []script{
		response(text(strings.Repeat("Original analysis to summarize. ", 5000)), workingSetUsage(80000)),
		batch(first, 120000), batch(latest, 180000), response(text(inPlaceHandoff), finish()),
		func(ctx context.Context, request fantasy.Call, yield func(fantasy.StreamPart) bool) {
			var receipt struct {
				Output protocol.ToolOutputOutputReference `json:"output"`
			}
			if err := json.Unmarshal([]byte(pressureToolText(request, first)), &receipt); err != nil || receipt.Output.Call != first || !strings.Contains(pressureToolText(request, latest), "latest-tool-evidence") {
				t.Errorf("missing checkpoint reference or latest batch: %v", err)
				response(text("No reference"), finish())(ctx, request, yield)
				return
			}
			args, _ := json.Marshal(map[string]any{"output": receipt.Output, "offset": 0, "limit": 8192})
			response(call("recover", "read_tool_output", string(args)), workingSetUsage(20000))(ctx, request, yield)
		}, response(text("Done"), workingSetUsage(23000)),
	}}
	probe := objectTool("probe", true, true, func(_ context.Context, req canonical.ToolRequest) ToolResult {
		return ToolResult{Format: canonical.JSON, Value: map[string]any{"data": req.ID + "-evidence" + strings.Repeat("x", 4800)}}
	})
	f := newFixture(t, modelScript, probe)
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(f.ctx, "UPDATE providers SET body=json_set(body,'$.provider.models[0].context',400000,'$.provider.models[0].compaction_tokens',180000)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.start()
	f.waitRun(f.submit("Record an initial analysis"), protocol.ConversationStatusCompleted)
	f.waitRun(f.submit("Inspect both results and continue after compaction"), protocol.ConversationStatusCompleted)
	if modelScript.count() != 6 || f.readQuery("SELECT count(*) FROM agent_events WHERE json_extract(body,'$.kind')='compaction'") != 1 {
		t.Fatalf("requests = %d, expected five main steps and one summary", modelScript.count())
	}
	before, summary, resumed, after := modelScript.calls[2], modelScript.calls[3], modelScript.calls[4], modelScript.calls[5]
	if original := pressureToolText(before, first); !strings.Contains(original, "earlier-tool-evidence") || pressureToolText(summary, first) != original {
		t.Fatal("summary rewrote the input before committing")
	}
	if pressureToolText(resumed, first) != pressureToolText(after, first) || !strings.Contains(pressureToolText(after, "recover"), "earlier-tool-evidence") {
		t.Fatal("lost original evidence after checkpoint")
	}
}
