package store

import (
	"database/sql"
	"reflect"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestUsageRequestPricingBeforePagination(t *testing.T) {
	t.Parallel()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	provider := protocol.ConversationProvider{ID: session.Config.Provider, Name: "Fixture", Api: protocol.ConversationModelApiResponses,
		Authentication: protocol.AuthenticationApiKey, BillingRateBps: ptr(uint32(0))}
	// Interleave more than a page of each kind, all at one timestamp. A
	// known zero price is distinct from an unavailable catalog entry.
	const count = usageRequestPage + 1
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		if _, err := db.ExecContext(ctx, "INSERT INTO model_catalog(provider,id,body) VALUES('openai','free',?1)", []byte(`{"cost":{"input":2,"output":4}}`)); err != nil {
			return err
		}
		for i := range 2 * count {
			model := "missing"
			if i%2 == 1 {
				model = "free"
			}
			message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Answer"))
			message.Usage = &canonical.Usage{Input: ptr(uint64(10)), Output: ptr(uint64(3)), Reasoning: ptr(uint64(1))}
			record := canonical.NewRecord(turn, "message", &message, now)
			record.Metadata.Execution = &canonical.Execution{Purpose: ptr(canonical.PurposeMain), Source: &canonical.ModelSource{
				ID: provider.ID, Name: provider.Name, API: provider.Api, Authentication: provider.Authentication, Model: model,
			}}
			if _, _, err := AppendCanonicalWithProvider(ctx, db, session.ID, record, &provider); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		query := protocol.DefaultUsageQuery()
		query.StartMs, query.EndMs, query.Dimension = now.UnixMilli(), now.Add(time.Minute).UnixMilli(), protocol.UsageDimensionProvider
		all, err := readAgentUsage(ctx, db, node, query)
		if err != nil {
			return err
		}
		if all.Totals.Responses != 2*count || all.Totals.Cost == nil || all.Totals.Cost.Responses != count || len(all.Groups) != 1 {
			t.Fatalf("unexpected fixture totals: %+v", all.Totals)
		}
		for _, metrics := range []protocol.UsageMetrics{all.Totals, all.Groups[0].Metrics, all.Days[0].Metrics, all.Recent[0].Metrics} {
			if metrics.UnpricedTokens == nil || *metrics.UnpricedTokens != 13*count {
				t.Fatalf("want %d unpriced tokens: %+v", 13*count, metrics)
			}
		}
		for _, pricing := range []string{"unpriced", "priced"} {
			query.Before, query.RequestPricing = nil, pricing
			for _, size := range []int{usageRequestPage, 1} {
				report, err := readAgentUsage(ctx, db, node, query)
				if err != nil {
					return err
				}
				page := report.Requests
				if len(page.Items) != size || page.HasMore != (size == usageRequestPage) {
					t.Fatalf("%s: got %d items, has_more=%v", pricing, len(page.Items), page.HasMore)
				}
				want := all
				want.Query, want.Requests = query, page
				if !reflect.DeepEqual(report, want) {
					t.Fatalf("%s changed aggregates or lost query identity", pricing)
				}
				for _, item := range page.Items {
					if (item.UsdMicros != nil) != (pricing == "priced") || item.UsdMicros != nil && *item.UsdMicros != 0 {
						t.Fatalf("%s returned wrong cost: %+v", pricing, item)
					}
				}
				query.Before = &page.Items[size-1].Position
			}
		}
		query.RequestPricing = "other"
		if _, err := readAgentUsage(ctx, db, node, query); err == nil {
			t.Error("accepted invalid pricing filter")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestUsageUnpricedTokenCoverage(t *testing.T) {
	var metrics protocol.UsageMetrics
	add := func(tokens *protocol.ConversationUsage, cost *protocol.UsageCost) {
		t.Helper()
		if err := addUsageMetrics(&metrics, tokens, nil, cost, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	add(nil, &protocol.UsageCost{Responses: 1})
	if metrics.UnpricedTokens == nil || *metrics.UnpricedTokens != 0 {
		t.Fatal("incomplete priced response should contribute a known zero")
	}
	complete := &protocol.ConversationUsage{Input: 8, Output: 2, CachedInput: 3, Reasoning: 1}
	add(complete, nil)
	previous := cloneAgentStatisticsUsage(metrics)
	add(complete, nil)
	if *previous.UnpricedTokens != 10 || *metrics.UnpricedTokens != 20 {
		t.Fatal("extending statistics changed previous token coverage")
	}
	add(nil, nil)
	add(complete, nil)
	if metrics.UnpricedTokens != nil {
		t.Fatal("incomplete unpriced response must keep the sum unknown")
	}
	if err := addUsageMetrics(&previous, &protocol.ConversationUsage{Input: ^uint64(0)}, nil, nil, nil, nil); err == nil {
		t.Fatal("accepted overflowing unpriced token count")
	}
}

func TestUsagePaginationAcrossNodes(t *testing.T) {
	t.Parallel()
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	// A report's Node is supplied by its serving Node, independently of stored records.
	node := protocol.NodeID{2}
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		for _, delta := range []time.Duration{-time.Millisecond, 0, 0, time.Millisecond} {
			message := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Answer"))
			message.Usage = &canonical.Usage{Input: ptr(uint64(100)), Output: ptr(uint64(20))}
			record := canonical.NewRecord(turn, "message", &message, now.Add(delta))
			record.Provenance.Author = "assistant"
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = storage.Node.Read(ctx, func(db *sql.Conn) error {
		query := protocol.DefaultUsageQuery()
		query.StartMs, query.EndMs, query.Dimension = now.Add(-time.Hour).UnixMilli(), now.Add(time.Hour).UnixMilli(), protocol.UsageDimensionModel
		baseline, err := readAgentUsage(ctx, db, node, query)
		if err != nil {
			return err
		}
		if len(baseline.Requests.Items) != 4 {
			t.Fatalf("unfiltered requests = %#v", baseline.Requests)
		}
		positions := make([]protocol.UsagePosition, 0, 4)
		for _, item := range baseline.Requests.Items {
			positions = append(positions, item.Position)
		}
		if positions[0].TimestampMs != now.Add(time.Millisecond).UnixMilli() || positions[1].TimestampMs != now.UnixMilli() || positions[2].TimestampMs != now.UnixMilli() || positions[1].Sequence <= positions[2].Sequence || positions[3].TimestampMs != now.Add(-time.Millisecond).UnixMilli() {
			t.Fatalf("single-Node request order = %#v", positions)
		}
		for _, test := range []struct {
			name   string
			before protocol.UsagePosition
			want   []protocol.UsagePosition
		}{
			{"lower Node includes equal timestamp regardless of sequence", protocol.UsagePosition{TimestampMs: now.UnixMilli(), Node: protocol.NodeID{3}}, positions[1:]},
			{"higher Node excludes equal timestamp regardless of sequence", protocol.UsagePosition{TimestampMs: now.UnixMilli(), Node: protocol.NodeID{1}, Sequence: ^uint64(0)}, positions[3:]},
			{"same Node keeps strict sequence boundary", positions[1], positions[2:]},
			{"same Node excludes the first equal timestamp", positions[2], positions[3:]},
			{"timestamp precedes Node ordering", protocol.UsagePosition{TimestampMs: now.Add(time.Millisecond).UnixMilli(), Node: protocol.NodeID{1}, Sequence: ^uint64(0)}, positions[1:]},
		} {
			t.Run(test.name, func(t *testing.T) {
				query.Before = &test.before
				report, err := readAgentUsage(ctx, db, node, query)
				if err != nil {
					t.Fatal(err)
				}
				got := make([]protocol.UsagePosition, 0, len(report.Requests.Items))
				for _, item := range report.Requests.Items {
					got = append(got, item.Position)
				}
				if !reflect.DeepEqual(got, test.want) {
					t.Fatalf("request positions = %#v, want %#v", got, test.want)
				}
				if !reflect.DeepEqual(report.Totals, baseline.Totals) || !reflect.DeepEqual(report.Groups, baseline.Groups) {
					t.Fatal("request pagination changed report aggregates")
				}
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
