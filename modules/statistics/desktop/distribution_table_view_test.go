package statisticsdesktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type distributionHost struct{ *stubHost }

func (distributionHost) ProjectsEnabled() bool { return false }

func TestDistributionTableAndModelDrill(t *testing.T) {
	tr := testT(t, "en")
	st := newUsagePageState(protocol.NodeID{1}, nil)
	host := distributionHost{&stubHost{st: st}}
	r := newUsagePageRenderer()
	var field, value string
	r.openGroup = func(f, v string) { field, value = f, v }
	data := &usageData{query: st.query, groups: []scopedUsageGroup{{
		Node: st.node,
		Group: protocol.UsageGroup{
			Key: protocol.UsageKey{Kind: "model", Data: protocol.UsageKeyModelPayload{Provider: protocol.ProviderID{2}, Model: "demo-model"}},
			Metrics: protocol.UsageMetrics{Responses: 3, CacheReadResponses: 3,
				Tokens: &protocol.ConversationUsage{Input: 500, CachedInput: 120, Output: 90, Reasoning: 40},
				Cost:   &protocol.UsageCost{Responses: 2, UsdMicros: 272_039_100},
			},
		},
	}}}
	cat := i18n.New(Locales)
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Dynamic(func() { r.renderBreakdown(c, host, st, func() *usageData { return data }, tr) })
		})
	}, 1040, 400, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	defer uitest.CheckSignals(t, tester)
	tester.Frame()
	if cols := distributionColumns(tr("usage_column_model"), tr); len(cols) != 7 {
		t.Fatalf("got %d columns, want seven", len(cols))
	}
	for _, label := range []string{tr("usage_column_provider"), "demo-model", "380", "120", "90", "2/3", "$272.04"} {
		if !tester.HasText(label) {
			t.Errorf("missing table text %q", label)
		}
	}
	if tester.HasText(tr("usage_column_project")) || tester.HasText(tr("usage_column_tokens")) {
		t.Fatal("table exposed disabled project or combined tokens")
	}
	// A fresh report can change just one quantity. Keep the selection
	// owner and the model action live while replacing the affected cell.
	selected := r.breakdownTbl.selected
	modelID := r.breakCache.rows[0].id
	selected.Set(modelID)
	r.breakdownTbl.selection.Add(modelID)
	tester.Frame()
	for i := range 5 {
		next := *data
		next.groups = []scopedUsageGroup{data.groups[0]}
		tokens := *next.groups[0].Group.Metrics.Tokens
		tokens.Output++
		next.groups[0].Group.Metrics.Tokens = &tokens
		data = &next
		st.nextGeneration()
		before := len(tester.Remakes())
		r.publish()
		tester.Frame()
		if r.breakdownTbl.selected != selected || selected.Peek() != modelID || !r.breakdownTbl.selection.PeekHas(modelID) || !tester.HasText(formatGrouped(uint64(91+i))) || tester.HasText(formatGrouped(uint64(90+i))) {
			t.Fatalf("report %d lost selection or showed stale output: %v", i, tester.Texts())
		}
		for _, rec := range tester.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "distribution_table_view_test.go:") {
				t.Fatalf("metric change rebuilt the table: %+v", rec)
			}
		}
	}
	// A newly dominant model moves the selected model to a different
	// row. Keep selection by ID and resolve the drill from that row.
	other := data.groups[0]
	other.Group.Key.Data = protocol.UsageKeyModelPayload{Provider: protocol.ProviderID{2}, Model: "other-model"}
	other.Group.Metrics.Tokens = &protocol.ConversationUsage{Input: 5000, Output: 200}
	selectedGroup := data.groups[0]
	show := func(groups ...scopedUsageGroup) {
		next := *data
		next.groups = groups
		data = &next
		st.nextGeneration()
		r.publish()
		tester.Frame()
	}
	show(selectedGroup, other)
	model, found := tester.Find("demo-model")
	second, ok := tester.Find("other-model")
	if !found || !ok || second.Y >= model.Y || selected.Peek() != modelID || !r.breakdownTbl.selection.PeekHas(modelID) {
		t.Fatalf("lost model selection after reorder: %v", tester.Texts())
	}
	if err := tester.Click("demo-model"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if field != "model" || value != "demo-model" {
		t.Fatalf("drill = (%q, %q)", field, value)
	}
	show(other)
	if tester.HasText("demo-model") || selected.Peek() == modelID || r.breakdownTbl.selection.PeekHas(modelID) {
		t.Fatal("removed model retained its row or selection")
	}
}
