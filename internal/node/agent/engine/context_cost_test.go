package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestContextPressureCostPolicyPersisted(t *testing.T) {
	t.Parallel()
	part := finish()
	part.ProviderMetadata = fantasy.ProviderMetadata{model.UsageMetadataKey: &model.UsageMetadata{
		Reported: true, Precise: true, Input: new(int64(131221)), Output: new(int64(39)), CacheRead: new(int64(115646)),
	}}
	scripted := &scriptedModel{scripts: []script{
		response(call("cost-probe", "probe", `{}`), part),
		response(text("Done."), finish()),
	}}
	probe := objectTool("probe", true, true, func(context.Context, canonical.ToolRequest) ToolResult {
		return ToolResult{Format: canonical.JSON, Value: "ok"}
	})
	f := newFixture(t, scripted, probe)
	setWorkingSetWindow(t, f)
	f.start()
	turn := f.submit("Run the probe.")
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	for _, record := range f.state().Records {
		if record.Turn != turn || record.Metadata.Execution == nil || !record.Metadata.Execution.CostAwareAdmission {
			continue
		}
		m := record.Message()
		if m == nil || m.Usage == nil || m.Usage.Pricing == nil || mainContextWindow(record) != 1000000 {
			t.Fatal("missing captured pricing or model context")
		}
		if _, protect := cacheProtection(record, m, hotLargeBatch(record, m)); !protect {
			t.Fatal("stored usage did not protect the turn")
		}
		return
	}
	t.Fatal("no cost-aware tool request was recorded")
}

func TestContextPressurePricedTurn(t *testing.T) {
	t.Parallel()
	var history []canonical.Record
	for i := range 31 {
		pair := pressureExchange(i, 120000, fmt.Sprintf("pkg/large%d.go", i))
		pair[0].Metadata.Execution.Observation.ContextLimit = new(uint32(400000))
		history = append(history, pair...)
	}
	var cache output.Cache
	before := pressureProjection(history, &cache, true)
	for _, tc := range []struct {
		name            string
		cached, read    uint64
		priced, protect bool
	}{
		{"discounted", 115646, 5782, true, true},
		{"full price", 115646, 115646, true, false},
		{"no catalog", 115646, 0, false, true},
		{"no usage", 0, 0, false, false},
		{"small hit", 6400, 320, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := pressureExchange(31, 131221, "new.go")
			pair[0].Turn, pair[1].Turn = protocol.TurnID{2}, protocol.TurnID{2}
			pair[0].Metadata.Execution.Observation.ContextLimit = new(uint32(400000))
			pair[0].Metadata.Execution.CostAwareAdmission = true
			m := pair[0].MutableMessage()
			m.Usage.CacheRead = &tc.cached
			if tc.priced {
				m.Usage.Pricing = costReceipt(131221-tc.cached, tc.read)
			}
			call := m.Content[0].Data.(*canonical.ToolRequest)
			call.Name = "git_diff"
			pair[1].Message().Content[0] = responseBlock(0, *call, ToolResult{Value: map[string]any{"diff": "start-diff" + strings.Repeat("+line of context\n", 3000) + "end-diff"}})
			extended := append(history, pair...)
			got := pressureProjection(extended, &cache, true)
			changed := 0
			for i := 1; i < len(before); i += 2 {
				if !reflect.DeepEqual(before[i], got[i]) {
					changed++
				}
			}
			preview := got[len(got)-1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
			t.Logf("old results changed: %d/31; new preview: %d bytes", changed, len(preview))
			if tc.protect != (changed == 0) || tc.protect && !reflect.DeepEqual(before, got[:len(before)]) {
				t.Fatal("unexpected turn boundary")
			}
			if tc.protect && len(preview) > 16<<10 || !bytes.Contains(preview, []byte("read_tool_output")) || !bytes.Contains(preview, []byte("end-diff")) {
				t.Fatal("missing recoverable preview")
			}
			if !reflect.DeepEqual(got, pressureProjection(extended, new(output.Cache), true)) {
				t.Fatal("replay differs")
			}
			if tc.protect {
				pair[0].Metadata.Execution.CostAwareAdmission = false
				legacy := pressureProjection(extended, new(output.Cache), true)
				if reflect.DeepEqual(before[1], legacy[1]) {
					t.Fatal("old fold undone on upgrade")
				}
				if !reflect.DeepEqual(legacy, pressureProjection(append(extended, pressureExchange(32, 1200, "later.go")...), new(output.Cache), true)[:len(legacy)]) {
					t.Fatal("a later batch changed historical output")
				}
			}
		})
	}
}

func TestContextPressureCostEvidence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                                        string
		cached, write, price, readPrice, writePrice uint64
		window, turn                                bool
	}{
		{"discount", 240000, 0, 60000, 12000, 0, true, true},
		{"expensive cache", 285000, 0, 15000, 270000, 0, false, false},
		{"free cache", 240000, 0, 60000, 0, 0, true, true},
		{"cheap write", 240000, 30000, 30000, 12000, 37500, true, true},
		{"costly write", 240000, 30000, 30000, 12000, 130000, false, false},
		{"invalid write", 285000, 30000, 15000, 0, 0, false, false},
		{"no input rate", 255000, 0, 0, 0, 0, false, true},
		{"no price below threshold", 254999, 0, 0, 0, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := pressureExchange(1, 300000, "cost.go")
			r := pair[0]
			r.Metadata.Execution.Observation.ContextLimit = new(uint32(400000))
			r.Metadata.Execution.CostAwareAdmission = true
			u := r.MutableMessage().Usage
			u.CacheRead, u.CacheWrite = &tc.cached, &tc.write
			u.Pricing = costReceipt(tc.price, tc.readPrice)
			u.Pricing.Estimate.Breakdown.CacheWrite = tc.writePrice
			u.Pricing.Estimate.UsdMicros += tc.writePrice
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			var saved canonical.Record
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			if !saved.Metadata.Execution.CostAwareAdmission {
				t.Fatal("policy missing from persisted record")
			}
			m := saved.Message()
			window, turn := cacheProtection(saved, m, hotLargeBatch(saved, m))
			if window != tc.window || turn != tc.turn {
				t.Fatalf("protection = %v/%v", window, turn)
			}
		})
	}
}

func costReceipt(input, read uint64) *canonical.UsagePricing {
	return &canonical.UsagePricing{Estimate: &protocol.UsageCost{Responses: 1, UsdMicros: input + read, Breakdown: &protocol.UsageCostBreakdown{Input: input, CacheRead: read}}}
}
