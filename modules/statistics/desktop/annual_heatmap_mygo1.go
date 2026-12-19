//go:build mygo1

package statisticsdesktop

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (r *usagePageRenderer) renderActivity(c *ui.Context, host usagePageHost, st *usagePageState, data *usageData, t translateFunc) {
	ui.Text(t("usage_heatmap")).Style(style.FontSize(kit.RowFont))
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
	renderHeatmap(c, grid).Key("usage-heatmap-plot")
}
