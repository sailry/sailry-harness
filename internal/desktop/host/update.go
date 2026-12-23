package host

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// updateDialog is the host's update, 480 wide in three parts: the title over
// the preview's note; the state, its headline over the versions and the note
// of an unavailable update, then the progress; and Close and the phase's
// action. A failure toasts its detail.
func updateDialog(c *ui.Context, s *State, h *Host, act Actions) {
	size := c.Size()
	kit.Dialog(c, s.updating, func(panel ui.Element) {
		title := func() string { return i18n.T(c, "host_update") }
		panel.Key("host-update").Label(title).Style(style.Width(func() float32 { return max(0, min(480, size.Get().Width-48)) }))
		ui.Dynamic(func() { kit.DialogHeader(c, title()) })
		// Unrelated monitor samples must not replace a pressed update action.
		type status struct {
			available bool
			update    Update
		}
		current := ui.NewMemo(func() status {
			s.changes.Get()
			if h.Update == nil {
				return status{}
			}
			return status{true, *h.Update}
		})
		ui.ScrollView().Key("status").Style(style.MaxHeight(func() float32 { return min(max(size.Get().Height-300, 80), 300) }), style.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				p := theme.Of(c)
				st := current.Get()
				u := st.update
				if !st.available {
					ui.Text(i18n.T(c, "update_target_changed")).Style(style.FontSize(kit.RowFont))
					return
				}
				headline := u.Headline()
				if h.plain(c) {
					headline = "live_" + headline
				}
				current := u.Current
				if current == "" {
					current = i18n.T(c, "host_unknown")
				}
				versions := i18n.T(c, "update_version", "current", current)
				if u.Target != "" && u.Target != u.Current {
					versions = i18n.T(c, "update_versions", "current", current, "target", u.Target)
				}
				ui.Column().Key("state").Style(style.Gap(4)).Children(func() {
					ui.Text(i18n.T(c, headline)).Style(style.FontSize(kit.RowFont), style.TextColor(p.PopoverForeground))
					ui.Text(versions).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
					if u.Note != "" && (u.Phase == Idle || h.Live) {
						ui.Text(i18n.T(c, u.Note)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					}
				})
				if u.Progress >= 0 {
					ui.ProgressBar(float64(min(u.Progress, 100))/100).Key("progress").Style(style.Width(style.Fill), style.Height(4)).Label(title)
				}
			})
		})
		kit.DialogFooter(c, func() {
			ui.Dynamic(func() { kit.Secondary(c, i18n.T(c, "close")).OnClick(func() { s.updating.Set(false) }) })
			ui.Dynamic(func() {
				st := current.Get()
				if !st.available {
					return
				}
				expected := st.update
				if _, label, ok := expected.Primary(); ok {
					if h.plain(c) {
						label = "live_" + label
					}
					text := i18n.T(c, label)
					kit.Primary(c, text, false).Children(func() { ui.Text(text).Style(style.FontSize(kit.RowFont)) }).OnClick(func() {
						if act.Update != nil {
							act.Update(expected)
							if action, _, _ := expected.Primary(); action == Apply {
								s.updating.Set(false)
							}
							return
						}
						if h.Update != nil {
							h.Update.Advance(expected)
							s.Refresh()
						}
					})
				}
			})
		})
		ui.Watch(current.Get, func(st, _ status) {
			if !st.available {
				return
			}
			if !h.Live && st.update.Error != "" && st.update.Error != s.failed {
				kit.Error(c, title(), st.update.Error)
			}
			s.failed = st.update.Error
		})
	})
}

// OpenUpdate opens the host's update dialog, for a host updated from
// here.
func (s *State) OpenUpdate(h *Host) {
	if h != nil && h.Update != nil {
		s.init()
		s.updating.Set(true)
	}
}
