package statisticsdesktop

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDistributionCountersAndCostShares(t *testing.T) {
	tr := testT(t, "en")
	group := func(provider byte, model string, metrics protocol.UsageMetrics) scopedUsageGroup {
		return scopedUsageGroup{Group: protocol.UsageGroup{
			Key:     protocol.UsageKey{Kind: "model", Data: protocol.UsageKeyModelPayload{Provider: protocol.ProviderID{provider}, Model: model}},
			Metrics: metrics,
		}}
	}
	groups := []scopedUsageGroup{
		group(1, "a", protocol.UsageMetrics{
			Responses: 2, CacheReadResponses: 2,
			Tokens: &protocol.ConversationUsage{Input: 800, CachedInput: 300, Output: 150, Reasoning: 50},
			Cost:   &protocol.UsageCost{UsdMicros: 250000, Responses: 2},
		}),
		group(1, "b", protocol.UsageMetrics{
			Responses: 1, CacheReadResponses: 1,
			Tokens: &protocol.ConversationUsage{Input: 100, Output: 0},
		}),
		group(2, "c", protocol.UsageMetrics{Responses: 1, Cost: &protocol.UsageCost{UsdMicros: 750000, Responses: 1}}),
		group(3, "d", protocol.UsageMetrics{Responses: 1, Cost: &protocol.UsageCost{Responses: 1}}),
	}
	rows := buildBreakdown(groups, "provider", usageCatalogNames{}, tr)
	if len(rows) != 3 {
		t.Fatalf("provider rows = %d, want 3", len(rows))
	}
	first := rows[0]
	if first.total != 1050 || first.responses != 3 || first.priced != 2 || first.usdMicros != 250000 || !first.hasCostShare || first.costShare != 25 {
		t.Fatalf("provider subtotal or cost share = %+v", first)
	}
	for i, want := range []uint64{600, 300, 150} {
		if got, known := first.distributionTokens(i + 2); !known || got != want {
			t.Errorf("token column %d = (%d, %t), want %d", i, got, known, want)
		}
	}
	if rows[1].costShare != 75 || !rows[2].hasCostShare || rows[2].costShare != 0 || rows[2].priced != 1 {
		t.Fatalf("priced rows with no token metadata = %+v", rows[1:])
	}
	if zero := buildBreakdown(groups[3:], "model", usageCatalogNames{}, tr)[0]; zero.hasCostShare || zero.priced != 1 {
		t.Fatalf("zero-cost denominator should have no share: %+v", zero)
	}
	if unpriced := buildBreakdown(groups[1:2], "model", usageCatalogNames{}, tr)[0]; unpriced.hasCostShare || unpriced.priced != 0 {
		t.Fatalf("missing cost should not become priced zero: %+v", unpriced)
	}

	// A host without cache coverage must not turn all its input into ordinary input.
	groups[1].Group.Metrics.CacheReadResponses = 0
	mixed := buildBreakdown(groups[:2], "provider", usageCatalogNames{}, tr)[0]
	for _, col := range []int{2, 3} {
		if _, known := mixed.distributionTokens(col); known {
			t.Errorf("mixed cache coverage yielded a value in column %d", col)
		}
	}
	if output, ok := mixed.distributionTokens(4); !ok || output != 150 {
		t.Fatalf("missing cache metadata hid output: (%d, %t)", output, ok)
	}
	groups[1].Group.Metrics.CacheReadResponses = 1
	groups[1].Group.Metrics.Tokens.CachedInput = 101
	invalid := buildBreakdown(groups[:2], "provider", usageCatalogNames{}, tr)[0]
	if _, known := invalid.distributionTokens(2); known {
		t.Fatal("provider total concealed a model with cache reads exceeding input")
	}
	groups[1].Group.Metrics.Tokens = nil
	partial := buildBreakdown(groups[:2], "provider", usageCatalogNames{}, tr)[0]
	if partial.reported != 2 || partial.responses != 3 || partial.total != 950 || !partial.missingCache {
		t.Fatalf("partial provider token coverage = %+v", partial)
	}
}

func TestDistributionFilterValues(t *testing.T) {
	tr := testT(t, "en")
	home := protocol.NodeID{1}
	remote := nodeHex(protocol.NodeID{2})
	provider, project := protocol.ProviderID{3}, protocol.ProjectID{4}
	model := protocol.UsageKeyModelPayload{Provider: provider, Model: "local:model:3"}
	for _, tc := range []struct {
		mode, kind string
		data       any
		want       string
	}{
		{"model", "model", &model, model.Model},
		{"provider", "model", model, makeResourceID(remote, provider.String())},
		{"project", "project", &project, makeResourceID(remote, project.String())},
		{"project", "session", protocol.SessionID{5}, ""},
		{"project", "assistant", nil, ""},
		{"project", "connection", nil, ""},
		{"project", "project", protocol.ProjectID{}, ""},
		{"provider", "model", protocol.UsageKeyModelPayload{Model: "legacy"}, ""},
		{"model", "model", protocol.UsageKeyModelPayload{Provider: provider}, ""},
	} {
		st := newUsagePageState(home, nil)
		sg := scopedUsageGroup{Node: remote, Group: protocol.UsageGroup{Key: protocol.UsageKey{Kind: tc.kind, Data: tc.data}}}
		id, ok := groupIdentity(sg, tc.mode, usageCatalogNames{}, tr)
		if !ok || id.filterValue(st, tc.mode) != tc.want {
			t.Errorf("%s/%s drill = %q, want %q", tc.mode, tc.kind, id.filterValue(st, tc.mode), tc.want)
			continue
		}
		if tc.want != "" && (!st.selectFilter(tc.mode, tc.want) || st.selectedValue(tc.mode) != tc.want) {
			t.Errorf("state rejected %s drill %q", tc.mode, tc.want)
		}
		if tc.mode == "provider" && tc.want != "" {
			st.selectFilter("project", makeResourceID(nodeHex(home), project.String()))
			if got := id.filterValue(st, tc.mode); got != "" {
				t.Errorf("cross-node provider drill = %q with a project selected", got)
			}
		}
	}
}
