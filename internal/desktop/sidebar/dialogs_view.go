package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// Dialogs belongs to the window overlay, independently of sidebar visibility.
func Dialogs(c *ui.Context, s *State) {
	s.editorDialog(c)
	open := ui.NewSignal(s.confirm.open)
	ui.Watch(func() bool { s.revision.Get(); return s.confirm.open }, func(on, _ bool) { open.Set(on) })
	kit.Confirm(c, open, func() kit.Confirmation {
		s.revision.Get()
		return kit.Confirmation{Title: s.confirm.title, Message: s.confirm.message, Buttons: []string{i18n.T(c, "settings_cancel"), s.confirm.action}, Default: 1, Cancel: 0}
	}, func(answer int) {
		run := s.confirm.run
		s.confirm = confirm{}
		if answer == 1 && run != nil {
			run()
		}
		s.changed()
	})
}
