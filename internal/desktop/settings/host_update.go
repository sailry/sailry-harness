package settings

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

type hostUpdateConfirmation struct {
	title, message, cancel, action string
	expected                       HostUpdateRow
}

func (m *Model) hostUpdate(d viewmodel.Device) HostUpdateRow {
	a := m.ConnectionActions
	if a == nil || a.HostUpdate == nil || !d.Execution || d.Controller || d.Local || d.ID == "" || m.pairing.Status.Revoking[d.ID] {
		return HostUpdateRow{}
	}
	return a.HostUpdate(d.ID)
}

// HostUpdateVersion is the release badge for an executor. Keep the reported
// release when the update adapter has not learned the installed version yet.
func (m *Model) HostUpdateVersion(c *ui.Context, d viewmodel.Device) string {
	r := m.hostUpdate(d)
	if r.Current == "" {
		r.Current = d.Version
	}
	if r.Phase != "" && r.Target != "" && r.Target != r.Current {
		return r.versions(c)
	}
	if r.Current != "" {
		return i18n.T(c, "app") + " " + r.Current
	}
	return ""
}

func (r HostUpdateRow) versions(c *ui.Context) string {
	current := r.Current
	if current == "" {
		current = i18n.T(c, "host_unknown")
	}
	if r.Target != "" && r.Target != current {
		return i18n.T(c, "update_versions", "current", current, "target", r.Target)
	}
	return i18n.T(c, "update_version", "current", current)
}

func (r HostUpdateRow) updateAction() string {
	if r.Busy {
		return "host_update_when_idle"
	}
	if r.Phase == "retry" {
		return "live_update_retry"
	}
	return "host_update"
}

func (r HostUpdateRow) canCheck() bool {
	switch r.Phase {
	case "idle", "current", "success", "failed", "available", "retry":
		return !r.Offline
	}
	return false
}

// CheckHostsButton belongs in the executors group header, not the phone group.
func (m *Model) CheckHostsButton(c *ui.Context) {
	type availability struct{ visible, enabled, checking bool }
	state := ui.NewMemo(func() availability {
		m.observe()
		a := m.ConnectionActions
		if a == nil || a.CheckHosts == nil || a.HostUpdate == nil {
			return availability{}
		}
		v := availability{visible: true}
		for _, d := range m.Devices {
			r := m.hostUpdate(d)
			v.enabled = v.enabled || r.canCheck()
			v.checking = v.checking || r.Phase == "checking"
		}
		return v
	})
	ui.Dynamic(func() {
		v := state.Get()
		if !v.visible {
			return
		}
		label := i18n.T(c, "host_update_check_all")
		if v.checking {
			b := kit.BusyAction(c, label).Key("check-hosts").Style(style.Size(32, 32))
			kit.Tooltip(c, b, i18n.T(c, "live_update_checking"))
			return
		}
		b := ui.ButtonBase().Key("check-hosts").Disabled(!v.enabled)
		kit.IconLook(c, b, icons.Reload, label, "", 32, false).OnClick(func() {
			if a := m.ConnectionActions; a != nil && a.CheckHosts != nil {
				a.CheckHosts()
			}
		})
	})
}

// HostUpdateButton is a sibling of the device menu, outside the details trigger.
func (m *Model) HostUpdateButton(c *ui.Context, d viewmodel.Device) {
	var until time.Time
	pending := ui.NewSignal(hostUpdateConfirmation{})
	expired := ui.NewSignal(false)
	type display struct {
		row       HostUpdateRow
		available bool
	}
	state := ui.NewMemo(func() display {
		m.observe()
		return display{m.hostUpdate(d), m.ConnectionActions != nil && m.ConnectionActions.RunHostUpdate != nil}
	})
	ui.Dynamic(func() {
		v := state.Get()
		expired.Get()
		m.hostButton(c, d, v.row, v.available, &until, expired, pending)
	})
	ui.DynamicOn(pending.Get, func(prompt hostUpdateConfirmation) {
		if prompt.expected.Phase != "" {
			m.confirmHostUpdate(c, d.ID, prompt, pending)
		}
	})
}
func (m *Model) hostButton(c *ui.Context, d viewmodel.Device, r HostUpdateRow, available bool, until *time.Time, expired *ui.Signal[bool], pending *ui.Signal[hostUpdateConfirmation]) {
	if r.Phase == "" {
		return
	}
	b := ui.ButtonBase().Key("host-update-"+d.ID).Style(style.Size(32, 32), style.Shrink(0))
	p := theme.Of(c)
	icon, ink := icons.ArrowUp, p.MutedForeground
	status, action := "", "live_update_idle"
	progress := false
	// Keep the feedback local to this row even if the adapter retains success.

	if r.Phase != "success" {
		*until = time.Time{}
	}
	switch r.Phase {
	case "idle":
	case "current":
		status = "live_update_current"
	case "success":
		status = "live_update_current"
		if until.IsZero() {
			*until = c.Now().Add(3 * time.Second)
		}
		if remaining := until.Sub(c.Now()); remaining > 0 {
			ui.OnCleanup(c.After(remaining, func() { expired.Set(!expired.Peek()) }))
			status, icon, ink = "host_updated", icons.Check, p.Success
		}
	case "available":
		status, action, ink = "live_update_available", r.updateAction(), p.Primary
	case "retry", "failed":
		status, icon, ink = "live_update_failed", icons.TriangleAlert, p.Danger
		if r.Phase == "retry" {
			action = r.updateAction()
		}
	case "unsupported":
		status = "host_update_unsupported"
	case "waiting":
		status, action, icon, ink = "host_update_waiting", "host_update_cancel_wait", icons.Clock, p.Warning
	case "checking", "applying", "reconnecting":
		progress = true
		action = "live_update_checking"
		if r.Phase == "applying" {
			action = "live_update_applying"
		} else if r.Phase == "reconnecting" {
			action = "chat_reconnecting"
		}
		if _, ok := i18n.Lookup(c, r.Stage); ok {
			action = r.Stage
		}
	default:
		action = "live_update_unavailable"
	}
	disabled := (!r.canCheck() && r.Phase != "waiting") || !available
	if disabled && !progress {
		ink = p.MutedForeground
		action = "live_update_unavailable"
	}
	label := i18n.T(c, action)
	name := d.Name
	if name == "" {
		name = d.ID
	}
	tip := []string{label + " — " + name}
	if r.Offline {
		tip = append(tip, i18n.T(c, "connections_offline"))
	}
	if errText, ok := i18n.Lookup(c, r.Error); ok && r.Phase != "unsupported" {
		tip = append(tip, errText)
	} else if status != "" {
		tip = append(tip, i18n.T(c, status))
	}
	shown := r
	if shown.Current == "" {
		shown.Current = d.Version
	}
	tip = append(tip, shown.versions(c))
	kit.GhostLook(c, b.Label(label).Disabled(disabled).Busy(progress), false).Children(func() {
		if progress {
			kit.Busy(c)
		} else {
			ui.Icon(icon).Style(style.FontSize(kit.IconFont), style.TextColor(ink)).PassThrough(true)
		}
	})
	kit.Tooltip(c, b, strings.Join(tip, "\n"))

	if !disabled {
		b.OnClick(func() {
			if pending.Peek().expected.Phase != "" {
				return
			}
			if r.Phase == "available" || r.Phase == "retry" {
				message := "host_update_confirm"
				if r.Busy {
					message = "host_update_confirm_busy"
				}
				pending.Set(hostUpdateConfirmation{
					title:   i18n.T(c, "host_update") + " — " + name,
					message: shown.versions(c) + "\n" + i18n.T(c, message),
					cancel:  i18n.T(c, "settings_cancel"), action: i18n.T(c, r.updateAction()), expected: r,
				})
				return
			}
			m.runHostUpdate(c, d.ID, r)
		})
	}

}

func (m *Model) runHostUpdate(c *ui.Context, id string, expected HostUpdateRow) {
	key := "update_target_changed"
	for _, d := range m.Devices {
		if d.ID != id {
			continue
		}
		now := m.hostUpdate(d)
		if now == expected && m.ConnectionActions.RunHostUpdate != nil {
			m.ConnectionActions.RunHostUpdate(id, expected)
			return
		}
		if now.Target != "" && now.Target != expected.Target {
			key = "host_update_target_changed"
		}
		break
	}
	kit.Toast(c, kit.Conflict, i18n.T(c, key))
}

// Keep the original prompt stable until the user answers, then revalidate it.
func (m *Model) confirmHostUpdate(c *ui.Context, id string, pending hostUpdateConfirmation, request *ui.Signal[hostUpdateConfirmation]) {
	r := pending.expected
	kit.AlertDialog(c, ui.NewSignal(true), pending.title, pending.message, func(answer int) {
		request.Set(hostUpdateConfirmation{})
		if answer == 1 {
			m.runHostUpdate(c, id, r)
		}
	}, pending.cancel, pending.action)
}
