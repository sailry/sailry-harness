//go:build !mygo1

package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// Dialogs builds the sidebar's editor and confirmations independently of Navigation.
func Dialogs(c *ui.Context, s *State) { s.dialogs(c) }

func (s *State) dialogs(c *ui.Context) {
	s.editorDialog(c)
	if !s.confirm.open {
		return
	}
	answer := kit.AlertDialog(c.Key("confirm"), &s.confirm.open, s.confirm.title, s.confirm.message, i18n.T(c, "settings_cancel"), s.confirm.action)
	if answer < 0 {
		return
	}
	run := s.confirm.run
	s.confirm = confirm{}
	if answer == 1 {
		run()
	}
}
