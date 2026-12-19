package client

import (
	"math"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestUsageSummaryMergesIncompleteTokenResponses(t *testing.T) {
	var sources []usageSource
	for index, metrics := range []protocol.UsageMetrics{
		{Responses: 2, IncompleteTokenResponses: 1, CacheReadResponses: 1, Tokens: &protocol.ConversationUsage{Input: 4, Output: 3}},
		{Responses: 3, IncompleteTokenResponses: 3},
		{Responses: 1, Tokens: &protocol.ConversationUsage{}},
		{Responses: 2, IncompleteTokenResponses: 1, CacheReadResponses: 1, Tokens: &protocol.ConversationUsage{Input: 7, Output: 1}},
	} {
		node := protocol.NodeID{byte(index + 1)}
		report := &protocol.UsageReport{
			Node:   node,
			Totals: metrics,
			Days:   []protocol.UsagePoint{{StartMs: 86400000, Metrics: metrics}},
			Recent: []protocol.UsagePoint{{StartMs: 88200000, Metrics: metrics}},
		}
		sources = append(sources, usageSource{Node: node, Entry: node, View: usageView{Report: report}})
	}
	summary, err := summarizeUsage(sources)
	if err != nil || summary == nil || len(summary.Days) != 1 || len(summary.Recent) != 1 {
		t.Fatalf("unexpected merged usage summary: %+v, %v", summary, err)
	}
	want := protocol.UsageMetrics{Responses: 8, IncompleteTokenResponses: 5, CacheReadResponses: 2, Tokens: &protocol.ConversationUsage{Input: 11, Output: 4}}
	for name, got := range map[string]protocol.UsageMetrics{"totals": summary.Totals, "day": summary.Days[0].Metrics, "recent": summary.Recent[0].Metrics} {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s metrics = %+v, want %+v", name, got, want)
		}
	}
}

func TestUsageSummaryRejectsIncompleteTokenResponseOverflow(t *testing.T) {
	source := func(incomplete uint64) usageSource {
		return usageSource{View: usageView{Report: &protocol.UsageReport{
			Totals: protocol.UsageMetrics{IncompleteTokenResponses: incomplete},
		}}}
	}
	sources := []usageSource{source(math.MaxUint64 - 1), source(1)}
	summary, err := summarizeUsage(sources)
	if err != nil || summary == nil || summary.Totals.IncompleteTokenResponses != math.MaxUint64 {
		t.Fatalf("usage summary at the counter limit = %+v, %v", summary, err)
	}
	summary, err = summarizeUsage(append(sources, source(1)))
	if summary != nil || faultCode(err) != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("overflowed usage summary = %+v, %v", summary, err)
	}
}

func TestUsageSummaryUnpricedTokenCoverage(t *testing.T) {
	source := func(metrics protocol.UsageMetrics) usageSource {
		points := []protocol.UsagePoint{{Metrics: metrics}}
		return usageSource{View: usageView{Report: &protocol.UsageReport{Totals: metrics, Days: points, Recent: points}}}
	}
	known := func(n uint64) usageSource {
		return source(protocol.UsageMetrics{Responses: 1, UnpricedTokens: &n})
	}
	empty := source(protocol.UsageMetrics{})
	legacyPriced := source(protocol.UsageMetrics{Responses: 1, Cost: &protocol.UsageCost{Responses: 1}})
	legacyUnknown := source(protocol.UsageMetrics{Responses: 2, Cost: &protocol.UsageCost{Responses: 1}})
	for _, test := range []struct {
		sources []usageSource
		want    *uint64
	}{
		{[]usageSource{empty, known(7), legacyPriced, known(5)}, new(uint64(12))},
		{[]usageSource{known(0), empty}, new(uint64)},
		{[]usageSource{legacyUnknown, known(3)}, nil},
		{[]usageSource{known(3), legacyUnknown}, nil},
	} {
		summary, err := summarizeUsage(test.sources)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []protocol.UsageMetrics{summary.Totals, summary.Days[0].Metrics, summary.Recent[0].Metrics} {
			if !reflect.DeepEqual(m.UnpricedTokens, test.want) {
				t.Fatalf("unpriced tokens = %v, want %v", m.UnpricedTokens, test.want)
			}
		}
	}
	if _, err := summarizeUsage([]usageSource{known(math.MaxUint64), known(1)}); faultCode(err) != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("unpriced token overflow: %v", err)
	}
}

func TestUsageSummaryMergesThroughputAcrossNodes(t *testing.T) {
	t.Parallel()
	decoded := &protocol.UsageGeneration{ElapsedUs: 100_000, OutputTokens: 150, Responses: 1}
	slow := &protocol.UsageGeneration{ElapsedUs: 10_000_000, OutputTokens: 150, Responses: 1}
	fast := &protocol.UsageGeneration{ElapsedUs: 2_000_000, OutputTokens: 90, Responses: 2}
	var sources []usageSource
	for i, throughput := range []*protocol.UsageGeneration{slow, nil, fast} {
		node := protocol.NodeID{byte(i + 1)}
		metrics := protocol.UsageMetrics{Responses: 4, Generation: decoded, Throughput: throughput}
		points := []protocol.UsagePoint{{StartMs: 0, Metrics: metrics}}
		report := &protocol.UsageReport{Node: node, Totals: metrics, Days: points, Recent: points}
		sources = append(sources, usageSource{Node: node, Entry: node, View: usageView{Report: report}})
	}
	result, err := summarizeUsage(sources)
	if err != nil || result == nil || len(result.Days) != 1 || len(result.Recent) != 1 {
		t.Fatalf("merged reports = %+v, error %v", result, err)
	}
	want := protocol.UsageGeneration{ElapsedUs: 12_000_000, OutputTokens: 240, Responses: 3}
	for _, metrics := range []protocol.UsageMetrics{result.Totals, result.Days[0].Metrics, result.Recent[0].Metrics} {
		if metrics.Responses != 12 || metrics.Throughput == nil || *metrics.Throughput != want {
			t.Fatalf("responses=%d, throughput=%+v, want 12 and %+v", metrics.Responses, metrics.Throughput, want)
		}
	}
}
