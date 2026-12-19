//go:build mygo1

package host

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// AskRevoke opens the pairing confirmation, even before the page mounts.
func (s *State) AskRevoke() { s.init(); s.revoking.Set(true) }

func revokeDialog(c *ui.Context, s *State, h *Host, act Actions) {
	ui.Watch(func() bool { s.changes.Get(); return s.revoking.Get() && (act.Revoke == nil || h.Revoking) }, func(blocked, _ bool) {
		if blocked {
			s.revoking.Set(false)
		}
	})
	kit.Confirm(c, s.revoking, func() kit.Confirmation {
		s.changes.Get()
		title := i18n.T(c, "live_revoke")
		return kit.Confirmation{Title: title, Message: i18n.T(c, "live_revoke_confirm", "name", h.label(c, h.Name)), Buttons: []string{i18n.T(c, "settings_cancel"), title}, Default: 1}
	}, func(answer int) {
		if answer == 1 && act.Revoke != nil && !h.Revoking {
			act.Revoke()
		}
	})
}
