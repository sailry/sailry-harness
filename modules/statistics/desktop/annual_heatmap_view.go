package statisticsdesktop

import (
	"reflect"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// A new watch cursor or short-range total does not change any calendar cell.
func sameCalendar(a, b heatmapCache) bool {
	return a.end == b.end && a.offset == b.offset && reflect.DeepEqual(a.days, b.days)
}

func (st *usagePageState) calendarSource(heat *heatmapCache) heatmapCache {
	if heat != nil {
		return *heat
	}
	// Until the year arrives, only an authoritative full-year report can
	// supply values. Partial or stale reports would give the wrong colors.
	q := st.annualHeatmapQuery()
	source := heatmapCache{end: q.EndMs, offset: q.UtcOffsetMinutes}
	if data := st.data(); data != nil && st.view != nil && st.view.report == data && !st.view.partial && st.view.err == nil && !st.interval &&
		data.query.StartMs == q.StartMs && data.query.EndMs == q.EndMs {
		source.days = data.days
	}
	return source
}

func (r *usagePageRenderer) renderActivity(c *ui.Context, source heatmapCache, t translateFunc) {
	ui.Text(t("usage_heatmap")).Style(style.FontSize(kit.RowFont))
	grid := r.heatmapFor(nil, &source, i18n.Match(c.Locale()), t)
	renderHeatmap(c, grid).Key("usage-heatmap-plot")
}
