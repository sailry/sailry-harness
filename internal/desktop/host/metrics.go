package host

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// MetricsPanel is the host's metrics summary in the right column, titled by
// the window's header and closed until the user opens it: the preview's
// note, the host, then the processor and the memory as a value over a bar
// and the last minute's line, the network's rates over theirs, the real
// volumes each with how full it is, and the busiest
// processes. A loading bar holds its place until the first sample. A
// failure shows only as a toast.
func MetricsPanel(c *ui.Context, s *State, h *Host) {
	if h == nil {
		return
	}
	s.init()
	ui.Dynamic(func() { metricsView(c, s, h) })
	ui.Watch(func() string { s.changes.Get(); return h.MetricsError }, func(_, _ string) {
		if !h.Live && h.MetricsError != "" && s.metricsFailed != h.MetricsError {
			key := "metrics_error"
			if h.plain(c) {
				key = "live_metrics_error"
			}
			kit.Error(c, i18n.T(c, key), h.MetricsError)
		}
		s.metricsFailed = h.MetricsError
	})
}

func metricsView(c *ui.Context, s *State, h *Host) {
	sample := s.sampleReader(h)
	p := theme.Of(c)
	t := tonesOf(p)
	ui.ScrollView().Key("metrics").Style(style.Grow(1), style.MinHeight(0), style.Padding(16), style.Gap(16)).Children(func() {
		if !h.plain(c) {
			ui.Text(i18n.T(c, "metrics_preview")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		}
		ui.Text(func() string { s.changes.Get(); return h.label(c, h.Name) }).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
		ui.Show(func() bool { return !s.hasSample(h) }, func() {
			ui.Show(func() bool { s.changes.Get(); return h.MetricsError == "" }, func() {
				loading := "metrics_loading"
				if h.plain(c) {
					loading = "live_metrics_loading"
				}
				ui.ProgressBar(-1).Key("loading").Style(style.Width(style.Fill), style.Height(4)).Label(i18n.T(c, loading))
				ui.Column().Key("processes").Style(style.Gap(12)).Children(func() {
					ui.Text(i18n.T(c, "metrics_processes")).Style(style.FontSize(kit.RowFont))
					processSkeleton(c)
				})
			})
		}, func() {
			meter(c, "cpu", i18n.T(c, "metrics_cpu"), sample, func(m *Metrics) (string, float64, style.Color) {
				return orDash(Percent(m.CPU)), m.CPU, t.load(m.CPU, t.cpu)
			}, func(p Point) float64 { return p.CPU })
			meter(c, "memory", i18n.T(c, "metrics_memory"), sample, func(m *Metrics) (string, float64, style.Color) {
				used, known := Usage(m.MemoryUsed, m.Memory)
				value := dash
				if known {
					value = Bytes(float64(m.MemoryUsed)) + " / " + Bytes(float64(m.Memory))
				} else {
					used = math.NaN()
				}
				return value, used, t.load(used, t.memory)
			}, func(p Point) float64 { return p.Memory })
			ui.Column().Key("network").Style(style.Gap(8)).Children(func() {
				ui.Text(i18n.T(c, "metrics_network")).Style(style.FontSize(kit.RowFont))
				ui.Dynamic(func() {
					m := sample()
					down, up := math.NaN(), math.NaN()
					if m.Interval > 0 {
						down, up = float64(m.Received)/m.Interval.Seconds(), float64(m.Transmitted)/m.Interval.Seconds()
					}
					fact(c, i18n.T(c, "metrics_download"), rate(c, down), t.download)
					fact(c, i18n.T(c, "metrics_upload"), rate(c, up), t.upload)
				})
				areaChart(c, 40, i18n.T(c, "metrics_network"), func() plot { return networkPlot(c, sample(), t, false) })
			})
			ui.Dynamic(func() {
				m := sample()
				ui.Column().Key("disks").Style(style.Gap(12)).Children(func() {
					ui.Text(i18n.T(c, "metrics_disks")).Style(style.FontSize(kit.RowFont))
					volumes := m.Disks
					if len(volumes) == 0 {
						kit.Result(c, kit.ResultProps{Icon: icons.HardDrive, Title: i18n.T(c, "metrics_no_disks"), Card: true})
					}
					for _, d := range volumes {
						ui.Column().Key(d.Mount).Style(style.Gap(4)).Children(func() {
							space, percent := d.Used()
							fact(c, d.Mount, Percent(percent), style.Color{})
							ui.ProgressBar(percent/100).Key("capacity").Style(style.Width(style.Fill), style.Height(4)).Label(d.Mount).Style(style.TextColor(t.capacity(percent)))
							ui.Text(d.FileSystem+"  "+Bytes(float64(space))+" / "+Bytes(float64(d.Total))).
								Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
						})
					}
				})
				ui.Column().Key("processes").Style(style.Gap(8)).Children(func() {
					ui.Text(i18n.T(c, "metrics_processes")).Style(style.FontSize(kit.RowFont))
					if len(m.Processes) == 0 {
						kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, "metrics_no_processes"), Card: true})
					}
					rows := SortProcesses(m.Processes, "", "cpu", true)
					for i, x := range rows[:min(len(rows), summaryProcesses)] {
						ui.Row().Key(i).Style(style.Gap(12)).Children(func() {
							ui.Text(h.label(c, x.Name)).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
							ui.Text(orDash(Percent(x.CPU))).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(p.MutedForeground))
							ui.Text(orDash(Bytes(float64(x.Memory)))).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.Width(72), style.TextAlign(style.End), style.TextColor(p.MutedForeground))
						})
					}
				})
			})
		})
	})
}

// meter is a load in the summary: its label and value, a MyGo progress bar
// of its percentage, and the last minute's line under it, the values of
// the sample's history.
func meter(c *ui.Context, key, label string, sample func() *Metrics, stat func(*Metrics) (string, float64, style.Color), point func(Point) float64) {
	ui.Column().Key(key).Style(style.Gap(8)).Children(func() {
		ui.Dynamic(func() {
			value, percent, tone := stat(sample())
			fact(c, label, value, style.Color{})
			if !math.IsNaN(percent) {
				ui.ProgressBar(min(max(percent, 0), 100)/100).Key("bar").Style(style.Width(style.Fill), style.Height(4)).Label(label).Style(style.TextColor(tone))
			}
		})
		areaChart(c, 32, label, func() plot {
			m := sample()
			_, _, tone := stat(m)
			history := make([]float64, len(m.History))
			for i, p := range m.History {
				history[i] = point(p)
			}
			return plot{top: 100, read: percents(m.History), all: []series{{history, tone, label}}}
		})
	})
}

// fact is a metric's row: the label, after its series' mark when tone is
// one, and the value at the end.
func fact(c *ui.Context, label, value string, tone style.Color) {
	ui.Row().Key(label).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		if tone != (style.Color{}) {
			tick(c, tone)
		}
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		ui.Text(value).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true))
	})
}
