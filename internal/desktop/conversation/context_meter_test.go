package conversation

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func amount(n uint64) *uint64 { return &n }

func meterStats() *ContextStats {
	speed := 18.8
	return &ContextStats{
		Model: "claude-sonnet-5-5", Tokens: amount(47_200), Limit: 1_000_000, Threshold: 800_000, Reserve: 128_000,
		Steps: []ContextStep{
			{ID: "a", Step: 1, Speed: &speed, FirstTokenUs: amount(120_000), Tokens: amount(20_000), Parts: []ContextPart{{Key: "meter_system", Tokens: amount(5_000), Chart: 4}}},
			{ID: "b", Step: 2, Tokens: amount(47_200), Parts: []ContextPart{{Key: "meter_system", Tokens: amount(6_000), Chart: 4}}},
		},
		Parts:        []ContextPart{{Key: "meter_system", Tokens: amount(11_000), Chart: 4}},
		CurrentInput: amount(45_000), CurrentCached: amount(27_000),
		Turns: amount(2), Cost: "0.14", Input: amount(102_700), Output: amount(222), Cached: amount(51_350),
		ToolCalls: amount(3), Tools: []ContextTool{{Name: "read", Count: 3}},
		Active: amount(14_370_000), Phases: []ContextPhase{{Key: "meter_wait", Micros: 12_190_000, Chart: 2}},
		Speed: &speed, Response: amount(1_740_000), FirstToken: amount(3_810_000), Elapsed: amount(3_150_000),
	}
}

func meterTester(t *testing.T, s *ContextMeterState, d *ContextStats, updates ...*ui.Signal[int]) *ui.Tester {
	t.Helper()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Align(style.End), style.Padding(24)).Children(func() {
			if len(updates) == 0 {
				ContextMeter(c, s, d)
				return
			}
			ui.DynamicOn(updates[0].Get, func(int) { ContextMeter(c, s, d) })
		})
	}, 900, 900, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	return tt
}

func meterSettle(tt *ui.Tester) {
	for range 4 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}
}

func clickMeter(t *testing.T, tt *ui.Tester, d *ContextStats) {
	t.Helper()
	key, _ := d.State()
	name := i18n.In("en", "meter_title") + " · " + i18n.In("en", key)
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	meterSettle(tt)
}

// The meter's state follows the context used against the compaction line,
// or the window where there is none, and reads as unknown without either.
func TestContextMeterState(t *testing.T) {
	for _, c := range []struct {
		tokens, limit, threshold uint64
		compacting               bool
		want                     string
	}{
		{100, 1000, 800, false, "meter_state_plenty"},
		{103_700, 1_000_000, 800_000, false, "meter_state_plenty"},
		{500, 1000, 800, false, "meter_state_filling"},
		{700, 1000, 800, false, "meter_state_near"},
		{700, 1000, 0, false, "meter_state_filling"},
		{100, 0, 0, false, "meter_state_unknown"},
		{100, 1000, 800, true, "meter_compacting"},
	} {
		d := &ContextStats{Tokens: amount(c.tokens), Limit: c.limit, Threshold: c.threshold, Compacting: c.compacting}
		if got, _ := d.State(); got != c.want {
			t.Errorf("%d of %d (line %d): %s, want %s", c.tokens, c.limit, c.threshold, got, c.want)
		}
	}
}

func TestContextMeterExpands(t *testing.T) {
	s := &ContextMeterState{}
	d := meterStats()
	tt := meterTester(t, s, d)
	clickMeter(t, tt, d)
	texts := tt.Texts()
	if !tt.HasText("4.7%") {
		t.Errorf("the summary lacks the occupancy percentage: %q", texts)
	}
	// The summary: the share used over its bar, the compaction line and the
	// cache, then the pace's four tiles.
	summary := []string{"4.7% used", "47.2k / 1M", "Compacts at 800k", "Last request hit rate 60.0%",
		i18n.In("en", "meter_first_response"), "3.81 s", "TPS", "19/s", i18n.In("en", "composer_turns"), "2", "Session tokens", "102.9k"}
	for _, want := range summary {
		if !slices.Contains(texts, want) {
			t.Errorf("the summary lacks %q: %q", want, texts)
		}
	}
	for _, key := range []string{"meter_session_usage", "meter_details", "meter_session_time", "meter_connection"} {
		if label := i18n.In("en", key); slices.Contains(texts, label) {
			t.Errorf("the summary shows %q from the details", label)
		}
	}
	details, ok := tt.AccessNamed(i18n.In("en", "meter_show_details"))
	if !ok {
		t.Fatalf("no Show details: %q", texts)
	}
	tt.ClickAt(ui.Point{X: details.Bounds.X + details.Bounds.W/2, Y: details.Bounds.Y + details.Bounds.H/2})
	meterSettle(tt)
	if !s.Open || !s.Expanded {
		t.Fatalf("Show details left the popover open %v, expanded %v", s.Open, s.Expanded)
	}
	texts = tt.Texts()
	if slices.Contains(texts, "4.7% used") {
		t.Error("the expanded view still shows the summary")
	}
	for _, key := range []string{"meter_session_usage", "meter_input", "meter_output", "meter_tool_calls", "meter_session_time", "meter_connection"} {
		if !slices.Contains(texts, i18n.In("en", key)) {
			t.Errorf("the details lack %q: %q", i18n.In("en", key), texts)
		}
	}
	for _, key := range []string{"meter_title", "meter_cache_hit"} {
		label := i18n.In("en", key)
		if bar, ok := tt.AccessByRole(ui.RoleGroup, label); !ok || bar.Offscreen || bar.Bounds.W <= 0 || bar.Bounds.H <= 0 {
			t.Errorf("the details lack the %q bar: %+v", label, bar)
		}
	}
	for _, want := range []string{"claude-sonnet-5-5", "47.2k", "/ 1M", "4.7%", "Until compaction 752.8k", "Output reserve 128k",
		"2 turns · ≈ $0.14", "102.7k", "222", "102.9k", "50.0%", "51350", "60.0%", "1.74 s", "3.81 s", "14.37 s", "12.19 s", "TPS 18.8 tok/s"} {
		if !slices.Contains(texts, want) {
			t.Errorf("the details lack %q: %q", want, texts)
		}
	}
	less, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "meter_hide_details"))
	if !ok {
		t.Fatalf("no Show less: %q", texts)
	}
	tt.ClickAt(ui.Point{X: less.Bounds.X + less.Bounds.W/2, Y: less.Bounds.Y + less.Bounds.H/2})
	meterSettle(tt)
	if s.Expanded {
		t.Error("Show less kept the details")
	}
	if !tt.HasText("4.7% used") {
		t.Errorf("Show less did not bring the summary back: %q", tt.Texts())
	}
}

func TestContextMeterWindowEstimates(t *testing.T) {
	for _, tc := range []struct {
		name         string
		stats        ContextStats
		share, count string
	}{
		{"missing usage", ContextStats{Limit: 1000}, i18n.In("en", "meter_state_unknown"), "— / 1k"},
		{"missing limit", ContextStats{Tokens: amount(300)}, i18n.In("en", "meter_state_unknown"), "300 / —"},
		{"estimate", ContextStats{Tokens: amount(300), Estimated: true, Limit: 1000}, "30% used", "≈ 300 / 1k"},
		{"over limit", ContextStats{Tokens: amount(1100), Limit: 1000}, "110% used", "1.1k / 1k"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt := meterTester(t, &ContextMeterState{}, &tc.stats)
			clickMeter(t, tt, &tc.stats)
			for _, want := range []string{tc.share, tc.count} {
				if !tt.HasText(want) {
					t.Errorf("the summary lacks %q: %q", want, tt.Texts())
				}
			}
		})
	}
}

func TestCacheHitLabelBoundaries(t *testing.T) {
	for rate, want := range map[float64]string{
		0: "0.0%", 0.01: "<0.1%", 81: "81.0%", 99.5: "99.5%",
		99.84: "99.8%", 99.95: ">99.9%", 99.999: ">99.9%", 100: "100.0%",
	} {
		if got := CacheHitLabel(rate); got != want {
			t.Errorf("rate %g: got %q, want %q", rate, got, want)
		}
	}
}

func TestContextMeterUsageScopes(t *testing.T) {
	d := meterStats()
	d.Threshold, d.CurrentInput, d.CurrentCached = 272_000, amount(10_000), amount(9_999)
	group := meterStats()
	group.RunCount, group.Input, group.Output, group.Cached = 2, amount(30_000), amount(2_000), amount(12_000)
	group.CurrentInput, group.CurrentCached = amount(10_000), amount(6_000)
	root := &ContextStats{Peers: []ContextMeterPeer{
		{ID: "primary", Name: "Primary", Primary: true, Stats: d},
		{ID: "review", Name: "Reviewer", RunCount: 2, Stats: group},
	}}
	s := &ContextMeterState{Open: true, Metrics: func(c *ui.Context) MetricSet {
		return MetricSet{Groups: [][]Metric{{
			{ID: "total", Label: i18n.T(c, "meter_total_with_bots"), Value: "443.0M"},
			{ID: "cache", Label: i18n.T(c, "meter_session_cache"), Value: "81.0%"},
		}}}
	}}
	tt := meterTester(t, s, root)
	tt.SetLocale("zh-CN")
	meterSettle(tt)
	check := func(labels ...string) {
		t.Helper()
		for _, label := range append(labels, "总 Token（含子代理）", "443.0M", "会话缓存率", "81.0%") {
			if !tt.HasText(label) {
				t.Fatalf("missing %q: %q", label, tt.Texts())
			}
		}
	}
	check("达到 272k 时自动压缩", "本次缓存命中 >99.9%", "本会话 Token", "102.9k")
	if err := tt.Click("Reviewer"); err != nil {
		t.Fatal(err)
	}
	meterSettle(tt)
	check("本次缓存命中 60.0%", "本代理 Token", "32k")
	if tt.HasText("本会话 Token") || tt.HasText("本次缓存命中 >99.9%") {
		t.Fatalf("grouped runs retained the primary session's labels: %q", tt.Texts())
	}
	if err := tt.Click("显示详情"); err != nil {
		t.Fatal(err)
	}
	meterSettle(tt)
	if !tt.HasText("代理用量") || !tt.HasText("40.0%") || tt.HasText("会话用量") || tt.HasText("会话缓存率") {
		t.Fatalf("wrong scope for grouped usage details: %q", tt.Texts())
	}
}

func TestContextMeterCacheMeasurements(t *testing.T) {
	for _, tc := range []struct {
		name          string
		input, cached *uint64
		want          string
	}{
		{"missing usage", nil, nil, ""},
		{"missing cache read", amount(1000), nil, ""},
		{"missing input", nil, amount(500), ""},
		{"zero cache read", amount(1000), amount(0), "Last request hit rate 0.0%"},
		{"zero input", amount(0), amount(0), ""},
		{"cache exceeds input", amount(1000), amount(1500), ""},
		{"read", amount(1000), amount(250), "Last request hit rate 25.0%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &ContextStats{CurrentInput: tc.input, CurrentCached: tc.cached, Input: amount(2000)}
			tt := meterTester(t, &ContextMeterState{}, d)
			clickMeter(t, tt, d)
			// The hit rate is the request's, shown only where it is known.
			shown := slices.ContainsFunc(tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "Last request hit rate") })
			if tc.want == "" && shown || tc.want != "" && !tt.HasText(tc.want) {
				t.Errorf("want cache note %q: %q", tc.want, tt.Texts())
			}
		})
	}
}

func TestContextMeterSessionCache(t *testing.T) {
	for _, tc := range []struct {
		name               string
		input, cached      *uint64
		partial            bool
		rate, hits, misses string
		total              string
	}{
		{"weighted", amount(150), amount(60), false, "40.0%", "60", "90", "172"},
		{"no reads", amount(150), amount(0), false, "0.0%", "0", "150", "172"},
		{"all cached", amount(150), amount(150), false, "100.0%", "150", "0", "172"},
		{"zero denominator", amount(0), amount(0), false, "—", "0", "0", "22"},
		{"unreported", amount(150), nil, false, "—", "—", "—", "172"},
		{"impossible", amount(150), amount(151), false, "—", "—", "—", "172"},
		{"incomplete", amount(150), amount(60), true, "—", "—", "—", "≥ 172"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := 60.0
			d := &ContextStats{
				Input: tc.input, Cached: tc.cached, Output: amount(22), Reasoning: amount(20), PartialTokens: tc.partial,
				CurrentInput: amount(50), CurrentCached: amount(0), PreviousCacheRate: &previous,
			}
			updates := ui.NewSignal(0)
			tt := meterTester(t, &ContextMeterState{Open: true, Expanded: true}, d, updates)
			meterSettle(tt)
			texts := "\n" + strings.Join(tt.Texts(), "\n") + "\n"
			for label, value := range map[string]string{
				"Session cache hit rate": tc.rate, "Cache hit": tc.hits, "Input − Cache read": tc.misses,
				"Last model call": "60.0% → 0.0%", "Tokens": tc.total,
			} {
				if !strings.Contains(texts, "\n"+label+"\n"+value+"\n") {
					t.Errorf("missing %q = %q in %q", label, value, texts)
				}
			}
			if _, ok := tt.AccessByRole(ui.RoleGroup, i18n.In("en", "meter_cache_hit")); ok != (tc.rate != "—") {
				t.Errorf("cache bar present = %v, rate %s", ok, tc.rate)
			}
			d.CurrentCached = nil
			updates.Set(1)
			meterSettle(tt)
			if tt.HasText(i18n.In("en", "meter_basis_observed")) || tt.HasText("60.0% → 0.0%") {
				t.Errorf("missing latest measurement kept stale request data: %q", tt.Texts())
			}
		})
	}
}

// Context meter uses click-to-toggle consistently with the other telemetry chips.
func TestContextMeterClickToggle(t *testing.T) {
	s := &ContextMeterState{}
	tt := meterTester(t, s, meterStats())
	name := i18n.In("en", "meter_title") + " · " + i18n.In("en", "meter_state_plenty")
	meter, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("no meter %q: %q", name, tt.Texts())
	}
	tt.MoveTo(ui.Point{X: meter.Bounds.X + meter.Bounds.W/2, Y: meter.Bounds.Y + meter.Bounds.H/2})
	meterSettle(tt)
	if s.Open {
		t.Fatal("hovering should not auto-open the click-triggered summary")
	}
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	meterSettle(tt)
	if !s.Open || !tt.HasText("4.7% used") {
		t.Fatalf("clicking the meter left the summary closed: %q", tt.Texts())
	}
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	meterSettle(tt)
	if s.Open {
		t.Error("clicking the meter again kept it open")
	}
}

// A step of the history chooses the details' categories; again, the whole.
func TestContextMeterStep(t *testing.T) {
	s := &ContextMeterState{Open: true, Expanded: true}
	d := meterStats()
	d.Steps[0].Model = "gpt-6.2-astra"
	updates := ui.NewSignal(0)
	tt := meterTester(t, s, d, updates)
	meterSettle(tt)
	stepBar := func() ui.Rect {
		t.Helper()
		step := "Step 1  20k  " + d.Steps[0].Model + "  TPS 18.8  TTFT 120.0 ms"
		bar, ok := tt.AccessNamed(step)
		if !ok {
			t.Fatalf("no step bar %q: %q", step, tt.Texts())
		}
		return bar.Bounds
	}
	bar := stepBar()
	tt.ClickAt(ui.Point{X: bar.X + bar.W/2, Y: bar.Y + bar.H - 1})
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	meterSettle(tt)
	if s.Selected != "a" {
		t.Fatalf("the step chosen is %q, want a", s.Selected)
	}
	textBounds := func(text string) ui.Rect {
		t.Helper()
		bounds, ok := tt.Find(text)
		if !ok || bounds.W <= 0 || bounds.H <= 0 {
			t.Fatalf("missing selected step field %q: %q", text, tt.Texts())
		}
		return bounds
	}
	for _, model := range []string{d.Steps[0].Model, strings.Repeat("provider-long-model-", 8)} {
		d.Steps[0].Model = model
		updates.Set(updates.Peek() + 1)
		meterSettle(tt)
		title, tokens, modelText := textBounds("Step 1"), textBounds("20k"), textBounds(model)
		tps, ttft := textBounds("TPS 18.8"), textBounds("TTFT 120.0 ms")
		bar = stepBar()
		if title.Y < bar.Y+bar.H || tokens.Y != title.Y || modelText.Y != title.Y || tokens.X < title.X+title.W || modelText.X < tokens.X+tokens.W {
			t.Errorf("identity fields are not ordered on one line below the bar: bar %v, title %v, tokens %v, model %v", bar, title, tokens, modelText)
		}
		if tps.Y < title.Y+title.H || ttft.Y != tps.Y || ttft.X < tps.X+tps.W {
			t.Errorf("TPS and TTFT do not share a second line: title %v, TPS %v, TTFT %v", title, tps, ttft)
		}
		window, ok := tt.AccessByRole(ui.RoleGroup, i18n.In("en", "meter_title"))
		if !ok || modelText.X+modelText.W > window.Bounds.X+window.Bounds.W+1 {
			t.Errorf("model extends beyond the context meter: model %v, context bar %v", modelText, window.Bounds)
		}
	}
	tt.ClickAt(ui.Point{X: bar.X + bar.W/2, Y: bar.Y + bar.H - 1})
	meterSettle(tt)
	if s.Selected != "" {
		t.Errorf("a second click kept step %q", s.Selected)
	}
}

// Resting on a step shows its fields a line each, in order; those not
// measured are left out rather than shown empty.
func TestContextMeterStepTip(t *testing.T) {
	d := meterStats()
	d.Steps[0].Model = "gpt-6.2-astra"
	s := &ContextMeterState{Open: true, Expanded: true}
	tt := meterTester(t, s, d)
	meterSettle(tt)
	// Texts also holds the bars' accessible names, each step's fields on one
	// line, so the tip is what resting adds to the texts shown before.
	before := tt.Texts()
	added := func() []string {
		rest := map[string]int{}
		for _, text := range before {
			rest[text]++
		}
		var out []string
		for _, text := range tt.Texts() {
			if rest[text] > 0 {
				rest[text]--
				continue
			}
			out = append(out, text)
		}
		slices.Sort(out)
		return out
	}
	rest := func(label string) ui.AccessInfo {
		t.Helper()
		bar, ok := tt.AccessNamed(label)
		if !ok {
			t.Fatalf("no step bar %q: %q", label, tt.Texts())
		}
		tt.MoveTo(ui.Point{X: bar.Bounds.X + bar.Bounds.W/2, Y: bar.Bounds.Y + bar.Bounds.H - 1})
		tt.Advance(time.Second)
		tt.Frame()
		return bar
	}
	full := "Step 1  20k  gpt-6.2-astra  TPS 18.8  TTFT 120.0 ms"
	bar := rest(full)
	if want := "Step 1\nTokens 20k\nModel gpt-6.2-astra\nTPS 18.8\nTTFT 120.0 ms"; bar.Description != want {
		t.Errorf("step description %q, want %q", bar.Description, want)
	}
	want := []string{"Step 1", "Tokens", "20k", "Model", "gpt-6.2-astra", "TPS", "18.8", "TTFT", "120.0 ms"}
	if got := added(); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		t.Fatalf("resting on step 1 added %q, want each field apart: %q", got, want)
	}
	// Each field is a row below the one before, its label beside its value.
	above := float32(-1)
	texts := tt.Texts()
	for _, row := range [][2]string{{"Step 1", ""}, {"Tokens", "20k"}, {"Model", "gpt-6.2-astra"}, {"TPS", "18.8"}, {"", "120.0 ms"}} {
		text := row[1]
		if text == "" {
			text = row[0]
		}
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("the tip lacks %q: %q", text, tt.Texts())
		}
		if r.Y <= above {
			t.Errorf("%q is not on a line below the previous field", text)
		}
		above = r.Y
		if row[0] != "" && row[1] != "" {
			i := slices.Index(texts, row[1])
			if i <= 0 || texts[i-1] != row[0] {
				t.Errorf("value %q does not follow its label %q in %q", row[1], row[0], texts)
			}
			if meterTextCount(texts, row[0]) == 1 {
				if b, _ := tt.Find(row[0]); b.Y != r.Y || b.X >= r.X {
					t.Errorf("value %q at %v is not beside its label %q at %v", row[1], r, row[0], b)
				}
			}
		}
	}
	sparse := rest("Step 2  47.2k  TPS —  TTFT —")
	if want := "Step 2\nTokens 47.2k"; sparse.Description != want {
		t.Errorf("sparse step description %q, want %q", sparse.Description, want)
	}
	if got, want := added(), []string{"47.2k", "Step 2", "Tokens"}; !slices.Equal(got, want) {
		t.Errorf("resting on step 2 added %q, want only its measured fields %q", got, want)
	}
	tt.ClickAt(ui.Point{X: bar.Bounds.X + bar.Bounds.W/2, Y: bar.Bounds.Y + bar.Bounds.H - 1})
	meterSettle(tt)
	if s.Selected != "a" {
		t.Errorf("a click under the tip chose step %q, want a", s.Selected)
	}
}

func TestContextMeterConnectionPath(t *testing.T) {
	for _, tc := range []struct {
		name              string
		response, waiting *uint64
		visible           bool
	}{
		{"zero duration", amount(0), amount(5_960_000), true},
		{"missing paired response", nil, amount(5_960_000), false},
		{"missing waiting duration", amount(0), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := meterStats()
			d.PairedResponse, d.WaitingAfterResponse = tc.response, tc.waiting
			tt := meterTester(t, &ContextMeterState{Open: true, Expanded: true}, d)
			meterSettle(tt)
			texts := tt.Texts()
			for _, label := range []string{i18n.In("en", "meter_execution_node"), i18n.In("en", "meter_first_output"), "0.0 ms", "5.96 s"} {
				if slices.Contains(texts, label) != tc.visible {
					t.Errorf("%q visibility differs from %t: %q", label, tc.visible, texts)
				}
			}
		})
	}
}

func TestSimpleContextMeterShowsCoreUsageWithoutDetailsToggle(t *testing.T) {
	d := meterStats()
	d.Cost = "$0.08"
	s := &ContextMeterState{
		Simple: true,
		Open:   true,
		Metrics: func(*ui.Context) MetricSet {
			return MetricSet{
				Lead: []Metric{{
					Label: "OpenAI",
					Rows: []Row{
						{Label: "5h window", Value: "80%", Meter: true, Progress: 80},
					},
				}},
			}
		},
	}
	tt := meterTester(t, s, d)
	meterSettle(tt)
	for _, want := range []string{
		"$0.08", "50.0%", "51350", "60.0%",
		i18n.In("en", "composer_tokens"),
		i18n.In("en", "meter_cost"),
		i18n.In("en", "meter_speed"),
		i18n.In("en", "meter_first_output"),
		i18n.In("en", "composer_turns"),
		"OpenAI",
		"5h window",
	} {
		if !tt.HasText(want) {
			t.Fatalf("simple context meter popover missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText(i18n.In("en", "meter_details")) {
		t.Fatalf("simple context meter must not show details toggle: %v", tt.Texts())
	}
}

func meterTextCount(texts []string, label string) int {
	n := 0
	for _, text := range texts {
		if text == label {
			n++
		}
	}
	return n
}

func TestContextMeterSwitchesAndDismissesChips(t *testing.T) {
	s, d := &ContextMeterState{}, meterStats()
	tt := meterTester(t, s, d)
	clickMeter(t, tt, d)
	for _, chip := range []struct{ label, id string }{
		{"TPS 19 " + i18n.In("en", "meter_speed_unit"), popoverTPS},
		{"2 " + i18n.In("en", "composer_turns"), popoverTurns},
	} {
		if err := tt.Click(chip.label); err != nil {
			t.Fatal(err)
		}
		meterSettle(tt)
		panels := 0
		for _, item := range tt.AccessAll() {
			if item.Role == ui.RolePopup {
				panels++
			}
		}
		if panels != 1 || s.Open || s.ActivePopover != chip.id || tt.HasText("4.7% used") {
			t.Fatalf("switch to %s: panels=%d active=%q texts=%q", chip.label, panels, s.ActivePopover, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	meterSettle(tt)
	if s.ActivePopover != "" || s.Open {
		t.Fatalf("dismissed active chip: %q", s.ActivePopover)
	}
}

func TestMeterRetainsPopupOnUnrelatedStatistics(t *testing.T) {
	for _, id := range []string{popoverContext, "details", popoverTPS, popoverTurns} {
		t.Run(id, func(t *testing.T) {
			stats := ui.NewSignal(meterStats())
			s := &ContextMeterState{ActivePopover: id, Open: id == popoverContext || id == "details", Expanded: id == "details"}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(style.Size(style.Fill), style.Justify(style.End), style.Align(style.End), style.Padding(24)).Children(func() {
					BindContextMeter(c, s, stats.Get)
				})
			}, 900, 900, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			meterSettle(tt)
			for _, change := range []string{"same", "unrelated", "speed"} {
				before := len(tt.Remakes())
				d := meterStats()
				if change != "same" {
					d.AvgTurns = new(99.0)
					if id == popoverTurns {
						d.AvgTurns = nil
						d.Model = "unrelated"
					}
				}
				if change == "speed" {
					d.Speed = new(71.0)
				}
				stats.Set(d)
				tt.Frame()
				for _, rec := range tt.Remakes()[before:] {
					if rec.Remade() && strings.Contains(rec.At, "/conversation/context_meter") && (change != "speed" || id != popoverTPS) {
						t.Errorf("%s replaced popup: %+v", change, rec)
					}
				}
			}
			if id == popoverContext && !tt.HasText("71/s") {
				t.Fatalf("stale speed: %q", tt.Texts())
			}
		})
	}
}
