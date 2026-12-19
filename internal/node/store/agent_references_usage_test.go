package store

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestReferenceUsageResponsesComparison(t *testing.T) {
	for _, tc := range []struct {
		relation               string
		shared, items          uint64
		input, cached          uint64
		inputDelta, cacheDelta int64
	}{
		{"appended", 80, 84, 95000, 86697, 5000, 0},
		{"diverged", 2, 84, 95000, 1200, 5000, -85497},
		{"diverged", 79, 84, 95000, 86697, 5000, 0},
		{"truncated", 20, 20, 24000, 0, -66000, -86697},
		{"equal", 80, 80, 90000, 90000, 0, 3303},
	} {
		row := referenceUsageRequest{
			Usage: referenceUsageTokens{Input: &tc.input, CachedInput: &tc.cached},
			ResponsesBoundary: &protocol.ConversationResponsesBoundary{
				PreviousInputTokens: ptr(uint64(90000)), PreviousCachedInput: ptr(uint64(86697)),
				SharedInputItems: tc.shared, PreviousInputItems: 80, InputItems: tc.items,
				InstructionsEqual: true, ToolsEqual: true, CacheOptionsEqual: true, OtherFieldsEqual: true,
			},
		}
		row.compareResponses()
		if row.InputRelation != tc.relation || row.InputDelta == nil || *row.InputDelta != tc.inputDelta || row.CachedInputDelta == nil || *row.CachedInputDelta != tc.cacheDelta {
			t.Fatalf("expected %s, input delta %d and cache delta %d; got %+v", tc.relation, tc.inputDelta, tc.cacheDelta, row)
		}
		raw, err := json.Marshal(row)
		if err != nil || tc.cacheDelta == 0 && !strings.Contains(string(raw), `"cached_input_delta":0`) {
			t.Fatal("a measured zero delta must survive serialization")
		}
	}
	// Old records lack previous input tokens. Cache reads can also be unreported.
	row := referenceUsageRequest{Usage: referenceUsageTokens{Input: ptr(uint64(100))}, ResponsesBoundary: &protocol.ConversationResponsesBoundary{PreviousCachedInput: ptr(uint64(0))}}
	row.compareResponses()
	raw, err := json.Marshal(row)
	if err != nil || strings.Contains(string(raw), "_delta") {
		t.Fatal("missing counters must not produce deltas")
	}
}
