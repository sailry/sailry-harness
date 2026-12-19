package observation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestResponsesBoundaryCacheOptions(t *testing.T) {
	const key = `,"prompt_cache_key":"private-key"`
	const options = `,"prompt_cache_options":{"mode":"explicit","ttl":"private-ttl"}`
	for _, tc := range []struct {
		before, after, state string
		equal, otherEqual    bool
	}{
		{"", "", "absent", true, true},
		{"", key, "added", false, true},
		{key, "", "removed", false, true},
		{key, `,"prompt_cache_key":"private-replacement"`, "changed", false, true},
		{key + options, options + key, "equal", true, true},
		{key + options, key + `,"prompt_cache_options":{"mode":"explicit","ttl":"private-new"}`, "equal", false, true},
		{key, key + `,"prompt_cache_retention":"private-duration"`, "equal", false, true},
		{options, options + `,"private-field":42`, "absent", true, false},
	} {
		var history ResponsesHistory
		_, trace := history.Start(t.Context(), protocol.NewSessionID(), protocol.NewTurnID())
		measure := func(fields string) *protocol.ConversationResponsesBoundary {
			_, shape := trace.Prepare([]byte(`{"input":[]`+fields+`}`), nil)
			return trace.Record("fixture", 1, nil, shape)
		}
		measure(tc.before)
		got := measure(tc.after)
		if got == nil || got.CacheKeyState != tc.state || got.CacheOptionsEqual != tc.equal || got.OtherFieldsEqual != tc.otherEqual {
			t.Fatalf("expected key %s, options equal %v, other equal %v; got %+v", tc.state, tc.equal, tc.otherEqual, got)
		}
		raw, err := json.Marshal(got)
		if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "digest") {
			t.Fatal("cache comparison must not disclose field names, values or digests")
		}
	}
}
