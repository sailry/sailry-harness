//go:build mygo1

package sidebar

import (
	"fmt"
	"math"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The current host stays below the scrolling navigation and optional metrics.
func (s *State) footer(c *ui.Context) {
	if s.HideHosts {
		return
	}
	current, ok := s.footerHost()
	if !ok && s.Metrics == nil {
		return
	}
	ui.Column().Key("sidebar-footer").Style(st.Width(st.Fill), st.Shrink(0), st.Padding(8, 10, 10, 10), st.Gap(8)).Children(func() {
		metricsRow(c, s.Metrics)
		if ok {
			s.hostButton(c, current)
		}
	})
}

func metricsRow(c *ui.Context, metrics *Metrics) {
	if metrics == nil {
		return
	}
	palette := theme.Of(c)
	ui.Row().Key("sidebar-metrics").Style(st.PaddingX(8), st.Gap(12)).Children(func() {
		for _, metric := range []struct {
			key   string
			value *float64
		}{{"metrics_cpu", metrics.CPU}, {"metrics_memory", metrics.Memory}} {
			value, text := 0.0, "—"
			if metric.value != nil && !math.IsNaN(*metric.value) && !math.IsInf(*metric.value, 0) {
				value = min(max(*metric.value, 0), 100)
				text = fmt.Sprintf("%.0f%%", value)
			}
			label := i18n.T(c, metric.key)
			ui.Column().Key(metric.key).Style(st.Grow(1), st.Shrink(1), st.MinWidth(0), st.Gap(4)).Children(func() {
				ui.Row().Style(st.Justify(st.SpaceBetween), st.Gap(4)).Children(func() {
					ui.Text(label).Style(st.FontSize(kit.RowFont), st.TextColor(palette.MutedForeground), st.SingleLine(true), st.Shrink(1), st.MinWidth(0), st.Ellipsis("…"))
					ui.Text(text).Style(st.FontSize(kit.RowFont), st.TextColor(palette.MutedForeground), st.SingleLine(true), st.Shrink(0))
				})
				ui.ProgressBar(value/100).Key("progress").Style(st.Width(st.Fill), st.Height(3)).Label(label + " " + text)
			})
		}
	})
}
