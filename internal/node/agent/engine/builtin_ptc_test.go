package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/hooks"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRunToolPipelineCallForEachTransformAggregate(t *testing.T) {
	t.Parallel()
	listTool := objectTool("list_issues", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{
			"items": []map[string]any{
				{"id": "ISS-1", "priority": "P0"},
				{"id": "ISS-2", "priority": "P1"},
				{"id": "ISS-3", "priority": "P0"},
				{"id": "ISS-4", "priority": "P0"},
			},
		}}
	})
	var detailCalls atomic.Int32
	detailTool := objectTool("get_issue", true, true, func(_ context.Context, call canonical.ToolRequest) ToolResult {
		detailCalls.Add(1)
		var args struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		owners := map[string]string{"ISS-1": "alice", "ISS-2": "bob", "ISS-3": "alice", "ISS-4": "carol"}
		hours := map[string]int{"ISS-1": 10, "ISS-2": 4, "ISS-3": 6, "ISS-4": 2}
		return ToolResult{Value: map[string]any{
			"id":          args.ID,
			"owner":       owners[args.ID],
			"hours":       hours[args.ID],
			"status":      "open",
			"huge_blob":   strings.Repeat("x", 1024),
			"description": "Issue detail " + args.ID,
		}}
	})
	r := &Runtime{}
	x := &execution{
		ctx:   context.Background(),
		tools: []Tool{listTool, detailTool},
	}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	args := `{
		"steps": [
			{"id": "listed", "kind": "call", "tool": "list_issues", "arguments": {}},
			{"id": "p0", "kind": "transform", "from": "$steps.listed.items", "filter": [{"field": "priority", "op": "eq", "value": "P0"}]},
			{"id": "details", "kind": "for_each", "from": "$steps.p0", "tool": "get_issue", "arguments": {"id": "$item.id"}},
			{"id": "slim", "kind": "transform", "from": "$steps.details", "pick": ["id", "owner", "hours"], "sort_by": {"field": "hours", "desc": true}, "limit": 2},
			{"id": "stats", "kind": "aggregate", "from": "$steps.details", "group_by": "owner", "sum": "hours", "min": "hours", "max": "hours", "unique": "owner"}
		],
		"return": "stats"
	}`
	res := ptc.Execute(t.Context(), canonical.ToolRequest{ID: "ptc-1", Name: runToolPipelineToolName, Arguments: json.RawMessage(args)})
	if res.Failure != nil {
		t.Fatalf("pipeline failed: %+v", res.Failure)
	}
	if detailCalls.Load() != 3 {
		t.Fatalf("for_each called get_issue %d times, want 3 (only P0)", detailCalls.Load())
	}
	raw, _ := json.Marshal(res.Value)
	var out struct {
		StepsExecuted int `json:"steps_executed"`
		SubCalls      int `json:"sub_calls"`
		Result        struct {
			Count  int            `json:"count"`
			Sum    float64        `json:"sum"`
			Min    float64        `json:"min"`
			Max    float64        `json:"max"`
			Groups map[string]int `json:"groups"`
			Unique []string       `json:"unique"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.StepsExecuted != 5 || out.SubCalls != 4 || out.Result.Count != 3 || out.Result.Sum != 18 || out.Result.Min != 2 || out.Result.Max != 10 {
		t.Fatalf("unexpected pipeline output: %s", raw)
	}
	if out.Result.Groups["alice"] != 2 || out.Result.Groups["carol"] != 1 {
		t.Fatalf("unexpected groups: %+v", out.Result.Groups)
	}
	if strings.Contains(string(raw), "huge_blob") {
		t.Fatalf("intermediate huge_blob leaked into final pipeline output")
	}
}

func TestRunToolPipelineSecurityAndHooks(t *testing.T) {
	t.Parallel()
	writeTool := objectTool("edit_file", false, false, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"edited": true}}
	})
	readTool := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"ok": true}}
	})
	spawnTool := objectTool("spawn_agent", true, false, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"ok": true}}
	})
	spawnTool.Delegation = true

	r := &Runtime{}
	x := &execution{
		ctx:   context.Background(),
		tools: []Tool{writeTool, readTool, spawnTool},
	}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	// Reject non-readonly, delegation, interactive/meta, and recursive calls.
	x.tools = append(x.tools,
		objectTool(manageContextToolName, true, false, func(_ context.Context, _ canonical.ToolRequest) ToolResult { return ToolResult{} }),
		objectTool("ask_user", true, false, func(_ context.Context, _ canonical.ToolRequest) ToolResult { return ToolResult{} }),
		objectTool("tool_search", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult { return ToolResult{} }),
		objectTool(callToolName, true, false, func(_ context.Context, _ canonical.ToolRequest) ToolResult { return ToolResult{} }),
	)
	for _, blocked := range []string{"edit_file", "spawn_agent", runToolPipelineToolName, manageContextToolName, "ask_user", "tool_search", callToolName} {
		args := fmt.Sprintf(`{"steps":[{"id":"s1","kind":"call","tool":%q,"arguments":{}}]}`, blocked)
		res := ptc.Execute(t.Context(), canonical.ToolRequest{ID: "sec", Name: runToolPipelineToolName, Arguments: json.RawMessage(args)})
		if res.Failure == nil {
			t.Fatalf("tool %q should be rejected inside %s", blocked, runToolPipelineToolName)
		}
	}

	// Verify Before hook blocks sub-tool execution.
	x.hooks = hooks.New(hooks.Capture{
		Admitted: true,
		Settings: protocol.HooksSettings{
			Enabled:    true,
			BeforeTool: &protocol.HooksScript{Enabled: true, Command: "deny", TimeoutMs: 1000, Tools: []string{"read_file"}},
		},
		Claim: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
		Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
			return nil
		},
		Launch: func(context.Context, string, uint64, map[string]string, string) (protocol.ProcessCompletion, error) {
			return protocol.ProcessCompletion{
				Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(1)},
				Stderr:  protocol.ProcessCapture{Text: "blocked by policy"},
			}, nil
		},
	})
	res := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:        "hook-deny",
		Name:      runToolPipelineToolName,
		Arguments: json.RawMessage(`{"steps":[{"id":"s1","kind":"call","tool":"read_file","arguments":{}}]}`),
	})
	if res.Failure == nil || !strings.Contains(res.Failure.Message, "blocked by policy") {
		t.Fatalf("Before hook did not block sub-tool: %+v", res.Failure)
	}
}

func TestRunToolPipelineForEachSerializesNonConcurrentAndRecoversPanic(t *testing.T) {
	t.Parallel()
	listTool := objectTool("list_ids", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"items": []string{"a", "b", "c", "d", "e", "f"}}}
	})
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	serialRead := objectTool("serial_read", true, false, func(_ context.Context, call canonical.ToolRequest) ToolResult {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)
		return ToolResult{Value: map[string]any{"ok": true}}
	})
	panicTool := objectTool("panic_read", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		panic("boom in sub-tool")
	})

	r := &Runtime{}
	x := &execution{ctx: context.Background(), tools: []Tool{listTool, serialRead, panicTool}}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	serialRes := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:   "serial-1",
		Name: runToolPipelineToolName,
		Arguments: json.RawMessage(`{
			"steps": [
				{"id": "l", "kind": "call", "tool": "list_ids", "arguments": {}},
				{"id": "f", "kind": "for_each", "from": "$steps.l.items", "tool": "serial_read", "arguments": {"id": "$item"}}
			]
		}`),
	})
	if serialRes.Failure != nil {
		t.Fatalf("serial_read pipeline failed: %+v", serialRes.Failure)
	}
	if maxInFlight.Load() != 1 {
		t.Fatalf("non-concurrent tool ran with maxInFlight=%d, want 1", maxInFlight.Load())
	}

	panicRes := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:   "panic-1",
		Name: runToolPipelineToolName,
		Arguments: json.RawMessage(`{
			"steps": [
				{"id": "l", "kind": "call", "tool": "list_ids", "arguments": {}},
				{"id": "f", "kind": "for_each", "from": "$steps.l.items", "tool": "panic_read", "arguments": {"id": "$item"}}
			]
		}`),
	})
	if panicRes.Failure == nil || !strings.Contains(panicRes.Failure.Message, "panicked") {
		t.Fatalf("panicking sub-tool was not recovered cleanly: %+v", panicRes.Failure)
	}
}

func TestRunToolPipelineCallPanicLifecycle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		panicInPrep bool
	}{
		{name: "prepare_panic", panicInPrep: true},
		{name: "execute_panic", panicInPrep: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var released atomic.Bool
			var afterStatus atomic.Value
			tool := objectTool("flaky_read", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
				if !tc.panicInPrep {
					panic("boom in execute")
				}
				return ToolResult{Value: map[string]any{"ok": true}}
			})
			tool.Prepare = func(context.Context, canonical.ToolRequest) error {
				if tc.panicInPrep {
					panic("boom in prepare")
				}
				return nil
			}
			tool.ReleasePrepared = func(canonical.ToolRequest) {
				released.Store(true)
			}

			r := &Runtime{}
			x := &execution{
				ctx:   context.Background(),
				tools: []Tool{tool},
				hooks: hooks.New(hooks.Capture{
					Admitted: true,
					Settings: protocol.HooksSettings{
						Enabled:   true,
						AfterTool: &protocol.HooksScript{Enabled: true, Command: "audit", TimeoutMs: 1000, Tools: []string{"flaky_read"}},
					},
					Claim: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
					Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
						return nil
					},
					Launch: func(_ context.Context, _ string, _ uint64, env map[string]string, _ string) (protocol.ProcessCompletion, error) {
						afterStatus.Store(env["SAILRY_HOOK_STATUS"])
						return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}}, nil
					},
				}),
			}
			ptc := r.runToolPipelineTool(x)
			x.tools = append(x.tools, ptc)

			res := ptc.Execute(t.Context(), canonical.ToolRequest{
				ID:        "call-panic",
				Name:      runToolPipelineToolName,
				Arguments: json.RawMessage(`{"steps":[{"id":"s1","kind":"call","tool":"flaky_read","arguments":{}}]}`),
			})
			if res.Failure == nil || !strings.Contains(res.Failure.Message, "panicked") {
				t.Fatalf("expected recovered panic error, got %+v", res.Failure)
			}
			if !released.Load() {
				t.Fatal("ReleasePrepared was not invoked after panic")
			}
			if got, _ := afterStatus.Load().(string); got != "failed" {
				t.Fatalf("AfterTool status = %q, want failed", got)
			}
		})
	}
}

func TestRunToolPipelineValidatesSchemaAndParentSchema(t *testing.T) {
	t.Parallel()
	var executed atomic.Bool
	scopedRead := jsonTool(
		"scoped_read",
		"Read inside allowed scope",
		`{"type":"object","additionalProperties":false,"required":["path"],"properties":{"path":{"type":"string"}}}`,
		true,
		true,
		func(_ context.Context, _ canonical.ToolRequest) ToolResult {
			executed.Store(true)
			return ToolResult{Value: map[string]any{"ok": true}}
		},
	)
	var err error
	schemasFor(&scopedRead).Local, err = compileToolSchema("scoped_read", scopedRead.SchemaJSON, scopedRead.Definition.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	parentRaw := json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","pattern":"^allowed/"}}}`)
	var parentParsed map[string]any
	_ = json.Unmarshal(parentRaw, &parentParsed)
	schemasFor(&scopedRead).Parent, err = compileToolSchema("scoped_read_parent", parentRaw, parentParsed)
	if err != nil {
		t.Fatal(err)
	}

	r := &Runtime{}
	x := &execution{ctx: context.Background(), tools: []Tool{scopedRead}}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	// 1. Schema violation (missing required "path") must fail before Execute.
	badSchema := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:        "val-1",
		Name:      runToolPipelineToolName,
		Arguments: json.RawMessage(`{"steps":[{"id":"s1","kind":"call","tool":"scoped_read","arguments":{"extra":1}}]}`),
	})
	if badSchema.Failure == nil || !strings.Contains(badSchema.Failure.Message, "invalid tool arguments") || executed.Load() {
		t.Fatalf("schema violation was not rejected before Execute: fail=%+v executed=%v", badSchema.Failure, executed.Load())
	}

	// 2. Delegated parentSchema violation ("secret/key.txt" outside "^allowed/") must fail before Execute.
	badParent := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:        "val-2",
		Name:      runToolPipelineToolName,
		Arguments: json.RawMessage(`{"steps":[{"id":"s1","kind":"call","tool":"scoped_read","arguments":{"path":"secret/key.txt"}}]}`),
	})
	if badParent.Failure == nil || !strings.Contains(badParent.Failure.Message, "exceed the parent turn capture") || executed.Load() {
		t.Fatalf("parentSchema violation was not rejected before Execute: fail=%+v executed=%v", badParent.Failure, executed.Load())
	}

	// 3. Valid path inside parentSchema succeeds.
	good := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:        "val-3",
		Name:      runToolPipelineToolName,
		Arguments: json.RawMessage(`{"steps":[{"id":"s1","kind":"call","tool":"scoped_read","arguments":{"path":"allowed/doc.txt"}}]}`),
	})
	if good.Failure != nil || !executed.Load() {
		t.Fatalf("valid scoped_read failed: %+v", good.Failure)
	}
}

func TestRunToolPipelinePropagatesAfterHookFeedback(t *testing.T) {
	t.Parallel()
	readTool := objectTool("read_item", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"ok": true}}
	})
	r := &Runtime{}
	x := &execution{
		ctx:   context.Background(),
		tools: []Tool{readTool},
		hooks: hooks.New(hooks.Capture{
			Admitted: true,
			Settings: protocol.HooksSettings{
				Enabled:   true,
				AfterTool: &protocol.HooksScript{Enabled: true, Command: "lint", TimeoutMs: 1000, Tools: []string{"read_item"}},
			},
			Claim: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil },
			Finish: func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
				return nil
			},
			Launch: func(context.Context, string, uint64, map[string]string, string) (protocol.ProcessCompletion, error) {
				return protocol.ProcessCompletion{
					Outcome: protocol.ProcessOutcome{Kind: "exited", Data: hooks.BlockingExitCode},
					Stderr:  protocol.ProcessCapture{Text: "check deprecated field"},
				}, nil
			},
		}),
	}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	res := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:        "fb-1",
		Name:      runToolPipelineToolName,
		Arguments: json.RawMessage(`{"steps":[{"id":"s1","kind":"call","tool":"read_item","arguments":{}}]}`),
	})
	if res.Failure != nil {
		t.Fatalf("pipeline failed: %+v", res.Failure)
	}
	raw, _ := json.Marshal(res.Value)
	if !strings.Contains(string(raw), `"hook_feedback"`) || !strings.Contains(string(raw), "check deprecated field") {
		t.Fatalf("AfterWithFeedback output missing from pipeline result: %s", raw)
	}
}

func TestRunToolPipelineExactLargeIntegerPrecision(t *testing.T) {
	t.Parallel()
	// 9007199254740992 (2^53) and 9007199254740993 (2^53+1) lose precision in float64.
	listTool := objectTool("list_big", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{
			"items": []map[string]any{
				{"id": json.Number("9007199254740993"), "val": json.Number("9007199254740993")},
				{"id": json.Number("9007199254740992"), "val": json.Number("9007199254740992")},
			},
		}}
	})
	r := &Runtime{}
	x := &execution{ctx: context.Background(), tools: []Tool{listTool}}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	res := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:   "big-1",
		Name: runToolPipelineToolName,
		Arguments: json.RawMessage(`{
			"steps": [
				{"id": "raw", "kind": "call", "tool": "list_big", "arguments": {}},
				{"id": "gt", "kind": "transform", "from": "$steps.raw.items", "filter": [{"field": "id", "op": "gt", "value": 9007199254740992}]},
				{"id": "sorted", "kind": "transform", "from": "$steps.raw.items", "sort_by": {"field": "id", "desc": false}},
				{"id": "agg", "kind": "aggregate", "from": "$steps.raw.items", "sum": "val", "min": "val", "max": "val"}
			],
			"return": "agg"
		}`),
	})
	if res.Failure != nil {
		t.Fatalf("large-int pipeline failed: %+v", res.Failure)
	}
	raw, _ := json.Marshal(res.Value)
	text := string(raw)
	for _, want := range []string{`"sum":18014398509481985`, `"min":9007199254740992`, `"max":9007199254740993`} {
		if !strings.Contains(text, want) {
			t.Fatalf("exact large-int aggregate missing %s in %s", want, text)
		}
	}
	// Verify gt filter distinguished 2^53+1 from 2^53.
	resGT := ptc.Execute(t.Context(), canonical.ToolRequest{
		ID:   "big-2",
		Name: runToolPipelineToolName,
		Arguments: json.RawMessage(`{
			"steps": [
				{"id": "raw", "kind": "call", "tool": "list_big", "arguments": {}},
				{"id": "gt", "kind": "transform", "from": "$steps.raw.items", "filter": [{"field": "id", "op": "gt", "value": 9007199254740992}]}
			],
			"return": "gt"
		}`),
	})
	rawGT, _ := json.Marshal(resGT.Value)
	if !strings.Contains(string(rawGT), "9007199254740993") || strings.Contains(string(rawGT), "9007199254740992") {
		t.Fatalf("gt filter did not preserve 64-bit integer precision: %s", rawGT)
	}
}

func TestRunToolPipelineAggregateExactHighPrecisionDecimals(t *testing.T) {
	t.Parallel()
	listTool := objectTool("list_dec", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{
			"items": []map[string]any{
				{"tiny": json.Number("0.0000000000001"), "wei": json.Number("0.000000000000000001"), "dec": json.Number("0.1")},
				{"tiny": json.Number("0.0000000000002"), "wei": json.Number("0.000000000000000002"), "dec": json.Number("0.2")},
			},
		}}
	})
	r := &Runtime{}
	x := &execution{ctx: context.Background(), tools: []Tool{listTool}}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	cases := []struct {
		field string
		wants []string
	}{
		{"tiny", []string{`"sum":0.0000000000003`, `"min":0.0000000000001`, `"max":0.0000000000002`}},
		{"wei", []string{`"sum":0.000000000000000003`, `"min":0.000000000000000001`, `"max":0.000000000000000002`}},
		{"dec", []string{`"sum":0.3`, `"min":0.1`, `"max":0.2`}},
	}
	for _, tc := range cases {
		res := ptc.Execute(t.Context(), canonical.ToolRequest{
			ID:   "dec-" + tc.field,
			Name: runToolPipelineToolName,
			Arguments: json.RawMessage(fmt.Sprintf(`{
				"steps": [
					{"id": "raw", "kind": "call", "tool": "list_dec", "arguments": {}},
					{"id": "agg", "kind": "aggregate", "from": "$steps.raw.items", "sum": %q, "min": %q, "max": %q}
				],
				"return": "agg"
			}`, tc.field, tc.field, tc.field)),
		})
		if res.Failure != nil {
			t.Fatalf("decimal pipeline %q failed: %+v", tc.field, res.Failure)
		}
		raw, _ := json.Marshal(res.Value)
		text := string(raw)
		for _, want := range tc.wants {
			if !strings.Contains(text, want) {
				t.Fatalf("exact decimal aggregate (%s) missing %s in %s", tc.field, want, text)
			}
		}
	}

	// Verify extreme negative exponents do not silently round to 0 and remain valid JSON numbers.
	extreme, ok := new(big.Rat).SetString("1e-1200")
	if !ok {
		t.Fatal("failed to parse 1e-1200")
	}
	formatted := ptcFormatRat(extreme)
	if formatted == "0" || formatted == "" {
		t.Fatalf("expected non-zero scientific formatting for 1e-1200, got %q", formatted)
	}
	if _, err := json.Marshal(map[string]any{"v": formatted}); err != nil {
		t.Fatalf("formatted extreme rational %q is not valid JSON: %v", formatted, err)
	}
}
