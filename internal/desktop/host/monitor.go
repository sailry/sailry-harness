package host

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// sampleReader observes the shell's current sample, including in-place
// changes. A retiring binding can finish safely when the sample disappears.
func (s *State) sampleReader(h *Host) func() *Metrics {
	return func() *Metrics {
		s.changes.Get()
		if h.Metrics == nil {
			return &Metrics{}
		}
		return h.Metrics
	}
}

// Keep the sample's subtree when only its measurements change. A failed
// preview may still show its previous sample, unlike a failed live host.
type sampleStatus struct {
	ready, failed bool
}

func (s *State) sampleStatus(h *Host) func() sampleStatus {
	return ui.NewMemo(func() sampleStatus {
		s.changes.Get()
		if h.Metrics != nil && (!h.Live || h.MetricsError == "") {
			return sampleStatus{ready: true}
		}
		return sampleStatus{failed: h.MetricsError != ""}
	}).Get
}

// monitor is the host's live load, as the reference's Monitor
// (live/host/monitor.rs): the processor with its cores, the accelerator
// where the Node reads one, the memory, the utilization over the last minute, the network beside the chosen volume's
// transfers, the storage and the processes, 14 apart. Until the first sample
// its cards hold their place; a failure shows as a warning over them and
// leaves the last sample out.
func monitor(c *ui.Context, s *State, h *Host, act Actions) {
	p := theme.Of(c)
	column := ui.Column().Key("monitor").Style(style.Gap(sectionGap))
	// The room inside a card, as laid out last: the cards that put two
	// blocks side by side divide them only while both fit.
	size := column.Size()
	wide := func() bool {
		room := size.Get().Width - 2*panelPad
		return room <= 0 || room >= summaryBasis+blockGap+detailBasis
	}
	sample := s.sampleReader(h)
	column.Children(func() {
		if !h.plain(c) {
			ui.Text(i18n.T(c, "metrics_preview")).Key("preview").Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		}
		status := s.sampleStatus(h)
		ui.Dynamic(func() {
			if v := status(); !v.ready {
				if !v.failed {
					pending(c, h)
				} else if h.Live {
					kit.Alert(c, "sampling", kit.Caution, i18n.T(c, "host_sampling_failed"), nil)
				}
				return
			}
			t := tonesOf(p)
			count := ui.NewMemo(func() int { return len(sample().Cores) })
			ui.Dynamic(func() { cpuCard(c, sample, count.Get(), t, wide) })
			gpu := ui.NewMemo(func() bool { return len(sample().GPUs) > 0 })
			ui.Dynamic(func() {
				if gpu.Get() {
					gpuCard(c, s, h, sample, t, wide)
				}
			})
			memoryCard(c, sample, t, wide)
			trendCard(c, s, sample, t)
			ui.Row().Key("transfers").Style(style.Wrap(true), style.Gap(sectionGap), style.Align(style.Stretch)).Children(func() {
				networkCard(c, sample, t)
				diskCard(c, s, h, sample, t)
			})
			ui.Dynamic(func() { storageCard(c, s, h, sample, t) })
			processPanel(c, s, h, sample, t, act)
		})
	})
}

// pending holds the monitor's place until the first sample: the processor's
// and the memory's cards as blocks, then the processes' table.
func pending(c *ui.Context, h *Host) {
	loading := "metrics_loading"
	if h.plain(c) {
		loading = "live_metrics_loading"
	}
	label := i18n.T(c, loading)
	for _, key := range []string{"cpu", "memory"} {
		panel(c, key, false, func() {
			ui.Row().Style(style.Gap(blockGap)).Busy(true).Label(label).Children(func() {
				ui.Column().Style(style.Width(300), style.Gap(8)).Children(func() {
					kit.Skeleton(c, kit.SkeletonProps{Width: 72, Height: 12})
					kit.Skeleton(c, kit.SkeletonProps{Width: 128, Height: 32})
					kit.Skeleton(c, kit.SkeletonProps{Width: 160, Height: 12, Secondary: true})
				})
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
					for range 3 {
						kit.Skeleton(c, kit.SkeletonProps{Height: 12, Secondary: true})
					}
				})
			})
		})
	}
	panel(c, "processes", false, func() {
		title(c, i18n.T(c, "metrics_processes"))
		processSkeleton(c)
	})
}

// panel is one of the monitor's cards: Kit's Card, its content padded 20
// and 14 apart. A half shares its row with another and wraps under it below
// 380 each.
func panel(c *ui.Context, key string, half bool, body func()) ui.Element {
	box := ui.Column().Key(key).Style(style.MinWidth(0))
	if half {
		box.Style(style.Grow(1), style.Shrink(1), style.Basis(380))
	}
	return box.Children(func() {
		kit.Card(c, func() {
			ui.Column().Style(style.Padding(20, 4), style.Gap(sectionGap)).Children(body)
		}).Style(style.Grow(1))
	})
}

// tick is a series' mark before its label: 3 by 12 in its colour.
func tick(c *ui.Context, tone style.Color) {
	ui.Box().Style(style.Size(3, 12), style.Shrink(0), style.Radius(2), style.Background(tone))
}

// title is a card's title.
func title(c *ui.Context, text string) ui.Element {
	return ui.Text(text).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(theme.Of(c).SurfaceTitle))
}

// heading is a metric's label after its series' mark.
func heading(c *ui.Context, label string, tone style.Color) {
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		tick(c, tone)
		ui.Text(label).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
	})
}

// figure is a card's main value, 32 DIP in the code font, and its unit
// after it.
func figure[V ui.StringValue](c *ui.Context, value V, unit string) {
	ui.Row().Style(style.Gap(4), style.Align(style.Baseline)).Children(func() {
		ui.Text(value).Style(style.FontSize(32), style.Font("monospace"), style.SingleLine(true), style.LineHeight(1.2))
		if unit != "" {
			ui.Text(unit).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
		}
	})
}

// legend is a series' mark, name and value on one line.
func legend(c *ui.Context, label string, value func() string, tone style.Color) {
	p := theme.Of(c)
	ui.Row().Key(label).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		tick(c, tone)
		ui.Text(label).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
		ui.Text(value).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true))
	})
}

// stat is a metric of a card: its heading over its value, and a muted total
// under it, "" for none.
func stat(c *ui.Context, label string, value, total func() string, tone style.Color) {
	p := theme.Of(c)
	ui.Column().Key(label).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
		heading(c, label, tone)
		ui.Text(value).Style(style.FontSize(kit.PageTitleFont), style.Font("monospace"), style.SingleLine(true))
		if total != nil {
			ui.Text(total).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(p.MutedForeground))
		}
	})
}

// detail is a card's second block: beside the summary, after a divider,
// while the card's room holds both; under it, without one, once they wrap.
// Room not yet laid out counts as wide.
func detail(c *ui.Context, key string, wide func() bool) ui.Element {
	e := ui.Column().Key(key).Style(style.Grow(1), style.Shrink(1), style.Basis(detailBasis), style.MinWidth(0))
	return e.Style(style.Dynamic(func() style.Attr {
		return style.When(wide(), style.PaddingStart(blockGap), style.BorderWidth(0, 0, 0, 1), style.BorderColor(theme.Of(c).Border))
	}))
}

// cpuCard is the processor: its load, the cores and the load averages
// beside their rings, then every core's load after a divider.
func cpuCard(c *ui.Context, sample func() *Metrics, count int, t tones, wide func() bool) {
	p := theme.Of(c)
	load := ui.NewMemo(func() [3]float64 {
		if values := sample().Load; values != nil {
			return *values
		}
		return [3]float64{}
	})
	hasLoad := func() bool { return sample().Load != nil }
	panel(c, "cpu", false, func() {
		ui.Row().Style(style.Wrap(true), style.GapX(blockGap), style.GapY(20), style.Align(style.Center)).Children(func() {
			ui.Row().Key("load").Style(style.Basis(summaryBasis), style.Shrink(1), style.MinWidth(0), style.Gap(16), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					heading(c, i18n.T(c, "metrics_cpu"), t.cpu)
					ui.Show(func() bool { return !math.IsNaN(sample().CPU) }, func() {
						figure(c, func() string { return fmt.Sprintf("%.1f", sample().CPU) }, "%")
					}, func() {
						figure(c, dash, "")
					})
					ui.Row().Key("detail").Style(style.Wrap(true), style.GapX(16), style.GapY(2)).Children(func() {
						if count > 0 {
							ui.Text(i18n.T(c, "host_cores", "count", count)).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
						}
						ui.Show(hasLoad, func() {
							ui.Row().Style(style.Gap(4)).Children(func() {
								ui.Text(func() string { return i18n.T(c, "host_load") }).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
								ui.Text(func() string { v := load.Get(); return Load(v[0]) + "  " + Load(v[1]) + "  " + Load(v[2]) }).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true))
							})
						})
					})
				})
				if count > 0 {
					ui.Show(hasLoad, func() {
						ui.Dynamic(func() {
							var arcs []arc
							for _, v := range load.Get() {
								share := min(v/float64(count), 1)
								arcs = append(arcs, arc{share, t.load(share*100, t.cpu)})
							}
							rings(c, 84, 7, 3, t.track, i18n.T(c, "host_load"), arcs...)
						})
					})
				}
			})
			detail(c, "cores", wide).Children(func() {
				if count == 0 {
					ui.Text(i18n.T(c, "host_sampling")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
					return
				}
				cores(c, sample, count, t)
			})
		})
	})
}

// cores are the logical processors' loads as MyGo progress bars: one column
// up to four, two up to sixteen, four past that, each with its number and
// its percentage.
func cores(c *ui.Context, sample func() *Metrics, count int, t tones) {
	p := theme.Of(c)
	columns := 4
	switch {
	case count <= 4:
		columns = 1
	case count <= 16:
		columns = 2
	}
	ui.Row().Style(style.Gap(20), style.Align(style.Start)).Children(func() {
		for col := range columns {
			ui.Column().Key(col).Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0), style.Gap(6)).Children(func() {
				for i := col; i < count; i += columns {
					v := ui.NewMemo(func() float64 {
						if loads := sample().Cores; i < len(loads) {
							return loads[i]
						}
						return 0
					})
					name := func() string { return i18n.T(c, "host_core", "index", i+1, "value", Percent(v.Get())) }
					ui.Row().Key(i).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(fmt.Sprintf("%02d", i+1)).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true), style.Width(26), style.TextColor(p.MutedForeground))
						ui.ProgressBar(func() float64 { return min(max(v.Get(), 0), 100) / 100 }).Key("bar").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(4)).Label(name).Style(style.TextColor(func() style.Color { return t.load(v.Get(), t.cpu) }))
						if columns < 4 {
							ui.Text(func() string { return strconv.Itoa(int(math.Round(v.Get()))) + "%" }).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true), style.Width(40), style.TextAlign(style.End), style.TextColor(p.MutedForeground))
						}
					})
				}
			})
		}
	})
}

// gpuCard is the accelerator's load beside its ring, with its name, then the
// load over the last minute. A host with several chooses the one the card
// and the utilization follow. A sample without one has no such card: the
// Node reads only macOS's.
func gpuCard(c *ui.Context, s *State, h *Host, sample func() *Metrics, t tones, wide func() bool) {
	selected := func() GPU { g, _ := sample().GPU(s.gpu.Get()); return g }
	ui.Watch(func() string { return selected().ID }, func(id, _ string) {
		if id != "" {
			s.gpu.Set(id)
		}
	})
	// A change in usage must not dismiss the device menu.
	type device struct{ id, name string }
	devices := ui.NewMemoFunc(func() []device {
		var out []device
		for _, g := range sample().GPUs {
			out = append(out, device{g.ID, g.Name})
		}
		return out
	}, slices.Equal)
	usage := ui.NewMemoFunc(func() float64 { return selected().Usage }, func(a, b float64) bool {
		return a == b || math.IsNaN(a) && math.IsNaN(b)
	})
	label := i18n.T(c, "metrics_gpu")
	panel(c, "gpu", false, func() {
		ui.Row().Style(style.Wrap(true), style.GapX(blockGap), style.GapY(20), style.Align(style.Center)).Children(func() {
			ui.Row().Key("load").Style(style.Basis(summaryBasis), style.Shrink(1), style.MinWidth(0), style.Gap(16), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					heading(c, label, t.gpu)
					ui.Show(func() bool { return !math.IsNaN(usage.Get()) }, func() {
						figure(c, func() string { return fmt.Sprintf("%.1f", usage.Get()) }, "%")
					}, func() { figure(c, dash, "") })
					ui.Dynamic(func() {
						options := devices.Get()
						if len(options) > 1 {
							var names, ids []string
							for _, d := range options {
								names = append(names, d.name)
								ids = append(ids, d.id)
							}
							kit.Select(c, "host-gpu-"+h.ID, label, s.gpu, names, false, ids)
						} else if len(options) == 1 {
							ui.Text(options[0].name).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
						}
					})
				})
				ui.Dynamic(func() {
					v := usage.Get()
					if !math.IsNaN(v) {
						ring(c, 84, 9, t.track, label, func() {
							ui.Text(strconv.Itoa(int(math.Round(v)))+"%").Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true))
						}, arc{v / 100, t.load(v, t.gpu)})
					}
				})
			})
			detail(c, "history", wide).Children(func() {
				areaChart(c, 56, label, func() plot {
					m := sample()
					return plot{top: 100, read: percents(m.History), all: []series{{gpuHistory(m, selected().ID), t.gpu, label}}}
				})
			})
		})
	})
}

// memoryCard is the memory: what is used of the whole beside its ring of
// used and cached, then the used, cached and swap sizes over the last
// minute's use.
func memoryCard(c *ui.Context, sample func() *Metrics, t tones, wide func() bool) {
	panel(c, "memory", false, func() {
		ui.Row().Style(style.Wrap(true), style.GapX(blockGap), style.GapY(20), style.Align(style.Center)).Children(func() {
			ui.Row().Key("use").Style(style.Basis(summaryBasis), style.Shrink(1), style.MinWidth(0), style.Gap(16), style.Align(style.Center)).Children(func() {
				p := theme.Of(c)
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					heading(c, i18n.T(c, "metrics_memory"), t.memory)
					ui.Show(func() bool { return sample().Memory != 0 }, func() {
						unit := ui.NewMemo(func() string { _, u := Scaled(float64(sample().MemoryUsed)); return u })
						ui.Dynamic(func() {
							figure(c, func() string { v, _ := Scaled(float64(sample().MemoryUsed)); return v }, unit.Get())
						})
						ui.Text(func() string { return i18n.T(c, "host_memory_total", "value", Bytes(float64(sample().Memory))) }).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
					}, func() {
						figure(c, dash, "")
						ui.Text(func() string { return i18n.T(c, "host_metric_unavailable") }).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
					})
				})
				type shares struct {
					used, cached float64
					known        bool
				}
				usage := ui.NewMemo(func() shares {
					m := sample()
					used, known := Usage(m.MemoryUsed, m.Memory)
					cached, _ := Usage(m.MemoryCached, m.Memory)
					return shares{used, cached, known}
				})
				ui.Dynamic(func() {
					if v := usage.Get(); v.known {
						ring(c, 84, 9, t.track, i18n.T(c, "metrics_memory"), func() {
							ui.Text(strconv.Itoa(int(math.Round(v.used)))+"%").Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true))
						}, arc{v.used / 100, t.load(v.used, t.memory)}, arc{v.cached / 100, t.cache})
					}
				})
			})
			detail(c, "history", wide).Style(style.Gap(12)).Children(func() {
				ui.Row().Key("legend").Style(style.Wrap(true), style.GapX(20), style.GapY(6)).Children(func() {
					legend(c, i18n.T(c, "host_memory_used"), func() string { return orDash(Bytes(float64(sample().MemoryUsed))) }, t.memory)
					legend(c, i18n.T(c, "host_memory_cached"), func() string { return orDash(Bytes(float64(sample().MemoryCached))) }, t.cache)
					legend(c, i18n.T(c, "host_memory_swap"), func() string {
						m := sample()
						if m.Swap > 0 {
							return Bytes(float64(m.SwapUsed)) + " / " + Bytes(float64(m.Swap))
						}
						return dash
					}, t.swap)
				})
				areaChart(c, 56, i18n.T(c, "metrics_memory"), func() plot {
					m := sample()
					var use []float64
					for _, point := range m.History {
						use = append(use, point.Memory)
					}
					return plot{top: 100, read: sizes(m.History, m.Memory), all: []series{{use, t.memory, i18n.T(c, "host_memory_used")}}}
				})
			})
		})
	})
}

// trendCard is the processor's and the memory's use over the last minute,
// from 0 to 100%, the samples' times under it, with the chosen
// accelerator's between them where the sample has one.
func trendCard(c *ui.Context, s *State, sample func() *Metrics, t tones) {
	panel(c, "trend", false, func() {
		ui.Row().Key("head").Style(style.Wrap(true), style.GapX(20), style.GapY(6), style.Align(style.Center)).Children(func() {
			title(c, i18n.T(c, "host_utilization")).Style(style.Grow(1))
			legend(c, i18n.T(c, "metrics_cpu"), func() string { return orDash(Percent(sample().CPU)) }, t.cpu)
			gpu := ui.NewMemo(func() bool { return len(sample().GPUs) > 0 })
			ui.Dynamic(func() {
				if !gpu.Get() {
					return
				}
				legend(c, i18n.T(c, "metrics_gpu"), func() string { g, _ := sample().GPU(s.gpu.Get()); return orDash(Percent(g.Usage)) }, t.gpu)
			})
			legend(c, i18n.T(c, "metrics_memory"), func() string {
				m := sample()
				if used, ok := Usage(m.MemoryUsed, m.Memory); ok {
					return Percent(used)
				}
				return dash
			}, t.memory)
		})
		areaChart(c, 180, i18n.T(c, "host_utilization"), func() plot {
			m := sample()
			var cpu, memory []float64
			for _, point := range m.History {
				cpu, memory = append(cpu, point.CPU), append(memory, point.Memory)
			}
			g, hasGPU := m.GPU(s.gpu.Get())
			all := []series{{cpu, t.cpu, i18n.T(c, "metrics_cpu")}, {memory, t.memory, i18n.T(c, "metrics_memory")}}
			if hasGPU {
				all = []series{all[0], {gpuHistory(m, g.ID), t.gpu, i18n.T(c, "metrics_gpu")}, all[1]}
			}
			return plot{top: 100, left: percentTicks(), bottom: clockTicks(m.History, 5), read: percents(m.History), all: all}
		})
	})
}

// networkCard is the network: the download and upload rates over their
// totals since the computer started, then both over the last minute.
func networkCard(c *ui.Context, sample func() *Metrics, t tones) {
	panel(c, "network", true, func() {
		totals := ui.NewMemo(func() bool { return sample().Totals })
		ui.Dynamic(func() {
			p := theme.Of(c)
			var totalDown, totalUp func() string
			ui.Row().Key("head").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				title(c, i18n.T(c, "metrics_network")).Style(style.Grow(1))
				if totals.Get() {
					ui.Text(i18n.T(c, "host_network_total")).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
					totalDown = func() string { return Bytes(float64(sample().ReceivedTotal)) }
					totalUp = func() string { return Bytes(float64(sample().TransmittedTotal)) }
				}
			})
			ui.Row().Key("stats").Style(style.Gap(20)).Children(func() {
				stat(c, i18n.T(c, "metrics_download"), func() string { return networkRate(c, sample(), true) }, totalDown, t.download)
				stat(c, i18n.T(c, "metrics_upload"), func() string { return networkRate(c, sample(), false) }, totalUp, t.upload)
			})
		})
		areaChart(c, 96, i18n.T(c, "metrics_network"), func() plot { return networkPlot(c, sample(), t, true) })
	})
}

func networkRate(c *ui.Context, m *Metrics, download bool) string {
	if m.Interval <= 0 {
		return dash
	}
	n := m.Transmitted
	if download {
		n = m.Received
	}
	return rate(c, float64(n)/m.Interval.Seconds())
}

func networkPlot(c *ui.Context, m *Metrics, t tones, axes bool) plot {
	var received, sent []float64
	for _, point := range m.History {
		received, sent = append(received, point.Received), append(sent, point.Transmitted)
	}
	top := ceiling(received, sent)
	data := plot{top: top, read: rates(c, m.History), all: []series{{received, t.download, i18n.T(c, "metrics_download")}, {sent, t.upload, i18n.T(c, "metrics_upload")}}}
	if axes {
		data.left = rateTicks(top)
	}
	return data
}

// diskCard is the chosen volume's transfers: its mount, the write and read
// rates, then both over the last minute. The storage card chooses the
// volume.
func diskCard(c *ui.Context, s *State, h *Host, sample func() *Metrics, t tones) {
	panel(c, "disk", true, func() {
		type selection struct {
			mount string
			ok    bool
		}
		volume := func() Disk { d, _ := sample().Volume(s.disk.Get()); return d }
		current := ui.NewMemo(func() selection { d, ok := sample().Volume(s.disk.Get()); return selection{d.Mount, ok} })
		ui.Dynamic(func() {
			p := theme.Of(c)
			d := current.Get()
			ui.Row().Key("head").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				title(c, i18n.T(c, "metrics_disks")).Style(style.Grow(1))
				if d.ok {
					kit.Tag(c, d.mount)
				}
			})
			if !d.ok {
				ui.Text(func() string { return i18n.T(c, "metrics_no_disks") }).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
				return
			}
			ui.Row().Key("stats").Style(style.Gap(20)).Children(func() {
				stat(c, i18n.T(c, "host_disk_write"), func() string { return transfer(c, h, volume().Written) }, nil, t.write)
				stat(c, i18n.T(c, "host_disk_read"), func() string { return transfer(c, h, volume().ReadBytes) }, nil, t.read)
			})
		})
		label := i18n.T(c, "metrics_disks")
		ui.Show(func() bool { return len(sample().Disks) > 0 }, func() {
			areaChart(c, 96, label, func() plot {
				m := sample()
				d, _ := m.Volume(s.disk.Get())
				var read, written []float64
				for _, point := range m.History {
					v, sampled := point.Disks[d.Mount]
					if !sampled {
						v = [2]float64{math.NaN(), math.NaN()}
					}
					read, written = append(read, v[0]), append(written, v[1])
				}
				top := ceiling(read, written)
				return plot{top: top, left: rateTicks(top), read: rates(c, m.History), all: []series{{written, t.write, i18n.T(c, "host_disk_write")}, {read, t.read, i18n.T(c, "host_disk_read")}}}
			})
		})
	})
}

// storageCard is the host's volumes: each a tile of
// its mount, file system, used of total and how full it is over a MyGo
// progress bar, with its read and write beside the mount. A tile chooses
// the volume the disk card follows.
func storageCard(c *ui.Context, s *State, h *Host, sample func() *Metrics, t tones) {
	p := theme.Of(c)
	type volume struct {
		mount    string
		index    int
		selected bool
	}
	volumes := ui.NewMemoFunc(func() []volume {
		m := sample()
		chosen, _ := m.Volume(s.disk.Get())
		items := make([]volume, len(m.Disks))
		for i, d := range m.Disks {
			items[i] = volume{d.Mount, i, d.Mount == chosen.Mount}
		}
		return items
	}, slices.Equal[[]volume])
	panel(c, "storage", false, func() {
		ui.Row().Key("head").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			title(c, i18n.T(c, "host_storage")).Style(style.Grow(1))
			ui.Text(func() string { return i18n.T(c, "host_partition_count", "count", len(volumes.Get())) }).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
		})
		ui.Show(func() bool { return len(volumes.Get()) == 0 }, func() {
			ui.Text(func() string { return i18n.T(c, "metrics_no_disks") }).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
		}, func() {
			ui.Row().Key("volumes").Style(style.Wrap(true), style.Gap(8), style.Align(style.Stretch)).Children(func() {
				ui.For(volumes.Get, func(v volume) string { return v.mount }, func(v volume) {
					disk := ui.NewMemo(func() Disk {
						if ds := sample().Disks; v.index < len(ds) && ds[v.index].Mount == v.mount {
							return ds[v.index]
						}
						return Disk{}
					})
					detail := ui.NewMemo(func() string {
						d := disk.Get()
						used, percent := d.Used()
						return fmt.Sprintf("%s  %s / %s  %d%%", d.FileSystem, Bytes(float64(used)), Bytes(float64(d.Total)), int(math.Round(percent)))
					})
					percent := func() float64 { _, pct := disk.Get().Used(); return pct }
					tile := kit.GhostLook(c, ui.ButtonBase().Key(v.mount).Label(v.mount).Description(detail).Selected(v.selected), v.selected).
						Style(style.Grow(1), style.Shrink(1), style.Basis(400), style.MinWidth(0), style.Padding(12, 14), style.Justify(style.Start))
					tile.Children(func() {
						ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
							ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
								ui.Text(v.mount).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
								ui.Text(func() string {
									d := disk.Get()
									return i18n.T(c, "host_read_short") + " " + transfer(c, h, d.ReadBytes) + "  " + i18n.T(c, "host_write_short") + " " + transfer(c, h, d.Written)
								}).
									Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
							})
							ui.Text(detail).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(p.MutedForeground))
							ui.ProgressBar(func() float64 { return percent() / 100 }).Key("capacity").Style(style.Width(style.Fill), style.Height(4)).Label(v.mount).Style(style.TextColor(func() style.Color { return t.capacity(percent()) }))
						})
					}).OnClick(func() { s.disk.Set(v.mount) })
				})
			})
		})
	})
}
