package engine

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func compactionOverflow(t *testing.T, f *engineFixture, x *execution) store.AgentState {
	t.Helper()
	code := "context_overflow"
	message := canonical.NewMessage(canonical.Assistant)
	message.Error = &canonical.ResponseError{Code: &code, Message: "context full"}
	record := canonical.NewRecord(x.inv.Run.Turn, "message", message, f.r.clock.Now())
	record.Metadata.Runtime = &canonical.Runtime{UserVisible: true, AgentVisible: false}
	if err := f.r.save(f.ctx, f.session.ID, record); err != nil {
		t.Fatal(err)
	}
	return f.state()
}

func compactionPrefix(t *testing.T, f *engineFixture, x *execution) store.AgentState {
	t.Helper()
	older := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, strings.Repeat("Older result to summarize. ", 1800))), f.r.clock.Now())
	recent := canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Recent task")), f.r.clock.Now())
	if err := f.r.save(f.ctx, f.session.ID, older, recent); err != nil {
		t.Fatal(err)
	}
	return f.state()
}

func TestRollingCompactionPreservesTailAcrossUpdatesAndFailure(t *testing.T) {
	t.Parallel()
	modelScript := &scriptedModel{scripts: []script{
		response(text(`{"user_intent":["First rolling state"]}`), finish()),
		response(text(`{"user_intent":["Second rolling state"]}`), finish()),
		response(text(`{"user_intent":["unfinished`), finish()),
	}}
	f, x, binding, _ := compactionFixture(t, modelScript)
	message := func(role canonical.Role, blocks ...canonical.Block) canonical.Record {
		return canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(role, blocks...), f.r.clock.Now())
	}
	pair := func(id, evidence string) []canonical.Record {
		call := canonical.ToolRequest{ID: id, Name: "read_file", Arguments: json.RawMessage(`{"path":"` + id + `.go"}`)}
		return []canonical.Record{
			message(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}),
			message(canonical.User, responseBlock(0, call, ToolResult{Value: evidence})),
		}
	}
	archived := pair("archived-read", "Archived evidence")
	original := archived[1].Message().Content[0].Data.(*canonical.ToolResponse)
	if err := f.r.save(f.ctx, f.session.ID, archived...); err != nil {
		t.Fatal(err)
	}
	compactionPrefix(t, f, x)
	if err := f.r.save(f.ctx, f.session.ID, pair("first-read", "First retained evidence")...); err != nil {
		t.Fatal(err)
	}
	check := func(before store.AgentState, tail []canonical.Record, manual bool, handoff, id, evidence string) canonical.Record {
		t.Helper()
		original, _ := json.Marshal(before.Records)
		if err := f.r.compact(x, binding, model.Route{}, before, manual); err != nil {
			t.Fatal(err)
		}
		after := f.state()
		if len(after.Records) != len(before.Records)+1 || after.Records[len(before.Records)].Kind != "compaction" {
			t.Fatal("rolling compaction copied tail records or appended a synthetic continuation")
		}
		summary := after.Records[len(before.Records)]
		projected := model.VisibleRecords(after.Records)
		if len(projected) != len(tail)+1 || projected[0].ID != summary.ID || !reflect.DeepEqual(projected[1:], tail) || !reflect.DeepEqual(model.Answered(projected), projected) {
			t.Fatal("rolling projection lost summary order, original tail or a complete tool exchange")
		}
		request, err := f.r.mainRequest(x, binding, after, "Continue the task", true)
		if err != nil {
			t.Fatal(err)
		}
		call, err := model.BuildVisibleProjectedCall(binding, request)
		if err != nil {
			t.Fatal(err)
		}
		var pairs []string
		for _, message := range call.Prompt {
			for _, part := range message.Content {
				switch value := part.(type) {
				case fantasy.ToolCallPart:
					pairs = append(pairs, "call:"+value.ToolCallID)
				case fantasy.ToolResultPart:
					pairs = append(pairs, "result:"+value.ToolCallID)
				}
			}
		}
		body := promptText(call)
		if !reflect.DeepEqual(pairs, []string{"call:" + id, "result:" + id}) ||
			strings.Count(body, handoff) != 1 || !strings.Contains(body, evidence) ||
			strings.Contains(body, "Archived evidence") || id != "first-read" && strings.Contains(body, "First retained evidence") {
			t.Fatalf("main request after %q lost the handoff or replayed the wrong tool history: %v", handoff, pairs)
		}
		unchanged, _ := json.Marshal(after.Records[:len(before.Records)])
		if string(original) != string(unchanged) {
			t.Fatal("rolling compaction rewrote canonical history")
		}
		return summary
	}
	firstState := f.state()
	firstTail := firstState.Records[len(firstState.Records)-3:]
	first := check(firstState, firstTail, false, "First rolling state", "first-read", "First retained evidence")
	if body := promptText(modelScript.calls[0]); !strings.Contains(body, "archived-read.go") || !strings.Contains(body, "Archived evidence") {
		t.Fatal("first summary did not see the exchange it covered")
	}
	beforeSkip := f.state()
	if err := f.r.compact(x, binding, model.Route{}, beforeSkip, false); err != nil || modelScript.count() != 1 || len(f.state().Records) != len(beforeSkip.Records) {
		t.Fatal("unchanged retained tail caused another summary request")
	}
	secondTail := []canonical.Record{message(canonical.User, canonical.Text(0, "Newest task"))}
	secondTail = append(secondTail, pair("second-read", "Newest retained evidence")...)
	growth := message(canonical.Assistant, canonical.Text(0, strings.Repeat("New completed evidence to summarize. ", 1800)))
	if err := f.r.save(f.ctx, f.session.ID, append([]canonical.Record{growth}, secondTail...)...); err != nil {
		t.Fatal(err)
	}
	secondState := f.state()
	secondTail = secondState.Records[len(secondState.Records)-3:]
	second := check(secondState, secondTail, true, "Second rolling state", "second-read", "Newest retained evidence")
	if first.ID == second.ID || first.Data.(*canonical.Compaction).Boundary == second.Data.(*canonical.Compaction).Boundary {
		t.Fatal("the next rolling summary did not advance coverage")
	}
	for _, record := range model.VisibleRecords(f.state().Records) {
		if record.ID == first.ID {
			t.Fatal("the old summary remained beside the updated summary")
		}
	}
	system := promptText(modelScript.calls[1])
	if strings.Contains(system, "archived-read") || strings.Contains(system, "Archived evidence") {
		t.Fatal("second summary replayed an exchange already covered by the first checkpoint")
	}
	if strings.Count(system, "First rolling state") != 1 || strings.Count(system, "First retained evidence") != 1 || strings.Contains(system, "Newest retained evidence") {
		t.Fatal("the next summary did not absorb the earlier handoff and newly covered evidence exactly once")
	}
	read := findTool(f.r.builtins(x), "read_tool_output")
	if read == nil {
		t.Fatal("read_tool_output unavailable after compaction")
	}
	args := json.RawMessage(`{"output":{"call":"archived-read","revision":"` + original.Revision + `"}}`)
	result := read.Execute(f.ctx, canonical.ToolRequest{ID: "readback", Name: "read_tool_output", Arguments: args})
	page, ok := result.Value.(protocol.ToolOutputOutputPage)
	if !ok || page.Text != string(original.Result.Value) || page.NextOffset != nil {
		t.Fatalf("original output unavailable after two checkpoints: %+v", result)
	}
	more := message(canonical.Assistant, canonical.Text(0, strings.Repeat("Further completed evidence to summarize. ", 1800)))
	last := message(canonical.User, canonical.Text(0, "Keep this pending task"))
	if err := f.r.save(f.ctx, f.session.ID, more, last); err != nil {
		t.Fatal(err)
	}
	beforeFailure := f.state()
	visibleBefore := model.VisibleRecords(beforeFailure.Records)
	if err := f.r.compact(x, binding, model.Route{}, beforeFailure, false); err == nil {
		t.Fatal("malformed rolling summary was accepted")
	}
	afterFailure := f.state()
	if len(afterFailure.Records) != len(beforeFailure.Records)+2 || !reflect.DeepEqual(model.VisibleRecords(afterFailure.Records), visibleBefore) || modelScript.count() != 3 {
		t.Fatal("failed rolling summary changed the boundary or lost its usage and failure records")
	}
	compactionFailed(t, f, afterFailure.Records[len(afterFailure.Records)-1])
}

func TestRollingCompactionAdvancesWithinOneLongToolTurn(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(text(`{"user_intent":["Continue the original task"]}`), finish())}}
	f, x, binding, _ := compactionFixture(t, m)
	binding.Provider.Models[0].Context = 16000
	pair := func(id, evidence string) []canonical.Record {
		call := canonical.ToolRequest{ID: id, Name: "read_file", Arguments: json.RawMessage(`{"path":"fixture.go"}`)}
		return []canonical.Record{
			canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), f.r.clock.Now()),
			canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, responseBlock(0, call, ToolResult{Value: evidence})), f.r.clock.Now()),
		}
	}
	old := pair("old-read", strings.Repeat("archived0123456789XYZ ", 6000))
	tail := pair("current-read", "Current exact evidence")
	if err := f.r.save(f.ctx, f.session.ID, append(old, tail...)...); err != nil {
		t.Fatal(err)
	}
	before := f.state()
	tail = before.Records[len(before.Records)-2:]
	if err := f.r.compact(x, binding, model.Route{}, before, false); err != nil {
		t.Fatal(err)
	}
	after := f.state()
	if len(after.Records) != len(before.Records)+2 || m.count() != 1 {
		t.Fatalf("compaction appended %d records and made %d requests, want checkpoint, carried input and one request", len(after.Records)-len(before.Records), m.count())
	}
	summary := after.Records[len(before.Records)]
	projected := model.VisibleRecords(after.Records)
	if summary.Data.(*canonical.Compaction).Boundary != old[1].ID || len(projected) != 4 || projected[0].ID != summary.ID || !reflect.DeepEqual(projected[1:3], tail) || !reflect.DeepEqual(model.Answered(projected), projected) {
		t.Fatal("long-turn compaction split or copied the newest tool exchange")
	}
	carried := projected[3].Message()
	if carried == nil || carried.Role != canonical.User || len(carried.Content) != 1 || carried.Content[0].Data.(*canonical.TextContent).Text != "Original task" {
		t.Fatal("long-turn compaction did not carry the original user input")
	}
}
