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

// RefreshMetrics publishes only the footer sample, leaving navigation,
// dialogs and the current host button mounted.
func (s *State) RefreshMetrics() {
	if v := s.metricsRevision; v != nil {
		v.Set(v.Peek() + 1)
	}
}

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
		if s.metricsRevision != nil {
			s.metricsRevision.Get()
		}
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
					if s.metricsRevision != nil {
						s.metricsRevision.Get()
					}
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
				metricsRow(c, values.Get)
			}
			if current, ok := s.footerHost(); ok {
				s.hostButton(c, current, show.connected, show.known)
			}
		})
	})
}

func metricsRow(c *ui.Context, values func() [2]float64) {
	palette := theme.Of(c)
	ui.Row().Key("sidebar-metrics").Style(st.PaddingX(8), st.Gap(12)).Children(func() {
		for i, key := range []string{"metrics_cpu", "metrics_memory"} {
			value := ui.NewMemo(func() float64 { return values()[i] })
			text := ui.NewMemo(func() string {
				if v := value.Get(); v >= 0 {
					return fmt.Sprintf("%.0f%%", v)
				}
				return "—"
			})
			label := i18n.T(c, key)
			ui.Column().Key(key).Style(st.Grow(1), st.Shrink(1), st.MinWidth(0), st.Gap(4)).Children(func() {
				ui.Row().Style(st.Justify(st.SpaceBetween), st.Gap(4)).Children(func() {
					ui.Text(label).Style(st.FontSize(kit.RowFont), st.TextColor(palette.MutedForeground), st.SingleLine(true), st.Shrink(1), st.MinWidth(0), st.Ellipsis("…"))
					ui.Text(text.Get).Style(st.FontSize(kit.RowFont), st.TextColor(palette.MutedForeground), st.SingleLine(true), st.Shrink(0))
				})
				ui.ProgressBar(func() float64 { return max(value.Get(), 0) / 100 }).Key("progress").Style(st.Width(st.Fill), st.Height(3)).Label(func() string { return label + " " + text.Get() })
			})
		}
	})
}
