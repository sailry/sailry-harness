package host

import (
	"math"
	"slices"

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
		status := s.sampleStatus(h)
		ui.Dynamic(func() {
			if v := status(); !v.ready {
				if v.failed {
					return
				}
				loading := "metrics_loading"
				if h.plain(c) {
					loading = "live_metrics_loading"
				}
				ui.ProgressBar(-1).Key("loading").Style(style.Width(style.Fill), style.Height(4)).Label(i18n.T(c, loading))
				ui.Column().Key("processes").Style(style.Gap(12)).Children(func() {
					ui.Text(i18n.T(c, "metrics_processes")).Style(style.FontSize(kit.RowFont))
					processSkeleton(c)
				})
				return
			}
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
				fact(c, i18n.T(c, "metrics_download"), func() string { return networkRate(c, sample(), true) }, t.download)
				fact(c, i18n.T(c, "metrics_upload"), func() string { return networkRate(c, sample(), false) }, t.upload)
				areaChart(c, 40, i18n.T(c, "metrics_network"), func() plot { return networkPlot(c, sample(), t, false) })
			})
			mounts := ui.NewMemoFunc(func() []string {
				disks := sample().Disks
				names := make([]string, len(disks))
				for i, d := range disks {
					names[i] = d.Mount
				}
				return names
			}, slices.Equal)
			ui.Dynamic(func() {
				ui.Column().Key("disks").Style(style.Gap(12)).Children(func() {
					ui.Text(i18n.T(c, "metrics_disks")).Style(style.FontSize(kit.RowFont))
					if len(mounts.Get()) == 0 {
						kit.Result(c, kit.ResultProps{Icon: icons.HardDrive, Title: i18n.T(c, "metrics_no_disks"), Card: true})
					}
					for i, mount := range mounts.Get() {
						disk := ui.NewMemo(func() Disk {
							if ds := sample().Disks; i < len(ds) && ds[i].Mount == mount {
								return ds[i]
							}
							return Disk{}
						})
						percent := func() float64 { _, v := disk.Get().Used(); return v }
						ui.Column().Key(mount).Style(style.Gap(4)).Children(func() {
							fact(c, mount, func() string { return Percent(percent()) }, style.Color{})
							ui.ProgressBar(func() float64 { return percent() / 100 }).Key("capacity").Style(style.Width(style.Fill), style.Height(4)).Label(mount).Style(style.TextColor(func() style.Color { return t.capacity(percent()) }))
							ui.Text(func() string {
								d := disk.Get()
								space, _ := d.Used()
								return d.FileSystem + "  " + Bytes(float64(space)) + " / " + Bytes(float64(d.Total))
							}).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
						})
					}
				})
			})
			// The busiest processes may change order every sample. Bind the
			// visible slots without retaining process histories or callbacks.
			type process struct{ name, cpu, memory string }
			count := ui.NewMemo(func() int { return min(len(sample().Processes), summaryProcesses) })
			rows := ui.NewMemo(func() [summaryProcesses]process {
				var out [summaryProcesses]process
				all := SortProcesses(sample().Processes, "", "cpu", true)
				for i, x := range all[:min(len(all), summaryProcesses)] {
					out[i] = process{h.label(c, x.Name), orDash(Percent(x.CPU)), orDash(Bytes(float64(x.Memory)))}
				}
				return out
			})
			ui.Dynamic(func() {
				ui.Column().Key("processes").Style(style.Gap(8)).Children(func() {
					ui.Text(i18n.T(c, "metrics_processes")).Style(style.FontSize(kit.RowFont))
					if count.Get() == 0 {
						kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, "metrics_no_processes"), Card: true})
					}
					for i := range count.Get() {
						ui.Row().Key(i).Style(style.Gap(12)).Children(func() {
							ui.Text(func() string { return rows.Get()[i].name }).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
							ui.Text(func() string { return rows.Get()[i].cpu }).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(p.MutedForeground))
							ui.Text(func() string { return rows.Get()[i].memory }).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.Width(72), style.TextAlign(style.End), style.TextColor(p.MutedForeground))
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
		type reading struct {
			value   string
			percent float64
			known   bool
			tone    style.Color
		}
		current := ui.NewMemo(func() reading {
			value, percent, tone := stat(sample())
			if math.IsNaN(percent) {
				return reading{value: value, tone: tone}
			}
			return reading{value, min(max(percent, 0), 100) / 100, true, tone}
		})
		fact(c, label, func() string { return current.Get().value }, style.Color{})
		ui.Show(func() bool { return current.Get().known }, func() {
			ui.ProgressBar(func() float64 { return current.Get().percent }).Key("bar").Style(style.Width(style.Fill), style.Height(4)).Label(label).Style(style.TextColor(func() style.Color { return current.Get().tone }))
		})
		areaChart(c, 32, label, func() plot {
			m := sample()
			tone := current.Get().tone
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
func fact(c *ui.Context, label string, value func() string, tone style.Color) {
	ui.Row().Key(label).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		if tone != (style.Color{}) {
			tick(c, tone)
		}
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		ui.Text(value).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true))
	})
}
