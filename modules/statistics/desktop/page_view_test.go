package statisticsdesktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDemoUsagePageRenderFiltersBreakdownAndLocaleReset(t *testing.T) {
	clock := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return clock }
	demoDataEN := preview.Demo("en", "local")
	ledgerEN := preview.DemoUsage(demoDataEN, "en", nowFn)
	demoDataZH := preview.Demo("zh-CN", "local")
	ledgerZH := preview.DemoUsage(demoDataZH, "zh-CN", nowFn)

	cat := i18n.New(Locales)
	activeLedger := ui.NewSignal(ledgerEN)
	var activeCtrl *demoUsageController

	renderView := func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Dynamic(func() {
			ctrl := demoControllerFor(c, activeLedger.Get(), nowFn)
			activeCtrl = ctrl
			ctrl.renderer.render(c, ctrl)
		})
	}

	tester := uitest.New(renderView, 1280, 900, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	tester.Frame()
	tester.Frame()

	// Core cards render with DemoUsage data without touching any Node.
	for _, want := range []string{"30 days", "Usage trend", "Activity heatmap", "Breakdown", "Overview", "Request details"} {
		if !tester.HasText(want) {
			t.Fatalf("expected %q in rendered Usage page", want)
		}
	}
	if activeCtrl == nil || activeCtrl.state.rangeKey != "30d" {
		t.Fatalf("expected default 30d range, got %+v", activeCtrl)
	}

	// The activity calendar stays independent of the report range.
	activeCtrl.SelectFilter("range", "7d")
	tester.Frame()
	if !tester.HasText("Activity heatmap") {
		t.Fatal("Activity heatmap must remain visible for 7d range")
	}

	// Changing range again keeps the same annual calendar.
	activeCtrl.SelectFilter("range", "90d")
	tester.Frame()
	if !tester.HasText("Activity heatmap") {
		t.Fatal("Activity heatmap must be visible for 90d range")
	}

	// Switch breakdown to Project and verify rendering cleanly.
	summary, trend := activeCtrl.renderer.summaryCache.data, activeCtrl.renderer.trendCache.data
	activeCtrl.SelectBreakdown("project")
	tester.Frame()
	if summary == nil || trend == nil || activeCtrl.renderer.summaryCache.data != summary || activeCtrl.renderer.trendCache.data != trend {
		t.Fatal("grouping change replaced the unchanged summary or trend")
	}
	if activeCtrl.state.breakdown != "project" {
		t.Fatalf("expected project breakdown, got %q", activeCtrl.state.breakdown)
	}

	// Locale / Demo toggle resets filters back to default 30d + model breakdown cleanly.
	activeLedger.Set(ledgerZH)
	tester.SetLocale("zh-CN")
	tester.Frame()
	if activeCtrl.state.rangeKey != "30d" || activeCtrl.state.breakdown != "model" {
		t.Fatalf("expected Demo/locale change to reset state to 30d/model, got range=%q breakdown=%q",
			activeCtrl.state.rangeKey, activeCtrl.state.breakdown)
	}
	if !tester.HasText("用量趋势") || !tester.HasText("活跃热力图") {
		t.Fatal("expected Simplified Chinese labels after locale switch")
	}
}

func TestUsagePageNarrowViewportRendersCleanly(t *testing.T) {
	clock := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return clock }
	ledger := preview.DemoUsage(preview.Demo("en", "local"), "en", nowFn)
	cat := i18n.New(Locales)

	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ctrl := demoControllerFor(c, ledger, nowFn)
		ctrl.renderer.render(c, ctrl)
	}, 780, 900, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	tester.Frame()
	tester.Frame()

	for _, want := range []string{"Cache hit rate", "Requests", "Total tokens", "Estimated cost (USD)"} {
		if !tester.HasText(want) {
			t.Fatalf("narrow layout missing KPI %q", want)
		}
	}
}

func TestUsagePageResponsiveSignalBindings(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC) }
	ctrl := &demoUsageController{}
	ctrl.reset(preview.DemoUsage(preview.Demo("en", "local"), "en", now), "en", now)
	r := ctrl.renderer
	ctrl.changed = r.publish
	cat := i18n.New(Locales)
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, cat)
		r.render(c, ctrl)
	}, 780, 900, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	defer func() {
		for kind, sites := range map[string][]string{
			"untracked read": tester.Untracked(), "owned write": tester.OwnedWrites(),
			"store write": tester.StoreWrites(), "static effect": tester.StaticEffects(),
		} {
			if len(sites) > 0 {
				t.Errorf("%s (%d), first at %s", kind, len(sites), sites[0])
			}
		}
	}()
	frame := func() { tester.Frame(); tester.Frame() }
	frame()
	tr := testT(t, "en")
	checkLayout := func(wide bool) {
		t.Helper()
		trend, trendOK := tester.Find(tr("usage_trend"))
		cost, costOK := tester.Find(tr("usage_plot_composition"))
		if !trendOK || !costOK || (cost.X > trend.X+400) != wide {
			t.Fatalf("wide=%t: unexpected chart headers: trend=%+v cost=%+v", wide, trend, cost)
		}
	}
	checkLayout(false)
	ctrl.errorKey = "usage_read_failed"
	r.publish()
	frame()
	if ctrl.PendingErrorKey() != "" || !tester.HasText(tr("usage_read_failed")) {
		t.Fatal("usage error was not shown and consumed on revision change")
	}
	r.metric.Set(plotTokensMetric)
	ctrl.state.view.partial = true
	r.publish()
	tester.Resize(1280, 900)
	frame()
	checkLayout(true)
	if !tester.HasText(tr("usage_partial_sources")) {
		t.Fatal("missing partial source notice")
	}
	ctrl.state.view.partial = false
	r.publish()
	r.showTab(1)
	frame()
	for _, width := range []float32{780, 420, 1280} {
		tester.Resize(width, 900)
		frame()
		if !tester.HasText(tr("usage_unpriced")) || !tester.HasText(tr("usage_detail_tokens")) {
			t.Fatalf("request controls missing at width %v", width)
		}
	}
	r.showTab(0)
	frame()
	checkLayout(true)
	if r.metric.Peek() != plotTokensMetric || tester.HasText(tr("usage_partial_sources")) {
		t.Fatal("returning to overview reset the metric or retained a stale notice")
	}
}

func TestBreakdownFoldingAndProjectionReuse(t *testing.T) {
	clock := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
	var node protocol.NodeID
	node[0] = 1
	prov := protocol.ProviderID(uuid.New())

	groups := make([]scopedUsageGroup, 8)
	for i := 0; i < 8; i++ {
		groups[i] = scopedUsageGroup{
			Node: nodeHex(node),
			Group: protocol.UsageGroup{
				Key: protocol.UsageKey{
					Kind: "model",
					Data: protocol.UsageKeyModelPayload{Provider: prov, Model: fmt.Sprintf("model-%02d", i+1)},
				},
				Metrics: protocol.UsageMetrics{
					Responses: 1,
					Tokens:    &protocol.ConversationUsage{Input: uint64((10 - i) * 100), Output: 50},
				},
			},
		}
	}

	st := newUsagePageState(node, func() time.Time { return clock })
	st.rangeKey = "7d"
	gen := st.nextGeneration()
	st.accept(usageViewState{
		connected: true,
		report: &usageData{
			node:   nodeHex(node),
			query:  st.query,
			totals: protocol.UsageMetrics{Responses: 8, Tokens: &protocol.ConversationUsage{Input: 5200, Output: 400}},
			groups: groups,
		},
	}, gen)

	host := &stubHost{st: st, invRev: 1}
	renderer := newUsagePageRenderer()
	cat := i18n.New(Locales)

	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, cat)
		renderer.render(c, host)
	}, 1100, 900, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	defer uitest.CheckSignals(t, tester)
	tester.Frame()

	// Folded at 6 rows: model-01..model-06 visible, model-07 hidden, "Show all" visible.
	if !tester.HasText("model-01") || !tester.HasText("model-06") || tester.HasText("model-07") || !tester.HasText("Show all") {
		t.Fatal("expected breakdown to fold at 6 rows with Show all button")
	}

	// Render a second unchanged frame and verify cached projection slices are reused.
	firstSlicePtr := &renderer.breakCache.rows[0]
	tester.Frame()
	if &renderer.breakCache.rows[0] != firstSlicePtr {
		t.Fatal("unchanged frame recomputed breakdown projection instead of reusing cache")
	}

	// Expand via Show all click -> model-07 and model-08 appear, button flips to Show less.
	if err := tester.Click("Show all"); err != nil {
		t.Fatalf("click Show all: %v", err)
	}
	tester.Frame()
	if !tester.HasText("model-07") || !tester.HasText("model-08") || !tester.HasText("Show less") {
		t.Fatal("expected Show all to reveal remaining breakdown rows and switch to Show less")
	}
	tbl := &renderer.breakdownTbl
	hiddenID := renderer.breakCache.rows[7].id
	tbl.selected.Set(hiddenID)
	tbl.selection.Add(hiddenID)
	st.expanded = false
	renderer.publish()
	tester.Frame()
	if tester.HasText("model-08") || tbl.selection.PeekHas(hiddenID) || tbl.selected.Peek() == hiddenID {
		t.Fatal("collapsed table retained a hidden row")
	}
	id := renderer.breakCache.rows[0].id
	for _, tc := range []struct {
		name   string
		change func()
	}{
		{"project", func() { st.project = "another" }},
		{"node", func() { st.node = nodeHex(protocol.NodeID{3}) }},
		{"mode", func() { st.breakdown = "provider" }},
		{"empty", func() { st.view = nil }},
	} {
		st.breakdown = "model"
		renderer.publish()
		tester.Frame()
		tbl.selected.Set(id)
		tbl.selection.Add(id)
		tc.change()
		renderer.publish()
		tester.Frame()
		if tbl.selected.Peek() != "" || tbl.selection.PeekLen() != 0 {
			t.Fatalf("%s change retained a selection from the previous report", tc.name)
		}
	}
}

func TestUsagePageHidesProjectControlsWhenProjectsDisabled(t *testing.T) {
	clock := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return clock }
	ledger := preview.DemoUsage(preview.Demo("en", "local"), "en", nowFn)
	cat := i18n.New(Locales)

	for _, tc := range []struct {
		name            string
		projectsEnabled bool
	}{
		{name: "projects_disabled", projectsEnabled: false},
		{name: "projects_enabled", projectsEnabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tester := uitest.New(func(c *ui.Context) {
				i18n.Bind(c, cat)
				ctrl := demoControllerFor(c, ledger, nowFn)
				ctrl.projectsDisabled = !tc.projectsEnabled
				ctrl.renderer.render(c, ctrl)
			}, 1280, 900, 1, "en", uitest.Quiet)
			t.Cleanup(tester.Close)
			tester.Frame()
			tester.Frame()

			if got := tester.HasText("All projects"); got != tc.projectsEnabled {
				t.Fatalf("HasText(\"All projects\") = %v, want %v", got, tc.projectsEnabled)
			}
			if got := tester.HasText("Project"); got != tc.projectsEnabled {
				t.Fatalf("HasText(\"Project\") = %v, want %v", got, tc.projectsEnabled)
			}
		})
	}
}
