package host

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// State is the page's UI state: its dialogs and their drafts, and the
// monitor's choices.
type State struct {
	changes                      *ui.Signal[uint64]
	updating, revoking, portOpen *ui.Signal[bool]
	ports                        *portForm
	disk, gpu, query             *ui.Signal[string]
	sort                         *ui.Signal[ui.SortOrder]
	stop                         processStop
	detail                       Process
	detailed                     *ui.Signal[bool]
	// The failures toasted already, so a redraw does not repeat them.
	failed, metricsFailed, runtimeFailed string
}

// The shell keeps one zero-value State per host, including before Page mounts.
func (s *State) init() {
	if s.changes != nil {
		return
	}
	s.changes = ui.NewSignal(uint64(0))
	s.updating, s.revoking, s.portOpen = ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	s.disk, s.gpu, s.query = ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	s.sort = ui.NewSignal(ui.SortOrder{Column: "cpu", Descending: true})
	s.stop.open, s.detailed = ui.NewSignal(false), ui.NewSignal(false)
}

// Refresh publishes changes to the mounted Host on the UI thread. Call it
// after applying a sample or changing runtime, update or port data in place.
// Page and MetricsPanel can observe the same host without remounting either.
func (s *State) Refresh() {
	if s.changes != nil {
		s.changes.Set(s.changes.Peek() + 1)
	}
}

// Page is the host's page, as the reference's live host page
// (live/host.rs): the header with the platform, the status, the uptimes and
// the forwards, then the monitor, 1040 wide at most
// and centered, 14 apart. It has neither a projects section nor a runtime
// section (AGENTS.md, Removed UI): projects are added from the sidebar, and the
// header's line names the two versions.
func Page(c *ui.Context, s *State, h *Host, act Actions) {
	if h == nil {
		return
	}
	s.init()
	ui.ScrollView().Key("host-"+h.ID).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Key("content").Style(style.Width(style.Fill), style.MaxWidth(Width), style.AlignSelf(style.Center), style.Padding(24), style.Gap(sectionGap)).Children(func() {
			ui.Dynamic(func() { header(c, s, h, act) })
			if h.Live && act.MonitorDenied {
				kit.Alert(c, "monitor-denied", kit.Caution, i18n.T(c, "metrics_title")+": "+i18n.T(c, "permission_required"), nil)
			} else if !act.HideDeviceMetrics {
				ui.Dynamic(func() { monitor(c, s, h, act) })
			}
		})
	})
	ui.Watch(func() string { s.changes.Get(); return h.Runtime.Error }, func(_, _ string) { s.report(c, h) })
	updateDialog(c, s, h, act)
	portDialogs(c, s, h, act)
	revokeDialog(c, s, h, act)
	if !act.HideDeviceMetrics {
		processDialogs(c, s, h, act)
	}
	if act.Dialogs != nil {
		act.Dialogs(c)
	}
}

// header is the host's logo in a round tile, its name beside its status and
// its platform and versions under them, then the computer's and Sailry's
// uptimes and the processes' count, its port forwards, and Update for a host
// updated from here. The platform and the versions show here alone. A live host
// shows its connection status; the preview shows its note. It has no Remove pairing
// button: the host page's More menu asks for it.
func header(c *ui.Context, s *State, h *Host, act Actions) {
	p := theme.Of(c)
	ui.Row().Key("header").Style(style.Wrap(true), style.GapX(16), style.GapY(12), style.Align(style.Center)).Children(func() {
		ui.Row().Key("identity").Style(style.Grow(1), style.Shrink(1), style.Basis(300), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Row().Key("logo").Style(style.Size(44, 44), style.Shrink(0), style.Radius(22), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Secondary)).Children(func() {
				ui.Icon(func() *ui.SVG { s.changes.Get(); return icons.Platform(h.OS) }).Style(style.FontSize(20), style.TextColor(p.SecondaryForeground))
			})
			ui.Column().Key("name").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Text(func() string { s.changes.Get(); return h.label(c, h.Name) }).Style(style.FontSize(kit.PageTitleFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					if h.plain(c) {
						crychic.ConnectionStatus(c, func() crychic.Connection { s.changes.Get(); return h.Connection() })
					}
				})
				if !h.plain(c) {
					ui.Text(i18n.T(c, "workspace_host_status")).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
				}
				tags := ui.NewMemoFunc(func() []string {
					s.changes.Get()
					return h.detail(c)
				}, slices.Equal)
				ui.Dynamic(func() { kit.Tags(c, tags.Get()...) })
			})
		})
		ui.Row().Key("facts").Style(style.Wrap(true), style.GapX(24), style.GapY(8), style.Align(style.Center)).Children(func() {
			if !act.HideDeviceMetrics {
				headerFact(c, i18n.T(c, "host_uptime"), func() string { s.changes.Get(); return uptime(c, h.Runtime.Uptime) })
				headerFact(c, i18n.T(c, "host_node_uptime"), func() string { s.changes.Get(); return uptime(c, h.Runtime.NodeUptime) })
				headerFact(c, i18n.T(c, "metrics_processes"), func() string {
					s.changes.Get()
					if h.Metrics != nil && h.Metrics.ProcessCount >= 0 && h.MetricsError == "" {
						return strconv.Itoa(h.Metrics.ProcessCount)
					}
					return dash
				})
			}
			ui.Row().Key("actions").Style(style.Gap(8), style.Wrap(true), style.Justify(style.End)).Children(func() {
				portsHeader(c, s, h, act)
				// The header offers the update only once there is one to
				// follow; More checks for one at any time.
				ui.Show(func() bool { s.changes.Get(); return h.Update != nil && h.Update.Pending() }, func() {
					ui.Dynamic(func() {
						kit.IconButton(c, icons.ArrowUp, i18n.T(c, "host_update"), 28, false).
							OnClick(func() { s.OpenUpdate(h) }).
							DrawOver(func(pt *ui.Painter, r ui.Rect) {
								pt.Fill(ui.Rect{X: r.X + r.W - 8, Y: r.Y + 3, W: 6, H: 6}, theme.Of(c).Danger, 3)
							})
					})
				})
			})
		})
	})
}

// headerFact is a fact of the header: the muted label over its value in
// the code font.
func headerFact(c *ui.Context, label string, value func() string) {
	p := theme.Of(c)
	ui.Column().Key(label).Style(style.Gap(2)).Children(func() {
		ui.Text(label).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
		ui.Text(value).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true)).Label(value)
	})
}
