//go:build !mygo1

package host

import (
	"strconv"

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
	updating bool     // the update dialog
	revoking bool     // the Remove pairing confirmation
	ports    portForm // the new or edited forward dialog
	// disk is the volume the disk card follows, "" for the root; gpu the
	// accelerator the GPU card follows, "" for the first; query, sort and
	// processes are the processes' search, order and table.
	disk, gpu string
	query     string
	sort      ui.SortOrder
	processes ui.ListState
	// stop is the request to end a process that waits for its confirmation;
	// detail is the process whose details show while detailed.
	stop     processStop
	detail   Process
	detailed bool
	// The failures toasted already, so a redraw does not repeat them.
	failed, metricsFailed, runtimeFailed string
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
	ui.Scroll(c.Key("host-" + h.ID)).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c.Key("content")).FillWidth().MaxWidth(Width).Margin(0, ui.Auto).Padding(24).Gap(sectionGap).Children(func() {
			header(c, s, h, act)
			if h.Live && act.MonitorDenied {
				kit.Alert(c, "monitor-denied", kit.Caution, i18n.T(c, "metrics_title")+": "+i18n.T(c, "permission_required"), nil)
			} else if !act.HideDeviceMetrics {
				monitor(c, s, h, act)
			}
		})
	})
	s.report(c, h)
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
	ui.Row(c.Key("header")).Wrap().GapX(16).GapY(12).AlignItems(ui.Center).Children(func() {
		ui.Row(c.Key("identity")).Grow(1).Shrink(1).Basis(300).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("logo")).Size(44, 44).Shrink(0).Radius(22).Center().Background(p.Secondary).Children(func() {
				ui.Icon(c, icons.Platform(h.OS)).FontSize(20).TextColor(p.SecondaryForeground)
			})
			ui.Column(c.Key("name")).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, h.label(c, h.Name)).FontSize(kit.PageTitleFont).SingleLine().Shrink(1).MinWidth(0)
					if h.plain(c) {
						crychic.ConnectionStatus(c, h.Connection)
					}
				})
				if !h.plain(c) {
					ui.Text(c, i18n.T(c, "workspace_host_status")).FontSize(kit.CaptionFont).SingleLine().TextColor(p.MutedForeground)
				}
				kit.Tags(c.Key("platform"), h.detail(c)...)
			})
		})
		ui.Row(c.Key("facts")).Wrap().GapX(24).GapY(8).AlignItems(ui.Center).Children(func() {
			if !act.HideDeviceMetrics {
				processes := dash
				if h.Metrics != nil && h.Metrics.ProcessCount >= 0 && h.MetricsError == "" {
					processes = strconv.Itoa(h.Metrics.ProcessCount)
				}
				headerFact(c, i18n.T(c, "host_uptime"), uptime(c, h.Runtime.Uptime))
				headerFact(c, i18n.T(c, "host_node_uptime"), uptime(c, h.Runtime.NodeUptime))
				headerFact(c, i18n.T(c, "metrics_processes"), processes)
			}
			ui.Row(c.Key("actions")).Gap(8).Wrap().Justify(ui.End).Children(func() {
				portsHeader(c, s, h, act)
				// The header offers the update only once there is one to
				// follow; More checks for one at any time.
				if h.Update != nil && h.Update.Pending() {
					p := theme.Of(c)
					kit.IconButton(c.Key("update"), icons.ArrowUp, i18n.T(c, "host_update"), 28, false).
						OnClick(func() { s.updating = true }).
						DrawOver(func(pt *ui.Painter, r ui.Rect) {
							pt.Fill(ui.Rect{X: r.X + r.W - 8, Y: r.Y + 3, W: 6, H: 6}, p.Danger, 3)
						})
				}
			})
		})
	})
}

// headerFact is a fact of the header: the muted label over its value in
// the code font.
func headerFact(c *ui.Context, label, value string) {
	p := theme.Of(c)
	ui.Column(c.Key(label)).Gap(2).Children(func() {
		ui.Text(c, label).FontSize(kit.CaptionFont).SingleLine().TextColor(p.MutedForeground)
		ui.Text(c, value).FontSize(kit.RowFont).Font("monospace").SingleLine().Label(value)
	})
}

// small is Kit's small button with an icon and a label: ghost, or
// outline when outline is set (Button::small).
func small(c *ui.Context, key any, icon *ui.SVG, label string, disabled, outline bool) ui.Element {
	p := theme.Of(c)
	b := kit.GhostLook(c, ui.ButtonBase(c.Key(key)).Label(label).Disabled(disabled), false).Height(28).PaddingX(8).Gap(6)
	if outline {
		b.Border(1, p.Border).Background(p.ButtonSecondary)
		if b.Hovered() {
			b.Background(p.ButtonSecondaryHover)
		}
	}
	if disabled {
		b.Opacity(0.5)
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(14)
		}
		if label != "" {
			ui.Text(c, label).FontSize(kit.RowFont).SingleLine()
		}
	})
}
