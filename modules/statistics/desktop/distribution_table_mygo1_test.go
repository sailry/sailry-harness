//go:build mygo1

package statisticsdesktop

import (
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
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { r.renderBreakdown(c, host, st, data, tr) })
	}, 1040, 400, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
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
	if err := tester.Click("demo-model"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if field != "model" || value != "demo-model" {
		t.Fatalf("drill = (%q, %q)", field, value)
	}
}
