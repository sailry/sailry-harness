package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"lukechampine.com/blake3"
)

func TestResponseBlockPreservesIntegerPrecision(t *testing.T) {
	const want = `{"data":{"rows":[[9223372036854775807,-9223372036854775808]]},"total":18446744073709551615}`
	revision := fmt.Sprintf("%x", blake3.Sum256([]byte(want)))
	for name, result := range map[string]ToolResult{
		"native": {Format: canonical.JSON, Value: map[string]any{
			"total": uint64(math.MaxUint64), "data": map[string]any{"rows": [][]int64{{math.MaxInt64, math.MinInt64}}},
		}},
		"history": {Value: "private", HistoryValue: json.RawMessage(`{"total":18446744073709551615, "data":{"rows":[[9223372036854775807,-9223372036854775808]]}}`)},
	} {
		t.Run(name, func(t *testing.T) {
			block := responseBlock(0, canonical.ToolRequest{}, result)
			response := block.Data.(*canonical.ToolResponse)
			if string(response.Result.Value) != want || response.Revision != revision || response.Format != canonical.JSON {
				t.Fatalf("payload %s, revision %s, format %v", response.Result.Value, response.Revision, response.Format)
			}
		})
	}
}
