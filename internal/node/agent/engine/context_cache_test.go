package engine

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/output"
)

func TestContextPressureHotPrefix(t *testing.T) {
	t.Parallel()
	batch := func(step int, input, cached uint64) []canonical.Record {
		exchange := pressureExchange(step, input, fmt.Sprintf("pkg/cache%d.go", step))
		exchange[0].Metadata.Execution.Observation.ContextLimit = new(uint32(400_000))
		exchange[0].MutableMessage().Usage.CacheRead = &cached
		return exchange
	}
	var history []canonical.Record
	for i := range 12 {
		history = append(history, batch(i, 240_000, 0)...)
	}
	var cache output.Cache
	before := pressureProjection(history, &cache, true)
	for _, tc := range []struct {
		name          string
		input, cached uint64
		stable        bool
	}{
		{"hot", 263092, 245017, true},
		{"threshold", 260000, 234000, true},
		{"below threshold", 260000, 233999, false},
		{"invalid count", 263092, 263093, false},
		{"cold", 263092, 0, false},
		{"partial", 263092, 6400, false},
		{"past old delay", 320000, 310000, true},
		{"near limit", 380000, 361000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extended := append(history, batch(12, tc.input, tc.cached)...)
			got := pressureProjection(extended, &cache, true)
			unchanged := 0
			for i := 1; i < len(before); i += 2 {
				if reflect.DeepEqual(before[i], got[i]) {
					unchanged++
				}
			}
			t.Logf("unchanged historical tool results: %d/%d", unchanged, len(before)/2)
			if tc.stable && !reflect.DeepEqual(before, got[:len(before)]) {
				t.Fatal("stable prefix changed")
			}
			if (unchanged == len(before)/2) != tc.stable {
				t.Fatal("unexpected cache boundary")
			}
			if !reflect.DeepEqual(got, pressureProjection(extended, new(output.Cache), true)) {
				t.Fatal("cold replay disagrees")
			}
		})
	}
	t.Run("transient miss", func(t *testing.T) {
		hot := append(history, batch(12, 263092, 245017)...)
		dip := append(hot, batch(13, 270000, 0)...)
		recovered := append(dip, batch(14, 276000, 260000)...)
		got := pressureProjection(recovered, new(output.Cache), true)
		if !reflect.DeepEqual(before, got[:len(before)]) {
			t.Fatal("one miss rewrote a hot prefix")
		}
		cold := append(dip, batch(14, 276000, 0)...)
		if reflect.DeepEqual(before, pressureProjection(cold, new(output.Cache), true)[:len(before)]) {
			t.Fatal("sustained misses bypassed pressure")
		}
	})
	t.Run("hot admission and hard budget", func(t *testing.T) {
		var records []canonical.Record
		for i := range 34 {
			pair := batch(i, 300000, 290000)
			call := pair[0].Message().Content[0].Data.(*canonical.ToolRequest)
			call.Name = "git_diff"
			pair[1].Message().Content[0] = responseBlock(0, *call, ToolResult{Value: map[string]any{"diff": "start-diff" + strings.Repeat("+line of context\n", 3000) + "end-diff"}})
			records = append(records, pair...)
		}
		short := pressureProjection(records[:48], new(output.Cache), true)
		first := short[1].Message().Content[0].Data.(*canonical.ToolResponse).Result.Value
		if len(first) > 16<<10 || !bytes.Contains(first, []byte("start-diff")) || !bytes.Contains(first, []byte("end-diff")) || !bytes.Contains(first, []byte("read_tool_output")) {
			t.Fatal("missing recoverable preview")
		}
		full := pressureProjection(records, new(output.Cache), true)
		if reflect.DeepEqual(short[1], full[1]) {
			t.Fatal("hot results bypassed the byte cap")
		}
		t.Logf("first preview: %d bytes, unchanged for 24 tool batches, folded by 34", len(first))
	})
}
