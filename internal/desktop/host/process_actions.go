package host

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// processStop is the request to end a process that waits for its
// confirmation: the process as the menu was opened on it.
type processStop struct {
	open    *ui.Signal[bool]
	process Process
	force   bool
}

// processMenu fills a process row's right-click menu, the system's own, as
// the reference's (live/host/process_actions.rs): its details, its PID and
// name to the clipboard, then End process and Force quit, which ask before
// they send. A Windows host has no request to end, only the forced stop.
// The two are disabled for a process that cannot be ended, while a request
// runs, and on a host whose window cannot send one.
func (s *State) processMenu(c *ui.Context, m *ui.Menu, h *Host, x Process, act Actions) {
	m.Item(i18n.T(c, "host_process_details")).OnClick(func() { s.detail = x; s.detailed.Set(true) })
	m.Item(i18n.T(c, "host_process_copy_pid")).Disabled(x.PID == 0).OnClick(func() { c.WriteClipboard(strconv.FormatUint(uint64(x.PID), 10)) })
	m.Item(i18n.T(c, "host_process_copy_name")).OnClick(func() { c.WriteClipboard(x.Name) })
	m.Separator()
	blocked := act.StopProcess == nil || h.Stopping || !x.Stoppable()
	ask := func(force bool) {
		if blocked || h.Stopping {
			return
		}
		s.stop.process, s.stop.force = x, force
		s.stop.open.Set(true)
	}
	if h.OS != "windows" {
		m.Item(i18n.T(c, "host_process_stop")).Disabled(blocked).OnClick(func() { ask(false) })
	}
	m.Item(i18n.T(c, "host_process_force_stop")).Disabled(blocked).OnClick(func() { ask(true) })
}

// processDialogs are the process menu's dialogs: the details, and the
// confirmation of End process and Force quit, which names the process and
// what follows once and sends the request on its action
// (Actions.StopProcess). The request's outcome is the window's toast.
func processDialogs(c *ui.Context, s *State, h *Host, act Actions) {
	ui.Watch(func() bool { s.changes.Get(); return s.stop.open.Get() && (act.StopProcess == nil || h.Stopping) }, func(blocked, _ bool) {
		if blocked {
			s.stop.open.Set(false)
		}
	})
	kit.Confirm(c, s.stop.open, func() kit.Confirmation {
		title, consequence := "host_process_stop", "host_process_stop_confirm"
		if s.stop.force {
			title, consequence = "host_process_force_stop", "host_process_force_confirm"
		}
		x := s.stop.process
		message := x.Name + " · PID " + strconv.FormatUint(uint64(x.PID), 10) + "\n" + i18n.T(c, consequence)
		label := i18n.T(c, title)
		return kit.Confirmation{Title: label, Message: message, Buttons: []string{i18n.T(c, "settings_cancel"), label}, Default: 1}
	}, func(answer int) {
		if answer == 1 && act.StopProcess != nil && !h.Stopping {
			act.StopProcess(s.stop.process, s.stop.force)
		}
	})
	size := c.Size()
	kit.Dialog(c, s.detailed, func(panel ui.Element) {
		muted := func() style.Color { return theme.Of(c).MutedForeground }
		value := func() style.Color { return theme.Of(c).PopoverForeground }
		title := func() string { return i18n.T(c, "host_process_details") }
		x := s.detail
		pid := dash
		if x.PID != 0 {
			pid = strconv.FormatUint(uint64(x.PID), 10)
		}
		panel.Key("process-details").Label(title).Style(style.Width(func() float32 { return max(0, min(420, size.Get().Width-48)) }))
		ui.Dynamic(func() { kit.DialogHeader(c, title()) })
		ui.Column().Key("facts").Style(style.Gap(6)).Children(func() {
			for _, f := range []Fact{
				{"host_process_name", x.Name}, {"host_pid", pid},
				{"metrics_cpu", orDash(Percent(x.CPU))}, {"metrics_memory", orDash(Bytes(float64(x.Memory)))},
			} {
				ui.Row().Key(f.Label).Style(style.Gap(12), style.Align(style.Start)).Children(func() {
					ui.Text(func() string { return i18n.T(c, f.Label) }).Style(style.FontSize(kit.RowFont), style.Width(96), style.Shrink(0), style.TextColor(muted))
					ui.Text(f.Value).Style(style.FontSize(kit.RowFont), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Selectable().Style(style.TextColor(value))
				})
			}
		})
	})
}
