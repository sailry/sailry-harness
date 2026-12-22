package host

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// processPanel is the host's busiest processes, as the reference's
// (live/host/monitor.rs, processes.rs): Kit's toolbar with the count of
// every process and a search, a note when the sample lists fewer than run,
// then MyGo's table in Kit's table look (kit.TableFrame: the frame, the
// filled header, compact separated rows, as a package's tables) of the
// name, the processor's load over the last minute, the memory and the PID,
// the three figures at the end of their columns, sorted by a click on a
// header and by the load at first. A row is its process (its PID and start), so the system's menu a
// right-click opens on it (processMenu) acts on that process however the
// samples sort the rows meanwhile, and the table stays where it is scrolled.
// The table is built under the neutral theme: nothing in it draws the
// accent.
func processPanel(c *ui.Context, s *State, h *Host, sample func() *Metrics, t tones, act Actions) {
	rows := ui.NewMemoFunc(func() []Process {
		m := sample()
		named := make([]Process, len(m.Processes))
		for i, x := range m.Processes {
			x.Name = h.label(c, x.Name)
			named[i] = x
		}
		order := s.sort.Get()
		return SortProcesses(named, s.query.Get(), order.Column, order.Descending)
	}, nil)
	label := i18n.T(c, "metrics_processes")
	panel(c, "processes", false, func() {
		// Kit's count is a value, not a binding. Keep its search control outside
		// the changing heading so a process starting cannot interrupt typing.
		ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.DynamicOn(func() int {
					m := sample()
					if m.ProcessCount >= 0 {
						return m.ProcessCount
					}
					return len(m.Processes)
				}, func(total int) {
					kit.Toolbar(c, label, total, nil, "", nil)
				})
			})
			search := i18n.T(c, "host_process_search")
			ui.SearchField(s.query).Placeholder(search).Element.Key("search").Label(search).Style(style.Width(220))
		})
		ui.Show(func() bool { m := sample(); return m.ProcessCount > len(m.Processes) && len(m.Processes) > 0 }, func() {
			ui.Text(func() string { return i18n.T(c, "host_process_limited") }).Key("limited").Style(style.FontSize(kit.CaptionFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
		})
		columns := []ui.TableColumn{
			{Title: i18n.T(c, "host_process_name"), ID: "name", MinWidth: 160, Sortable: true},
			{Title: i18n.T(c, "metrics_cpu"), ID: "cpu", Width: 200, Align: style.End, Sortable: true},
			{Title: i18n.T(c, "metrics_memory"), ID: "memory", Width: 120, Align: style.End, Sortable: true},
			{Title: i18n.T(c, "host_pid"), ID: "pid", Width: 72, Align: style.End, Sortable: true},
		}

		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			empty := ui.NewMemo(func() string {
				if len(sample().Processes) > 0 {
					return "host_process_no_matches"
				}
				return "host_process_empty"
			})
			ui.Dynamic(func() {
				kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, empty.Get()), Card: true})
			})
		}, func() {
			height := func() float32 { return min(processHeight, kit.TableHeight(c, len(rows.Get()), processRow)) }
			kit.TableFrame(c, ui.Column().Key("frame").Style(style.Width(style.Fill), style.Height(height))).Children(func() {
				ui.Themed(func() *ui.Theme { return theme.Neutral(c) }).Key("neutral").Style(style.Background(style.Transparent), style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
					ui.Table(rows.Get, Process.id, columns, func(x Process, col int) {
						ordered := rows.Peek()
						last := len(ordered) > 0 && ordered[len(ordered)-1].id() == x.id()
						processCell(c, t, x, col, last)
					}).Sort(s.sort).RowHeight(processRow).KeepOffset(true).CellMenu(func(menu *ui.Menu, x Process, _ int) {
						s.processMenu(c, menu, h, x, act)
					}).Style(style.Size(style.Fill)).Label(label)
				})
			})
		})
	})
}

// The name and memory are plain text. Only CPU retains a sparkline.
func processCell(c *ui.Context, t tones, x Process, col int, last bool) {
	// A fixed-height Table stretches its child across the padding too. Center
	// Kit's content box so its separator lands inside the clipped row.
	cell := kit.TableCell(c, processRow, last).Style(style.AlignSelf(style.Center))
	if col > 0 {
		cell.Style(style.Align(style.End))
	}
	cell.Children(func() {
		switch col {
		case 0:
			ui.Text(x.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
		case 1:
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				top := 100.0
				for _, v := range x.History {
					if !math.IsNaN(v) {
						top = max(top, v)
					}
				}
				sparkline(c, x.History, top, t.cpu, 96, 20)
				ui.Text(orDash(Percent(x.CPU))).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.MinWidth(48), style.TextAlign(style.End))
			})
		case 2:
			ui.Text(orDash(Bytes(float64(x.Memory)))).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true))
		case 3:
			pid := dash
			if x.PID != 0 {
				pid = strconv.FormatUint(uint64(x.PID), 10)
			}
			ui.Text(pid).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
		}
	})
}

// processSkeleton holds the processes table's place until the first sample
// in the table's look: the frame, the filled 32 DIP head and four separated
// rows, each of three blocks and one at the end.
func processSkeleton(c *ui.Context) {
	p := theme.Of(c)
	block := func(w float32) { kit.Skeleton(c, kit.SkeletonProps{Width: w, Height: 16}) }
	ui.Column().Key("process-skeleton").Style(style.Width(style.Fill)).Busy(true).Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.Radius), style.Overflow(style.Clip)).Children(func() {
		for i := range 5 {
			r := ui.Row().Key(i).Style(style.Height(processRow), style.PaddingX(12), style.Gap(12), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.SpaceBetween))
			if i == 0 {
				r.Style(style.Height(32), style.Background(p.Muted))
			} else {
				r.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border))
			}
			r.Children(func() {
				ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(12), style.Overflow(style.Clip)).Children(func() {
					block(96)
					block(192)
					block(64)
				})
				block(96)
			})
		}
	})
}
