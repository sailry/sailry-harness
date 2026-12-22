package sidebar

import (
	"fmt"
	"math"
	"slices"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The current host stays below the scrolling navigation and optional metrics.
func (s *State) footer(c *ui.Context) {
	type host struct {
		id, name, platform string
		local              bool
	}
	type controls struct {
		id                                                   string
		selected, manage, metrics, hasHost, connected, known bool
	}
	type layout struct {
		controls
		hosts []host
	}
	state := ui.NewMemoFunc(func() layout {
		s.revision.Get()
		if s.HideHosts {
			return layout{}
		}
		current, ok := s.footerHost()
		result := layout{controls: controls{id: current.ID, selected: current.ID == s.SelectedHost, manage: s.ManageHosts != nil, metrics: s.Metrics != nil, hasHost: ok}}
		if ok {
			if s.HostConnection != nil {
				result.connected, result.known = s.HostConnection(current.ID)
			}
			for _, h := range s.Data.Workspace.Hosts {
				result.hosts = append(result.hosts, host{h.ID, h.Name, h.Platform, h.Local})
			}
		}
		return result
	}, func(a, b layout) bool {
		return a.controls == b.controls && slices.Equal(a.hosts, b.hosts)
	})
	ui.Dynamic(func() {
		show := state.Get()
		if !show.hasHost && !show.metrics {
			return
		}
		ui.Column().Key("sidebar-footer").Style(st.Width(st.Fill), st.Shrink(0), st.Padding(8, 10, 10, 10), st.Gap(8)).Children(func() {
			if show.metrics {
				values := ui.NewMemo(func() [2]float64 {
					s.revision.Get()
					v := [2]float64{-1, -1}
					if m := s.Metrics; m != nil {
						for i, p := range []*float64{m.CPU, m.Memory} {
							if p != nil && !math.IsNaN(*p) && !math.IsInf(*p, 0) {
								v[i] = min(max(*p, 0), 100)
							}
						}
					}
					return v
				})
				ui.Dynamic(func() { metricsRow(c, values.Get()) })
			}
			if current, ok := s.footerHost(); ok {
				s.hostButton(c, current, show.connected, show.known)
			}
		})
	})
}

func metricsRow(c *ui.Context, values [2]float64) {
	palette := theme.Of(c)
	ui.Row().Key("sidebar-metrics").Style(st.PaddingX(8), st.Gap(12)).Children(func() {
		for i, key := range []string{"metrics_cpu", "metrics_memory"} {
			value, text := float64(0), "—"
			if values[i] >= 0 {
				value = values[i]
				text = fmt.Sprintf("%.0f%%", value)
			}
			label := i18n.T(c, key)
			ui.Column().Key(key).Style(st.Grow(1), st.Shrink(1), st.MinWidth(0), st.Gap(4)).Children(func() {
				ui.Row().Style(st.Justify(st.SpaceBetween), st.Gap(4)).Children(func() {
					ui.Text(label).Style(st.FontSize(kit.RowFont), st.TextColor(palette.MutedForeground), st.SingleLine(true), st.Shrink(1), st.MinWidth(0), st.Ellipsis("…"))
					ui.Text(text).Style(st.FontSize(kit.RowFont), st.TextColor(palette.MutedForeground), st.SingleLine(true), st.Shrink(0))
				})
				ui.ProgressBar(value/100).Key("progress").Style(st.Width(st.Fill), st.Height(3)).Label(label + " " + text)
			})
		}
	})
}
