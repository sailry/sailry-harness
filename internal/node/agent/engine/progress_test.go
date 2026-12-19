package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNativePlanDescribesOptionalVerifiedClose(t *testing.T) {
	t.Parallel()
	tool := updatePlanTool()
	var schema struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal(tool.SchemaJSON, &schema); err != nil {
		t.Fatal(err)
	}
	const closeRule = "before your final reply settle any open plan (marking verified steps completed and unrun or dropped steps pending or skipped rather than leaving them in_progress); a standalone call is allowed to close an existing plan after reading the final verification result when no other tool calls remain."
	// The native tool is used by both parents and children. The rule must
	// survive without parent instructions, but only once per declaration.
	if strings.Count(schema.Description, closeRule) != 1 || strings.Contains(tool.Definition.Description, "standalone call") {
		t.Fatal("missing or duplicated plan close guidance")
	}
	for _, rule := range []string{"full ordered snapshot, including unchanged steps", "alongside tool calls whenever a phase completes"} {
		if !strings.Contains(schema.Description, rule) || strings.Contains(tool.Definition.Description, rule) {
			t.Errorf("missing or duplicated schema guidance: %s", rule)
		}
	}
	for _, rule := range []string{
		"substantial multi-step work only",
		"Create plans with independent tool calls, never alone",
		"Parallel steps may be in_progress",
		"Verify work and required checks before marking steps completed",
		"confirms recording, not approval or execution",
		"Report progress too",
	} {
		if !strings.Contains(tool.Definition.Description, rule) {
			t.Errorf("missing plan guidance: %s", rule)
		}
	}
	if string(tool.SchemaJSON) != operations.UpdatePlanSchema() {
		t.Fatal("changed plan argument contract")
	}
}

func assertNativePlanDeclaration(t *testing.T, request fantasy.Call, selected bool) {
	t.Helper()
	want := updatePlanTool().Definition
	count := 0
	for _, declaration := range request.Tools {
		if declaration.GetName() != want.Name {
			continue
		}
		count++
		got, ok := declaration.(fantasy.FunctionTool)
		if !ok || got.Description != want.Description || !reflect.DeepEqual(got.InputSchema, want.InputSchema) {
			t.Error("model request changed update_plan description or schema")
		}
	}
	if count > 1 || (count > 0) != selected {
		t.Errorf("model request has %d update_plan declarations, selected=%t", count, selected)
	}
}

func TestNativePlanPersistsOrderedProgressInPlanMode(t *testing.T) {
	t.Parallel()
	const earlier = `{"title":null,"steps":[{"description":"Read inputs","state":"in_progress"}]}`
	const current = `{"title":"Plan checks","steps":[{"description":"Read inputs","state":"completed"},{"description":"Run checks","state":"pending"}]}`
	checking, release := make(chan struct{}), make(chan struct{})
	check := objectTool("check_fixture", true, true, func(ctx context.Context, _ canonical.ToolRequest) ToolResult {
		close(checking)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return ToolResult{Value: true}
	})
	model := &scriptedModel{scripts: []script{
		response(call("earlier", operations.LegacyUpdatePlanTool, earlier), call("current", operations.UpdatePlanTool, current), call("check", "check_fixture", `{}`), finish()),
		response(text("Ready"), finish()),
	}}
	f := newFixture(t, model, check)
	config := f.session.Config
	config.Mode = protocol.WorkModePlan
	f.session = f.command("set_session_config", &protocol.CommandSetSessionConfigPayload{Session: f.session.ID, ExpectedRevision: f.session.Revision, Config: config}).Data.(protocol.Session)
	f.start()
	turn := f.submit("Prepare the checks")
	select {
	case <-checking:
	case <-f.ctx.Done():
		t.Fatal("check did not start")
	}
	state := f.state()
	plan := store.LatestAgentPlan(state.Records)
	if plan == nil || plan.Title == nil || *plan.Title != "Plan checks" || len(plan.Steps) != 2 || plan.Steps[1].Description != "Run checks" {
		t.Fatalf("saved plan = %+v", plan)
	}
	var history protocol.ConversationHistory
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		history, err = store.ReadConversation(f.ctx, db, f.session.ID, nil, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var projected []string
	for _, entry := range history.Page.Entries {
		for _, part := range entry.Parts {
			result, ok := part.Data.(*protocol.ConversationPartToolResultPayload)
			if !ok || result.ID == nil || result.Summary == nil || !operations.IsUpdatePlanTool(result.Name) {
				continue
			}
			if result.Summary.Progress != nil {
				projected = append(projected, *result.ID)
			}
		}
	}
	if !slices.Equal(projected, []string{"earlier", "current"}) {
		t.Fatalf("projected plan updates = %v", projected)
	}
	close(release)
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	assertNativePlanDeclaration(t, model.calls[0], true)
	// Retain the call and verified context, not a third copy in the receipt.
	if got := pressureToolText(model.calls[1], "current"); got != `{"recorded":true}` {
		t.Fatalf("expected a recording acknowledgment, got %s", got)
	}
	stored := pressureStoredResults(f.state().Records)["current"]
	if stored == nil || !strings.Contains(string(stored.Result.Value), "Run checks") || stored.Revision == "" {
		t.Fatal("model projection discarded the stored plan")
	}
	t.Logf("plan receipt bytes: %d -> %d", len(stored.Result.Value), len(pressureToolText(model.calls[1], "current")))
	wire, err := json.Marshal(model.calls[1].Prompt)
	if err != nil {
		t.Fatal(err)
	}
	if copies := strings.Count(string(wire), "Run checks"); copies != 2 {
		t.Fatalf("same-turn plan copies = %d, want call and one confirmation", copies)
	}
}

func TestNativePlanReceiptReplay(t *testing.T) {
	t.Parallel()
	call := canonical.ToolRequest{ID: "plan", Name: operations.UpdatePlanTool, Arguments: json.RawMessage(`{"title":null,"steps":[{"description":"Keep this step","state":"in_progress"}]}`)}
	result := updatePlanTool().Execute(t.Context(), call)
	block := responseBlock(0, call, result)
	record := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.User, block), time.Time{})
	record.Provenance.Author = "tool"
	data, err := json.Marshal([]canonical.Record{record})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{"new", "legacy", "failed", "other"} {
		var records []canonical.Record
		if err := json.Unmarshal(data, &records); err != nil {
			t.Fatal(err)
		}
		r := records[0].Message().Content[0].Data.(*canonical.ToolResponse)
		switch test {
		case "legacy":
			r.Meta = nil
		case "failed":
			r.Status = canonical.ToolErrorStatus
		case "other":
			r.Name = "other"
		}
		projectPlanReceipts(records)
		if (string(r.Result.Value) == `{"recorded":true}`) != (test == "new") {
			t.Errorf("unexpected plan projection for %s", test)
		}
	}
}

func TestChildRestoresCompactedPlanOnlyWithItsPlanTool(t *testing.T) {
	t.Parallel()
	const plan = `{"title":"Child checks","steps":[{"description":"Verify the result","state":"in_progress"}]}`
	for _, selected := range []bool{false, true} {
		name := "unselected"
		if selected {
			name = "selected"
		}
		t.Run(name, func(t *testing.T) {
			m := &scriptedModel{scripts: []script{response(text("Acknowledged"), finish())}}
			f, x, binding, _ := compactionFixture(t, m)
			if err := f.r.captureTools(x); err != nil {
				t.Fatal(err)
			}
			x.parentTools = captureInheritedTools(x.tools)
			delegation := &protocol.Delegation{}
			x.inv.Session.Delegation = &delegation
			tools := []protocol.PluginConversationTool{}
			if selected {
				tools = append(tools, protocol.PluginConversationTool{Kind: "builtin", Data: &protocol.PluginConversationToolBuiltinPayload{Name: operations.UpdatePlanTool}})
			}
			x.inv.ChildRole = &protocol.RoleProfile{Tools: &tools}
			if err := f.r.captureTools(x); err != nil {
				t.Fatal(err)
			}
			now, turn := f.r.clock.Now(), x.inv.Run.Turn
			call := canonical.ToolRequest{ID: "plan", Name: operations.UpdatePlanTool, Arguments: json.RawMessage(plan)}
			request := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
			request.Provenance.Author = "assistant"
			receipt := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, responseBlock(0, call, updatePlanTool().Execute(x.ctx, call))), now)
			receipt.Provenance.Author = "tool"
			checkpoint := canonical.NewRecord(turn, "compaction", &canonical.Compaction{Boundary: receipt.ID, Summary: canonical.NewMessage(canonical.User, canonical.Text(0, "Earlier task work")), Start: now, End: now}, now)
			if err := f.r.save(x.ctx, f.session.ID, request, receipt, checkpoint); err != nil {
				t.Fatal(err)
			}
			x.timeline = newTimeline(f.r.clock)
			if err := f.r.infer(x, binding, m, f.state(), childBudget{}); err != nil {
				t.Fatal(err)
			}
			assertNativePlanDeclaration(t, m.calls[0], selected)
			prompt := promptText(m.calls[0])
			if !strings.Contains(prompt, "Earlier task work") || strings.Contains(prompt, `<context-section name="plan">`) != selected || strings.Contains(prompt, plan) != selected {
				t.Fatalf("compacted child plan restoration did not match the captured role: %s", prompt)
			}
		})
	}
}

func TestNextTurnRestoresOnlyRewoundPlan(t *testing.T) {
	t.Parallel()
	const open = `{"title":"Audit","steps":[{"description":"Verify the inputs","state":"pending"}]}`
	const closed = `{"title":"Audit","steps":[{"description":"Verify the inputs","state":"completed"}]}`
	const resume = "Resume from the retained turn"
	m := &scriptedModel{scripts: []script{
		response(call("open", operations.UpdatePlanTool, open), finish()), response(text("Inspection pending"), finish()),
		response(call("close", operations.UpdatePlanTool, closed), finish()), response(text("Inspection complete"), finish()),
		response(text("Ready to verify"), finish()),
	}}
	f := newFixture(t, m)
	f.start()
	first := f.submit("Plan the audit")
	f.waitRun(first, protocol.ConversationStatusCompleted)
	second := f.submit("Complete the audit")
	f.waitRun(second, protocol.ConversationStatusCompleted)
	var revision uint64
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		history, err := store.ReadConversation(f.ctx, db, f.session.ID, nil, 1)
		revision = history.Page.Revision
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.command("rewind_conversation", &protocol.CommandRewindConversationPayload{Session: f.session.ID, Through: &first, ExpectedHead: second, ExpectedRevision: revision})
	f.waitRun(f.submit(resume), protocol.ConversationStatusCompleted)
	request := promptText(m.calls[4])
	_, tail, found := strings.Cut(request, resume)
	if !found || !strings.Contains(tail, `<context-section name="plan">`) || !strings.Contains(tail, open) || strings.Contains(request, "Inspection complete") {
		t.Fatal("the new turn did not restore the unfinished plan from the retained membership")
	}
}

func TestNativePlanRejectsTextOverHistoryBudget(t *testing.T) {
	t.Parallel()
	tool := updatePlanTool()
	const start = `{"title":null,"steps":[{"description":"`
	const end = `","state":"pending"}]}`
	text := strings.Repeat("\u00e9", 32*1024)
	if result := tool.Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(start + text + end)}); result.Failure != nil {
		t.Fatalf("exactly 64 KiB of plan text was refused: %+v", result.Failure)
	}
	if result := tool.Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(start + text + "x" + end)}); result.Failure == nil || result.Failure.Code != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("plan text exceeding 64 KiB was not rejected: %+v", result.Failure)
	}
}

func TestStalePlanReminderTriggersEveryIntervalAndResetsOnUpdate(t *testing.T) {
	t.Parallel()
	turn := protocol.NewTurnID()
	plan := &protocol.ConversationProgress{Steps: []protocol.ConversationProgressStep{
		{Description: "Read", State: protocol.ConversationProgressStateCompleted},
		{Description: "Edit", State: protocol.ConversationProgressStateInProgress},
		{Description: "Verify", State: protocol.ConversationProgressStatePending},
	}}
	toolStep := func(i int) canonical.Record {
		rec := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{
			Kind: "tool_request",
			Data: &canonical.ToolRequest{ID: fmt.Sprintf("call-%d", i), Name: "read_file", Arguments: json.RawMessage(`{}`)},
		}), time.Time{})
		rec.Provenance.Author = "assistant"
		return rec
	}
	var records []canonical.Record
	for i := 0; i < 4; i++ {
		records = append(records, toolStep(i))
	}
	if got := stalePlanReminder(records, turn, plan); got != "" {
		t.Fatalf("expected no reminder before interval, got %q", got)
	}
	records = append(records, toolStep(4))
	got5 := stalePlanReminder(records, turn, plan)
	if !strings.Contains(got5, "1/3 steps settled") || !strings.Contains(got5, "5 tool steps") {
		t.Fatalf("expected 5-step reminder, got %q", got5)
	}
	// Stays identical on step 6 so prompt.Pending does not re-emit between buckets.
	records = append(records, toolStep(5))
	if got6 := stalePlanReminder(records, turn, plan); got6 != got5 {
		t.Fatalf("reminder changed mid-bucket: %q != %q", got6, got5)
	}
	// Successful update_plan resets the counter.
	planResp := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Block{
		Kind: "tool_response",
		Data: &canonical.ToolResponse{ID: "plan-1", Name: operations.UpdatePlanTool, Status: canonical.ToolSuccess},
	}), time.Time{})
	planResp.Provenance.Author = "tool"
	records = append(records, planResp, toolStep(6))
	if got := stalePlanReminder(records, turn, plan); got != "" {
		t.Fatalf("expected reminder reset after update_plan, got %q", got)
	}
}
