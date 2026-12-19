package statisticsdesktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	annualHeatmapDays    = 365
	annualHeatmapRows    = 7
	annualHeatmapColumns = (annualHeatmapDays + annualHeatmapRows - 1) / annualHeatmapRows
)

// The overview ends at an exclusive boundary, which for 24h can be any
// half-hour. Include that same last local day, even at exactly midnight.
func annualHeatmapQuery(query protocol.UsageQuery) protocol.UsageQuery {
	q := cloneUsageQuery(query)
	q.EndMs = (calendarDayNumber(q.EndMs-1, q.UtcOffsetMinutes)+1)*dayMs - int64(q.UtcOffsetMinutes)*minuteMs
	q.StartMs = q.EndMs - annualHeatmapDays*dayMs
	q.Dimension = protocol.UsageDimensionModel
	q.Before = nil
	q.RequestPricing = ""
	return q
}

func (st *usagePageState) annualHeatmapQuery() protocol.UsageQuery {
	q := st.query
	if st.interval {
		// Drilling into a historical trend bucket only changes the request list.
		current := buildUsageQuery("1y", st.now(), q.Dimension)
		q.EndMs, q.UtcOffsetMinutes = current.EndMs, current.UtcOffsetMinutes
	}
	return annualHeatmapQuery(q)
}

func newAnnualHeatmapCache(q protocol.UsageQuery, cursor string, days []protocol.UsagePoint) *heatmapCache {
	return &heatmapCache{
		cursor: cursor, end: q.EndMs, offset: q.UtcOffsetMinutes, days: days,
	}
}

// Only the local day, source set and aggregate filters affect the calendar.
// Range, breakdown, request filters and pagination belong to the main watch.
type annualHeatmapScope struct {
	query protocol.UsageQuery
	nodes []protocol.NodeID
}

func (a annualHeatmapScope) equal(b annualHeatmapScope) bool {
	x, y := a.query, b.query
	return x.EndMs == y.EndMs && x.UtcOffsetMinutes == y.UtcOffsetMinutes &&
		slices.Equal(a.nodes, b.nodes) && slices.Equal(x.Projects, y.Projects) &&
		slices.Equal(x.Worktrees, y.Worktrees) && slices.Equal(x.Providers, y.Providers) &&
		slices.Equal(x.Models, y.Models)
}

func (r *usagePageRenderer) heatmapFor(data *usageData, heat *heatmapCache, locale string, t translateFunc) heatmapGrid {
	// Refreshing the overview cannot invalidate an independently loaded year.
	if heat != nil {
		data = nil
	}
	if r.heatCache.valid && r.heatCache.data == data && r.heatCache.heat == heat && r.heatCache.locale == locale {
		return r.heatCache.value
	}
	if heat == nil && data == nil {
		return heatmapGrid{}
	}
	var grid heatmapGrid
	if heat != nil {
		grid = annualHeatmapGrid(heat.days, t, heat.end, heat.offset)
	} else {
		q := annualHeatmapQuery(data.query)
		// Do not briefly normalize the colors to a short overview's peak while
		// the year is loading. Only a full year can supply calendar values.
		var points []protocol.UsagePoint
		if data.query.StartMs == q.StartMs && data.query.EndMs == q.EndMs {
			points = data.days
		}
		grid = annualHeatmapGrid(points, t, q.EndMs, q.UtcOffsetMinutes)
	}
	r.heatCache = cachedHeatmap{data: data, heat: heat, locale: locale, valid: true, value: grid}
	return grid
}

func (r *usagePageRenderer) renderActivity(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	ui.Text(c, t("usage_heatmap")).FontSize(kit.RowFont)
	heat := host.HeatmapCache()
	if heat == nil && (data == nil || st.view == nil || st.view.report != data || st.view.partial || st.view.err != nil || st.interval) {
		// The other cards can retain the previous report during a filter change.
		// Keep the calendar in place without exposing the old scope's values.
		q := st.annualHeatmapQuery()
		data = r.heatCache.data
		if data == nil || data.days != nil || data.query.EndMs != q.EndMs || data.query.UtcOffsetMinutes != q.UtcOffsetMinutes {
			data = &usageData{query: q}
		}
	}
	grid := r.heatmapFor(data, heat, i18n.Match(c.Locale()), t)
	renderHeatmap(c.Key("usage-heatmap-plot"), grid)
}
