package statisticsdesktop

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAnnualHeatmapQuery(t *testing.T) {
	for _, hour := range []int{0, 12, 23} {
		now := time.Date(2024, 2, 29, hour, 41, 0, 0, time.FixedZone("local", -3*3600-1800))
		end := time.Date(2024, 3, 1, 0, 0, 0, 0, now.Location()).UnixMilli()
		for _, spec := range usageRanges {
			q := buildUsageQuery(spec.key, now, protocol.UsageDimensionProject)
			q.Models = []string{"selected"}
			q.RequestPricing, q.Before = "priced", &protocol.UsagePosition{}
			year := annualHeatmapQuery(q)
			if year.EndMs != end || year.StartMs != end-365*dayMs || year.UtcOffsetMinutes != -210 || year.Dimension != protocol.UsageDimensionModel || year.Before != nil || year.RequestPricing != "" || year.Models[0] != "selected" {
				t.Fatalf("%s at %s: %+v", spec.key, now, year)
			}
			q.Models[0] = "changed"
			if year.Models[0] != "selected" || q.Before == nil || q.RequestPricing != "priced" {
				t.Fatal("annual and main queries share mutable filters")
			}
		}
	}
}

func TestAnnualHeatmapStableGrid(t *testing.T) {
	tr := testT(t, "en")
	for _, now := range []time.Time{
		time.Date(2026, 1, 1, 13, 15, 0, 0, time.UTC),
		time.Date(2024, 2, 29, 23, 59, 0, 0, time.UTC),
		time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC),
	} {
		r := newUsagePageRenderer()
		q := buildUsageQuery("24h", now, protocol.UsageDimensionModel)
		year := annualHeatmapQuery(q)
		point := protocol.UsagePoint{StartMs: year.EndMs - dayMs, Metrics: protocol.UsageMetrics{Tokens: &protocol.ConversationUsage{Input: 20}}}
		short := &usageData{query: q, days: []protocol.UsagePoint{point}}
		grid := r.heatmapFor(short, nil, "en", tr)
		if grid.columns != 53 || grid.rows != 7 || len(grid.cells) != 365 {
			t.Fatalf("initial grid %dx%d, %d cells", grid.columns, grid.rows, len(grid.cells))
		}
		months := 0
		for i, cell := range grid.cells {
			if cell.column != (i+6)/7 || cell.row != (i+6)%7 {
				t.Fatalf("day %d at column %d, row %d; want a continuous grid ending at row 6", i, cell.column, cell.row)
			}
			if cell.label != "" {
				if cell.label != tr("usage_month", "month", (int(now.Month())-1+months)%12+1) {
					t.Fatalf("month tick %d: %q", months, cell.label)
				}
				months++
			}
			if cell.tip.Heading != formatCalendarDate(now.AddDate(0, 0, i-364)) || cell.intensity != 0 || cell.tip.Title != "" {
				t.Fatalf("unexpected short-range value or date at %d: %+v", i, cell)
			}
		}
		if months != 13 {
			t.Fatalf("%d month ticks on %s, want 13", months, now)
		}
		heat := newAnnualHeatmapCache(year, "1", short.days)
		loaded := r.heatmapFor(short, heat, "en", tr)
		refreshing := r.heatmapFor(nil, heat, "en", tr)
		if &loaded.cells[0] != &refreshing.cells[0] || loaded.cells[364].intensity != 1 {
			t.Fatal("overview refresh rebuilt or lost annual values")
		}
	}
}

func TestAnnualHeatmapAsyncScope(t *testing.T) {
	node := protocol.NodeID{1}
	now := time.Date(2026, 5, 13, 12, 12, 0, 0, time.UTC)
	var reads atomic.Int32
	var fail atomic.Bool
	services := viewapi.Services{Node: node, Usage: &viewapi.UsageServices{
		ReadUsage: func(_ context.Context, target protocol.NodeID, q protocol.UsageQuery) (protocol.UsageReport, error) {
			if q.RequestPricing != "" || q.Before != nil {
				t.Errorf("request filter leaked to auxiliary query: %+v", q)
			}
			if q.EndMs-q.StartMs == 365*dayMs {
				reads.Add(1)
				if fail.Load() {
					return protocol.UsageReport{}, errors.New("unavailable")
				}
			}
			return protocol.UsageReport{Node: target, Query: q, Days: []protocol.UsagePoint{{StartMs: q.StartMs}}}, nil
		},
		WatchOverview: func(context.Context, protocol.NodeID, protocol.UsageQuery, func(viewapi.UsageOverview, error)) (viewapi.UsageWatch, error) {
			return viewapi.UsageWatch{}, nil
		},
	}}
	c := newLiveUsageController(shell.WindowContext{Context: t.Context()}, services, func() time.Time { return now })
	defer func() { c.Close(); c.wait() }()
	c.sync()
	update := func(cursor uint64) {
		c.applyOverviewUpdate(pendingOverviewUpdate{generation: c.state.generation, overview: viewapi.UsageOverview{
			Complete: true, Summary: &viewapi.UsageSummary{},
			Sources: []viewapi.UsageNodeSource{{Node: node, View: viewapi.UsageNodeView{Connected: true, Report: &protocol.UsageReport{Cursor: cursor}}}},
		}})
	}
	update(1)
	c.wait() // A completion queued just before the new watch must still be accepted.
	c.SelectFilter("range", "24h")
	update(1)
	c.wait()
	c.drainPending()
	first := c.HeatmapCache()
	if reads.Load() != 1 || first == nil || first.end != c.heatScope.query.EndMs || len(first.days) != 1 {
		t.Fatalf("annual reads=%d, cache=%+v", reads.Load(), first)
	}
	c.SelectFilter("pricing", "priced")
	c.applyOverviewUpdate(pendingOverviewUpdate{generation: c.state.generation})
	if c.HeatmapCache() != first {
		t.Fatal("empty startup snapshot cleared a valid year")
	}
	update(1)
	c.SelectBreakdown("project")
	update(1)
	c.wait()
	if c.HeatmapCache() != first || reads.Load() != 1 {
		t.Fatal("non-aggregate changes invalidated the calendar")
	}
	update(2)
	c.wait()
	if c.HeatmapCache() != first {
		t.Fatal("calendar disappeared before the refresh was applied")
	}
	c.SelectFilter("model", "new")
	c.drainPending()
	if c.HeatmapCache() != nil {
		t.Fatal("queued result crossed model scopes")
	}
	fail.Store(true)
	update(2)
	c.wait()
	c.drainPending()
	if c.HeatmapCache() != nil || reads.Load() != 3 {
		t.Fatalf("failed read yielded data or unexpected retries: reads=%d", reads.Load())
	}
}

func TestAnnualHeatmapSourceAndIntervalScope(t *testing.T) {
	home, remote := protocol.NodeID{1}, protocol.NodeID{2}
	now := time.Date(2026, 6, 30, 12, 15, 0, 0, time.UTC)
	c := newLiveUsageController(shell.WindowContext{Context: t.Context()}, viewapi.Services{Node: home}, func() time.Time { return now })
	defer c.Close()
	c.sources = []viewapi.UsageSource{{ID: home}, {ID: remote}}
	c.syncHeatmapScope()
	q := c.heatScope.query
	c.heat = newAnnualHeatmapCache(q, "1", nil)
	start := c.state.query.StartMs
	c.SelectInterval(start, start+dayMs)
	if c.heat == nil || c.heatScope.query.EndMs != q.EndMs {
		t.Fatal("request interval shifted the calendar")
	}
	provider := protocol.ProviderID{1}
	c.SelectFilter("provider", makeResourceID(nodeHex(remote), provider.String()))
	if c.heat != nil || len(c.heatScope.nodes) != 1 || c.heatScope.nodes[0] != remote || c.heatScope.query.Providers[0] != provider {
		t.Fatalf("wrong provider scope: %+v", c.heatScope)
	}
	c.heat = newAnnualHeatmapCache(q, "1", nil)
	c.sources = c.sources[:1]
	c.syncHeatmapScope()
	if c.heat != nil || len(c.heatScope.nodes) != 0 {
		t.Fatal("removed provider source remained visible")
	}
}
