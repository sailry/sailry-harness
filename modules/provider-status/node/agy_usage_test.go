package providerstatusnode

import (
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDecodeAgyUsageJSON(t *testing.T) {
	body := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.589,"reset_time":"2026-12-08T06:07:23Z"},{"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.948,"reset_time":"2026-12-03T11:11:11Z"}]},{"name":"Claude and GPT models","buckets":[{"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.8,"reset_time":"2026-12-06T14:35:00Z"},{"id":"3p-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}]}]}}}`

	usage, err := DecodeAccountUsage(protocol.AuthenticationPlugin, protocol.PluginHttpResponse{
		Status: 200,
		Body:   body,
	}, time.Now())
	if err != nil {
		t.Fatalf("DecodeAccountUsage(agy json): %v", err)
	}
	if len(usage.Windows) != 4 {
		t.Fatalf("windows len = %d, want 4: %+v", len(usage.Windows), usage.Windows)
	}
	want := []struct {
		key      string
		used     float64
		hasReset bool
	}{
		{"agy_gemini_five_hour", 5.2, true},
		{"agy_gemini_seven_day", 41.1, true},
		{"agy_claude_gpt_five_hour", 0, false},
		{"agy_claude_gpt_seven_day", 20, true},
	}
	for i, tc := range want {
		got := usage.Windows[i]
		if got.Key != tc.key {
			t.Fatalf("window[%d].Key = %q, want %q", i, got.Key, tc.key)
		}
		if got.Used == nil || *got.Used != tc.used {
			t.Fatalf("window[%d].Used = %v, want %v", i, got.Used, tc.used)
		}
		if (got.ResetMs != nil) != tc.hasReset {
			t.Fatalf("window[%d].ResetMs = %v, want hasReset=%v", i, got.ResetMs, tc.hasReset)
		}
	}
}

func TestDecodeAgyUsageTSVFallback(t *testing.T) {
	body := "Gemini Models\tWeekly Limit Remaining\t59%\t2026-12-08T06:07:23Z\n" +
		"Gemini Models\tFive Hour Limit Remaining\t95%\t2026-12-03T11:11:11Z\n"

	usage, err := DecodeAccountUsage(protocol.AuthenticationPlugin, protocol.PluginHttpResponse{
		Status: 200,
		Body:   body,
	}, time.Now())
	if err != nil {
		t.Fatalf("DecodeAccountUsage(agy tsv): %v", err)
	}
	if len(usage.Windows) != 2 || usage.Windows[0].Key != "agy_gemini_five_hour" || *usage.Windows[0].Used != 5 || usage.Windows[1].Key != "agy_gemini_seven_day" || *usage.Windows[1].Used != 41 {
		t.Fatalf("unexpected TSV fallback windows: %+v", usage.Windows)
	}
}
