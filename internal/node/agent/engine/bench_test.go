package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/tokens"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// benchLanguageModel is a stateless, thread-safe fantasy.LanguageModel that
// retains zero historical fantasy.Call slices so heap metrics reflect pure
// Sailry runtime memory rather than test-spy accumulation.
type benchLanguageModel struct {
	fantasy.LanguageModel
	run func(context.Context, fantasy.Call, func(fantasy.StreamPart) bool)
}

func (m *benchLanguageModel) Stream(ctx context.Context, c fantasy.Call) (fantasy.StreamResponse, error) {
	return func(yield func(fantasy.StreamPart) bool) { m.run(ctx, c, yield) }, nil
}

func promptEndsAfterTool(p fantasy.Prompt) bool {
	trimmed := stripEphemeralRuntimeMeter(p)
	if len(trimmed) == 0 {
		return false
	}
	return trimmed[len(trimmed)-1].Role == fantasy.MessageRoleTool
}

func sqliteProfileBytes(profileDir string) int64 {
	var total int64
	_ = filepath.WalkDir(profileDir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func BenchmarkRuntimeMeterAndAttach(b *testing.B) {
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
		modelSteps:    4,
		exploreStreak: 3,
		tools:         []Tool{{Definition: fantasy.FunctionTool{Name: manageContextToolName}}},
	}
	turn := protocol.NewTurnID()
	total := uint64(120_000)
	msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "ok"))
	fin := canonical.Completed
	msg.Finish = &fin
	msg.Usage = &canonical.Usage{Total: &total}
	state := store.AgentState{Records: []canonical.Record{canonical.NewRecord(turn, "message", msg, now)}}
	basePrompt := fantasy.Prompt{
		{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: "task"}}},
		{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{fantasy.TextPart{Text: "out"}}},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		call := fantasy.Call{Prompt: append(fantasy.Prompt(nil), basePrompt...)}
		attachRuntimeMeter(&call, runtimeMeter(x, binding, state, now))
	}
}

func BenchmarkProjectContextPressureExplicitFold(b *testing.B) {
	turn := protocol.NewTurnID()
	now := time.Unix(1_700_000_000, 0)
	rev := strings.Repeat("a", 64)
	largeVal, _ := json.Marshal(map[string]any{"content": strings.Repeat("line\n", 400)})
	var history []canonical.Record
	var foldIDs []string
	for i := range 50 {
		id := fmt.Sprintf("call-%d", i)
		if i < 10 {
			foldIDs = append(foldIDs, id)
		}
		history = append(history,
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
				canonical.Block{Index: 0, Kind: "tool_request", Data: &canonical.ToolRequest{ID: id, Name: "read_file"}},
			), now),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
				canonical.Block{Index: 0, Kind: "tool_response", Data: &canonical.ToolResponse{
					ID: id, Name: "read_file", Revision: rev, Status: canonical.ToolSuccess,
					Format: canonical.JSON, Result: canonical.Payload{Value: largeVal},
				}},
			), now),
		)
	}
	foldPayload, _ := json.Marshal(map[string]any{"action": "fold_outputs", "folded": foldIDs})
	history = append(history, canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
		canonical.Block{Index: 0, Kind: "tool_response", Data: &canonical.ToolResponse{
			ID: "call-mc", Name: manageContextToolName, Revision: rev, Status: canonical.ToolSuccess,
			Format: canonical.JSON, Result: canonical.Payload{Value: foldPayload},
		}},
	), now))
	tools := []fantasy.FunctionTool{{Name: "read_tool_output"}, {Name: manageContextToolName}}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		projected := append([]canonical.Record(nil), history...)
		projectContextPressure(projected, history, tools)
	}
}

func BenchmarkTrackExploreStreakAndNudge(b *testing.B) {
	x := &execution{
		contextLimit: 200_000,
		tools: []Tool{
			{Definition: fantasy.FunctionTool{Name: "read_file"}, ReadOnly: true},
			{Definition: fantasy.FunctionTool{Name: "edit_file"}},
			{Definition: fantasy.FunctionTool{Name: manageContextToolName}, ReadOnly: true},
		},
	}
	readBatch := []canonical.ToolRequest{{ID: "r1", Name: "read_file"}, {ID: "r2", Name: "read_file"}}
	metaBatch := []canonical.ToolRequest{{ID: "m1", Name: manageContextToolName}}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		x.exploreStreak = 3
		x.exploreReads = 6
		trackExploreStreak(x, readBatch)
		trackExploreStreak(x, metaBatch)
		_ = exploreNudge(x, protocol.WorkModeCode, false)
	}
}

func buildMultiTurnBenchHistory(turns int) ([]canonical.Record, uint64) {
	now := time.Unix(1_700_000_000, 0)
	rev := strings.Repeat("a", 64)
	largeVal, _ := json.Marshal(map[string]any{"content": strings.Repeat("func line() { return }\n", 180)})
	history := make([]canonical.Record, 0, turns*4+turns/10)
	var rawTokens uint64
	var pendingFold []string

	for i := range turns {
		turn := protocol.NewTurnID()
		callID := fmt.Sprintf("read-%d", i)
		userText := fmt.Sprintf("Inspect module %d and summarize findings.", i)
		replyText := fmt.Sprintf("Reviewed module %d and noted key findings.", i)
		rawTokens += tokens.Text(userText) + tokens.Text(string(largeVal)) + tokens.Text(replyText)

		history = append(history,
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, userText)), now),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
				canonical.Block{Index: 0, Kind: "tool_request", Data: &canonical.ToolRequest{ID: callID, Name: "read_file"}},
			), now),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
				canonical.Block{Index: 0, Kind: "tool_response", Data: &canonical.ToolResponse{
					ID: callID, Name: "read_file", Revision: rev, Status: canonical.ToolSuccess,
					Format: canonical.JSON, Result: canonical.Payload{Value: largeVal},
				}},
			), now),
		)
		pendingFold = append(pendingFold, callID)
		if len(pendingFold) >= 10 && i+2 < turns {
			foldPayload, _ := json.Marshal(map[string]any{"action": "fold_outputs", "folded": pendingFold[:len(pendingFold)-1]})
			history = append(history, canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User,
				canonical.Block{Index: 0, Kind: "tool_response", Data: &canonical.ToolResponse{
					ID: fmt.Sprintf("mc-%d", i), Name: manageContextToolName, Revision: rev, Status: canonical.ToolSuccess,
					Format: canonical.JSON, Result: canonical.Payload{Value: foldPayload},
				}},
			), now))
			pendingFold = pendingFold[len(pendingFold)-1:]
		}
		history = append(history, canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, replyText)), now))
	}
	return history, rawTokens
}

// BenchmarkSessionProjectionScaling measures prompt-projection latency, memory
// allocations, and token savings across 10/50/100/200 cumulative turns.
func BenchmarkSessionProjectionScaling(b *testing.B) {
	tools := []fantasy.FunctionTool{{Name: "read_tool_output"}, {Name: manageContextToolName}}
	for _, turns := range []int{10, 50, 100, 200} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			history, rawTokens := buildMultiTurnBenchHistory(turns)
			var lastProjected []canonical.Record
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				projected := append([]canonical.Record(nil), history...)
				projectContextPressure(projected, history, tools)
				lastProjected = projected
			}
			b.StopTimer()
			var projectedTokens uint64
			var projectedBytes int
			for _, rec := range lastProjected {
				m := rec.Message()
				if m == nil {
					continue
				}
				for _, blk := range m.Content {
					switch v := blk.Data.(type) {
					case *canonical.TextContent:
						projectedBytes += len(v.Text)
						projectedTokens += tokens.Text(v.Text)
					case *canonical.ToolResponse:
						projectedBytes += len(v.Result.Value)
						projectedTokens += tokens.Text(string(v.Result.Value))
					}
				}
			}
			savedPct := 0.0
			if rawTokens > 0 && rawTokens >= projectedTokens {
				savedPct = float64(rawTokens-projectedTokens) * 100 / float64(rawTokens)
			}
			b.ReportMetric(float64(rawTokens), "raw-tokens")
			b.ReportMetric(float64(projectedTokens), "prompt-tokens")
			b.ReportMetric(savedPct, "tokens-saved-%")
			b.ReportMetric(float64(projectedBytes)/float64(turns), "B/turn")
		})
	}
}

// BenchmarkSessionMultiTurnLiveHeapGrowth runs N real SQLite + Runtime turns on
// a single session to track cumulative live heap retention, per-turn latency,
// and goroutine stability for cross-harness comparison.
func BenchmarkSessionMultiTurnLiveHeapGrowth(b *testing.B) {
	payload := strings.Repeat("package demo // realistic 4KB file read chunk\n", 90)
	for _, turns := range []int{10, 30, 60} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				b.StopTimer()
				totalTurns := turns + 1 // 1 warm-up + N measured turns
				scripts := make([]script, 0, totalTurns*2)
				for i := range totalTurns {
					scripts = append(scripts,
						response(call(fmt.Sprintf("r-%d", i), "read_file", `{}`), workingSetUsage(1500)),
						response(text(fmt.Sprintf("Completed turn %d.", i)), workingSetUsage(1600)),
					)
				}
				m := &scriptedModel{scripts: scripts}
				readTool := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
					return ToolResult{Value: map[string]any{"content": payload}}
				})
				f := newFixtureWithTimeout(b, m, 60*time.Second, readTool)
				f.start()

				// Warm-up turn to stabilize lazy caches and SQLite pools.
				f.waitRun(f.submit("Warm-up turn"), protocol.ConversationStatusCompleted)
				m.mu.Lock()
				m.calls = nil
				m.mu.Unlock()
				runtime.GC()
				runtime.GC()
				var beforeMem runtime.MemStats
				runtime.ReadMemStats(&beforeMem)
				beforeGoroutines := runtime.NumGoroutine()

				start := time.Now()
				b.StartTimer()
				for i := range turns {
					f.waitRun(f.submit(fmt.Sprintf("Turn %d: inspect and summarize", i)), protocol.ConversationStatusCompleted)
					// Discard test-spy call history so heap metrics reflect Sailry runtime, not the test harness.
					m.mu.Lock()
					m.calls = nil
					m.mu.Unlock()
				}
				b.StopTimer()
				elapsed := time.Since(start)

				runtime.GC()
				runtime.GC()
				var afterMem runtime.MemStats
				runtime.ReadMemStats(&afterMem)
				afterGoroutines := runtime.NumGoroutine()

				var liveHeapKB float64
				if afterMem.HeapAlloc > beforeMem.HeapAlloc {
					liveHeapKB = float64(afterMem.HeapAlloc-beforeMem.HeapAlloc) / 1024.0
				}
				goroutineDelta := afterGoroutines - beforeGoroutines
				if goroutineDelta > 4 {
					b.Fatalf("goroutine leak detected after %d turns: before=%d after=%d (delta=%d)", turns, beforeGoroutines, afterGoroutines, goroutineDelta)
				}
				b.ReportMetric(liveHeapKB, "live-heap-KB")
				b.ReportMetric(liveHeapKB/float64(turns), "heap-KB/turn")
				b.ReportMetric(float64(elapsed.Milliseconds())/float64(turns), "ms/turn")
				b.ReportMetric(float64(goroutineDelta), "goroutines-delta")
			}
		})
	}
}

// BenchmarkSessionRepeatedCompactionGrowth runs a long single session that
// repeatedly crosses the compaction threshold, measuring live heap retention,
// SQLite disk footprint, compaction count, and goroutine stability.
func BenchmarkSessionRepeatedCompactionGrowth(b *testing.B) {
	payload := strings.Repeat("package demo // 4KB compaction benchmark chunk\n", 90)
	for _, turns := range []int{20, 40} {
		b.Run(fmt.Sprintf("turns=%d", turns), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				b.StopTimer()
				var compactions atomic.Int64
				var callSeq atomic.Int64
				bm := &benchLanguageModel{
					run: func(_ context.Context, c fantasy.Call, yield func(fantasy.StreamPart) bool) {
						if len(c.Tools) == 0 {
							n := compactions.Add(1)
							_ = yield(text(fmt.Sprintf(`{"user_intent":["Rolled session handoff #%d"]}`, n))) && yield(finish())
							return
						}
						if promptEndsAfterTool(c.Prompt) {
							_ = yield(text("Turn completed.")) && yield(workingSetUsage(26000))
							return
						}
						id := fmt.Sprintf("read-%d", callSeq.Add(1))
						_ = yield(call(id, "read_file", `{}`)) && yield(workingSetUsage(26000))
					},
				}
				readTool := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
					return ToolResult{Value: map[string]any{"content": payload}}
				})
				f := newFixtureWithTimeout(b, nil, 90*time.Second, readTool)
				f.r.model = func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return bm, nil }
				f.start()

				// Warm-up turn.
				f.waitRun(f.submit("Warm-up turn"), protocol.ConversationStatusCompleted)
				runtime.GC()
				runtime.GC()
				var beforeMem runtime.MemStats
				runtime.ReadMemStats(&beforeMem)
				beforeGoroutines := runtime.NumGoroutine()

				start := time.Now()
				b.StartTimer()
				for i := range turns {
					f.waitRun(f.submit(fmt.Sprintf("Compaction turn %d: inspect and summarize", i)), protocol.ConversationStatusCompleted)
				}
				b.StopTimer()
				elapsed := time.Since(start)

				runtime.GC()
				runtime.GC()
				var afterMem runtime.MemStats
				runtime.ReadMemStats(&afterMem)
				afterGoroutines := runtime.NumGoroutine()

				if compactions.Load() < 2 {
					b.Fatalf("expected >= 2 real compactions across %d turns, got %d", turns, compactions.Load())
				}
				f.r.mu.Lock()
				activeCount := len(f.r.active)
				f.r.mu.Unlock()
				if activeCount != 0 {
					b.Fatalf("runtime retained %d active turns after completion", activeCount)
				}
				var liveHeapKB float64
				if afterMem.HeapAlloc > beforeMem.HeapAlloc {
					liveHeapKB = float64(afterMem.HeapAlloc-beforeMem.HeapAlloc) / 1024.0
				}
				goroutineDelta := afterGoroutines - beforeGoroutines
				if goroutineDelta > 4 {
					b.Fatalf("goroutine leak after %d turns with %d compactions: delta=%d", turns, compactions.Load(), goroutineDelta)
				}
				sqliteKB := float64(sqliteProfileBytes(f.r.profile)) / 1024.0
				b.ReportMetric(float64(compactions.Load()), "compactions")
				b.ReportMetric(liveHeapKB, "live-heap-KB")
				b.ReportMetric(liveHeapKB/float64(turns), "heap-KB/turn")
				b.ReportMetric(sqliteKB, "sqlite-KB")
				b.ReportMetric(float64(elapsed.Milliseconds())/float64(turns), "ms/turn")
				b.ReportMetric(float64(goroutineDelta), "goroutines-delta")
			}
		})
	}
}

// BenchmarkConcurrentSubagentsReclamation fans out N concurrent child subagents
// in a single parent turn and verifies full heap, state, and goroutine
// reclamation upon settlement.
func BenchmarkConcurrentSubagentsReclamation(b *testing.B) {
	payload := strings.Repeat("func shard() {} // 2KB child read\n", 60)
	for _, children := range []int{4, 8, 16} {
		b.Run(fmt.Sprintf("children=%d", children), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				b.StopTimer()
				var childCallSeq atomic.Int64
				var fanout atomic.Int32
				fanout.Store(2) // warm-up fan-out
				var parentDone atomic.Bool
				bm := &benchLanguageModel{
					run: func(_ context.Context, c fantasy.Call, yield func(fantasy.StreamPart) bool) {
						isParent := slices.ContainsFunc(c.Tools, func(t fantasy.Tool) bool { return t.GetName() == "spawn_agent" })
						if !isParent {
							if promptEndsAfterTool(c.Prompt) {
								_ = yield(text("Child finding ok.")) && yield(workingSetUsage(1200))
								return
							}
							id := fmt.Sprintf("cr-%d", childCallSeq.Add(1))
							_ = yield(call(id, "read_file", `{}`)) && yield(workingSetUsage(1200))
							return
						}
						if parentDone.Load() {
							_ = yield(text("Synthesized all child findings.")) && yield(workingSetUsage(1500))
							return
						}
						parentDone.Store(true)
						n := int(fanout.Load())
						for i := range n {
							args := fmt.Sprintf(`{"task":"Inspect shard %d","overlap":false}`, i)
							if !yield(call(fmt.Sprintf("sp-%d-%d", n, i), "spawn_agent", args)) {
								return
							}
						}
						_ = yield(workingSetUsage(1500))
					},
				}
				readTool := objectTool("read_file", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
					return ToolResult{Value: map[string]any{"content": payload}}
				})
				f := newFixtureWithTimeout(b, nil, 90*time.Second, readTool)
				f.r.model = func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return bm, nil }
				f.start()

				// Warm-up with 2 children.
				parentDone.Store(false)
				f.waitRun(f.submit("Warm-up subagents"), protocol.ConversationStatusCompleted)
				runtime.GC()
				runtime.GC()
				var beforeMem runtime.MemStats
				runtime.ReadMemStats(&beforeMem)
				beforeGoroutines := runtime.NumGoroutine()

				fanout.Store(int32(children))
				parentDone.Store(false)
				start := time.Now()
				b.StartTimer()
				f.waitRun(f.submit(fmt.Sprintf("Fan out %d children", children)), protocol.ConversationStatusCompleted)
				b.StopTimer()
				elapsed := time.Since(start)

				runtime.GC()
				runtime.GC()
				var afterMem runtime.MemStats
				runtime.ReadMemStats(&afterMem)
				afterGoroutines := runtime.NumGoroutine()

				f.r.mu.Lock()
				activeCount, childrenCount := len(f.r.active), len(f.r.children)
				f.r.mu.Unlock()
				if activeCount != 0 || childrenCount != 0 {
					b.Fatalf("runtime retained state after %d children: active=%d children=%d", children, activeCount, childrenCount)
				}
				var liveHeapKB float64
				if afterMem.HeapAlloc > beforeMem.HeapAlloc {
					liveHeapKB = float64(afterMem.HeapAlloc-beforeMem.HeapAlloc) / 1024.0
				}
				goroutineDelta := afterGoroutines - beforeGoroutines
				if goroutineDelta > 4 {
					b.Fatalf("goroutine leak after %d children: before=%d after=%d (delta=%d)", children, beforeGoroutines, afterGoroutines, goroutineDelta)
				}
				b.ReportMetric(liveHeapKB, "live-heap-KB")
				b.ReportMetric(liveHeapKB/float64(children), "heap-KB/child")
				b.ReportMetric(float64(elapsed.Milliseconds())/float64(children), "ms/child")
				b.ReportMetric(float64(goroutineDelta), "goroutines-delta")
			}
		})
	}
}

func BenchmarkRunToolPipelineFanoutFilterAggregate(b *testing.B) {
	items := make([]map[string]any, 20)
	for i := range items {
		items[i] = map[string]any{"id": fmt.Sprintf("item-%d", i), "keep": i%2 == 0}
	}
	blob := strings.Repeat("raw-mcp-metadata-", 80) // ~1.3KB per item
	listTool := objectTool("list_items", true, true, func(_ context.Context, _ canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"items": items}}
	})
	fetchTool := objectTool("fetch_item", true, true, func(_ context.Context, call canonical.ToolRequest) ToolResult {
		var a struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		return ToolResult{Value: map[string]any{"id": a.ID, "owner": "team-a", "score": 5, "blob": blob}}
	})
	r := &Runtime{}
	x := &execution{ctx: context.Background(), tools: []Tool{listTool, fetchTool}}
	ptc := r.runToolPipelineTool(x)
	x.tools = append(x.tools, ptc)

	req := canonical.ToolRequest{
		ID:   "ptc-bench",
		Name: runToolPipelineToolName,
		Arguments: json.RawMessage(`{
			"steps": [
				{"id": "all", "kind": "call", "tool": "list_items", "arguments": {}},
				{"id": "kept", "kind": "transform", "from": "$steps.all.items", "filter": [{"field": "keep", "op": "eq", "value": true}]},
				{"id": "fetched", "kind": "for_each", "from": "$steps.kept", "tool": "fetch_item", "arguments": {"id": "$item.id"}},
				{"id": "summary", "kind": "aggregate", "from": "$steps.fetched", "group_by": "owner", "sum": "score"}
			],
			"return": "summary"
		}`),
	}
	var outBytes int
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		res := ptc.Execute(ctx, req)
		if res.Failure != nil {
			b.Fatal(res.Failure)
		}
		if outBytes == 0 {
			raw, _ := json.Marshal(res.Value)
			outBytes = len(raw)
		}
	}
	b.StopTimer()
	rawBytes := 10 * (len(blob) + 64)
	b.ReportMetric(float64(rawBytes), "raw-bytes")
	b.ReportMetric(float64(outBytes), "output-bytes")
}
