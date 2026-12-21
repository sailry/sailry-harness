package conversation

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestPickPrimaryQuotaChipLowestRemainingAcrossProviders(t *testing.T) {
	t.Parallel()

	// 1. Across Antigravity + ChatGPT OAuth (all remaining %):
	// Gemini 5h = 93.7%, Gemini 7d = 58.6%, Claude/GPT 5h = 100%, Claude/GPT 7d = 80%, ChatGPT 7d = 100%.
	// Most used (= lowest remaining) is Gemini 7d at 58.6% -> chip shows 59% 7d.
	agy := Metric{
		Label:   "Antigravity",
		Primary: true,
		Rows: []Row{
			{Key: "agy_gemini_five_hour", Label: "Gemini 5h", Value: "93.7%", Detail: "12-03 19:11", Meter: true, Progress: 93.7},
			{Key: "agy_gemini_seven_day", Label: "Gemini 7d", Value: "58.6%", Detail: "12-08 14:07", Meter: true, Progress: 58.6},
			{Key: "agy_claude_gpt_five_hour", Label: "Claude / GPT 5h", Value: "100%", Detail: "", Meter: true, Progress: 100},
			{Key: "agy_claude_gpt_seven_day", Label: "Claude / GPT 7d", Value: "80%", Detail: "12-06 22:35", Meter: true, Progress: 80},
		},
	}
	oauth := Metric{
		Label: "ChatGPT OAuth",
		Rows: []Row{
			{Key: "seven_day", Label: "7d", Value: "100%", Detail: "12-10 16:08", Meter: true, Progress: 100},
		},
	}
	got, ok := pickPrimaryQuotaChip([]Metric{agy, oauth})
	if !ok || got.Label != "7d" || got.Percent != 58.6 || got.Provider != "Antigravity" || got.RowLabel != "Gemini 7d" {
		t.Fatalf("got (%+v, %v), want Antigravity Gemini 7d 58.6%%", got, ok)
	}
	if lbl := quotaChipPercentLabel(got.Percent); lbl != "59%" {
		t.Fatalf("chip label = %q, want 59%%", lbl)
	}

	// 2. When secondary provider drops to critical (4% remaining), bottom chip surfaces it immediately.
	oauth.Rows[0].Progress = 4
	oauth.Rows[0].Value = "4%"
	got, ok = pickPrimaryQuotaChip([]Metric{agy, oauth})
	if !ok || got.Label != "7d" || got.Percent != 4 || got.Provider != "ChatGPT OAuth" {
		t.Fatalf("critical secondary got (%+v, %v), want ChatGPT OAuth 7d 4%%", got, ok)
	}

	// 3. When all windows are 100% remaining, tie-break prefers primary provider and 5h over 7d.
	fresh := Metric{
		Label:   "Claude",
		Primary: true,
		Rows: []Row{
			{Key: "seven_day", Label: "7d", Value: "100%", Meter: true, Progress: 100},
			{Key: "five_hour", Label: "5h", Value: "100%", Meter: true, Progress: 100},
		},
	}
	got, ok = pickPrimaryQuotaChip([]Metric{fresh})
	if !ok || got.Label != "5h" || got.Percent != 100 {
		t.Fatalf("fresh tie-break got (%+v, %v), want 5h 100%%", got, ok)
	}
}

func TestQuotaChipAndPopoverConsistentRemainingPercent(t *testing.T) {
	// Threshold alignment between chip and popover tile tones/colors.
	for _, tc := range []struct {
		rem  float64
		tone kit.Tone
	}{
		{4, kit.Negative},
		{5, kit.Negative},
		{20, kit.Caution},
		{25, kit.Caution},
		{58.6, kit.Positive},
	} {
		if got := quotaRingTone(tc.rem); got != tc.tone {
			t.Fatalf("quotaRingTone(%.1f) = %v, want %v", tc.rem, got, tc.tone)
		}
	}

	state := &ContextMeterState{
		Metrics: func(*ui.Context) MetricSet {
			return MetricSet{Lead: []Metric{{
				ID:      "agy",
				Label:   "Antigravity",
				Primary: true,
				Rows: []Row{
					{Key: "agy_gemini_five_hour", Label: "Gemini 5h", Value: "93.7%", Meter: true, Progress: 93.7},
					{Key: "agy_gemini_seven_day", Label: "Gemini 7d", Value: "58.6%", Meter: true, Progress: 58.6},
				},
			}}}
		},
	}
	stats := &ContextStats{Model: "gemini-4"}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Align(style.End), style.Padding(24)).Children(func() {
			ContextMeter(c, state, stats)
		})
	}, 900, 900, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("7d 59%"); err != nil {
		t.Fatalf("click quota chip: %v (texts: %q)", err, tt.Texts())
	}
	for range 4 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}
	texts := tt.Texts()
	if !slices.Contains(texts, "58.6%") || !slices.Contains(texts, "93.7%") {
		t.Fatalf("popover did not show matching remaining percentages (58.6%%, 93.7%%): %q", texts)
	}
	if slices.Contains(texts, "41.4%") || slices.Contains(texts, "6.3%") {
		t.Fatalf("popover inverted remaining percentages into used percentages: %q", texts)
	}
}

func TestResolvePeerStatsPrimaryMergedWhenActivePeerEmpty(t *testing.T) {
	t.Parallel()
	raw := &ContextStats{Model: "raw"}
	primaryMerged := &ContextStats{Model: "primary-merged"}
	specialist := &ContextStats{Model: "specialist"}
	raw.Peers = []ContextMeterPeer{
		{ID: "primary", Primary: true, Stats: primaryMerged, Loading: true},
		{ID: "bot:1", Stats: specialist},
	}

	s := &ContextMeterState{}
	got, loading := resolvePeerStats(s, raw)
	if got != primaryMerged || !loading {
		t.Fatalf("empty ActivePeer got (%v, %v), want primaryMerged and loading=true", got, loading)
	}

	s.ActivePeer = "bot:1"
	got, loading = resolvePeerStats(s, raw)
	if got != specialist || loading {
		t.Fatalf("selected specialist got (%v, %v), want specialist and loading=false", got, loading)
	}

	s.ActivePeer = "bot:gone"
	got, loading = resolvePeerStats(s, raw)
	if s.ActivePeer != "" || got != primaryMerged || !loading {
		t.Fatalf("evicted ActivePeer got (active=%q, stats=%v, loading=%v), want primaryMerged", s.ActivePeer, got, loading)
	}
}

func TestQuotaPopoverSingleMeterTileDoesNotCollapseHeight(t *testing.T) {
	var tile ui.Element
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Width(356), style.Padding(14, 16)).Children(func() {
			ui.Dynamic(func() {
				renderQuotaPopoverBody(c, []Metric{{
					ID:      "codex",
					Label:   "user@example.com",
					Primary: true,
					Rows: []Row{
						{Key: "seven_day", Label: "7d", Value: "97%", Detail: "12-10 20:29", Meter: true, Progress: 97},
						{Label: "Credits", Value: "24122.97"},
					},
				}})
				tile = renderQuotaMeterTile(c, "single-check", Row{
					Key: "seven_day", Label: "7d", Value: "97%", Detail: "12-10 20:29", Meter: true, Progress: 97,
				}, true, true)
			})

		})
	}, 400, 400, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	if bounds := tile.Bounds(); bounds.H < 40 {
		t.Fatalf("single quota meter tile collapsed vertically: bounds=%+v, want H>=40", bounds)
	}
	texts := tt.Texts()
	if !slices.Contains(texts, "Credits") || !slices.Contains(texts, "24122.97") || !slices.Contains(texts, "97%") {
		t.Fatalf("quota popover missing expected texts: %q", texts)
	}
}

func TestUsageDetailsRendersSemanticMeterTiles(t *testing.T) {
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Width(428), style.Padding(14, 16)).Children(func() {
			ui.Dynamic(func() {
				usageDetails(c, Metric{
					ID:    "antigravity",
					Label: "Antigravity",
					Value: "37.6%",
					Rows: []Row{
						{Key: "agy_gemini_five_hour", Label: "Gemini 5h", Value: "97.7%", Meter: true, Progress: 97.7},
						{Key: "agy_gemini_seven_day", Label: "Gemini 7d", Value: "37.6%", Meter: true, Progress: 37.6},
						{Key: "agy_claude_gpt_five_hour", Label: "Claude / GPT 5h", Value: "100%", Meter: true, Progress: 100},
						{Key: "agy_claude_gpt_seven_day", Label: "Claude / GPT 7d", Value: "100%", Meter: true, Progress: 100},
					},
				})
			})
		})
	}, 480, 300, "en")
	t.Cleanup(tt.Close)
	tt.Frame()

	texts := tt.Texts()
	for _, want := range []string{"Antigravity", "Gemini 5h", "97.7%", "Gemini 7d", "37.6%", "Claude / GPT 5h", "Claude / GPT 7d", "100%"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("usageDetails missing %q in %q", want, texts)
		}
	}
	if slices.Contains(texts, "—") {
		t.Fatalf("unexpected empty reset placeholder in %q", texts)
	}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleProgress {
			t.Fatalf("unexpected legacy RoleProgress bar %q in redesigned usage card", info.Name)
		}
	}
}

func TestQuotaChipWithOnlyBalance(t *testing.T) {
	plain := Metric{Label: "Speed", Value: "45"}
	balance := Metric{Label: "Example", Value: "0", Rows: []Row{{Label: "Credits", Value: "0"}, {Label: "Reserved", Value: "4"}}}
	second := Metric{Label: "Second", Primary: true, Value: "32", Rows: []Row{{Label: "Credits", Value: "32"}}}
	metrics := collectQuotaMetrics([]Metric{plain, balance, second})
	if len(metrics) != 2 {
		t.Fatal("expected only provider figures with details")
	}
	if chip, ok := pickPrimaryQuotaChip(metrics); !ok || chip.balance != "32" {
		t.Fatalf("expected primary account balance, got %+v", chip)
	}
	metrics = append(metrics, Metric{Label: "Window", Rows: []Row{{Meter: true, Progress: 72, Label: "7d"}}})
	if chip, ok := pickPrimaryQuotaChip(metrics); !ok || chip.balance != "" || chip.Percent != 72 {
		t.Fatalf("meter lost priority %+v", chip)
	}
	state := &ContextMeterState{Metrics: func(*ui.Context) MetricSet { return MetricSet{Lead: []Metric{balance}} }}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Align(style.End), style.Padding(24)).Children(func() { ContextMeter(c, state, &ContextStats{Model: "fixture"}) })
	}, 720, 480, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Example 0"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	for range 4 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Credits") || !tt.HasText("Reserved") || tt.HasText("0%") {
		t.Fatalf("unexpected balance card %q", tt.Texts())
	}
}
