//go:build mygo1

package shell

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (a *App) closeChanged() {
	if a.prompt != nil {
		a.prompt.Set(a.closing)
	}
}

func (a *App) closeDialog(c *ui.Context) {
	prompt := ui.NewSignal(a.closing)
	a.prompt = prompt
	ui.OnCleanup(func() {
		if a.prompt == prompt {
			a.prompt = nil
		}
	})
	ui.DynamicOn(prompt.Get, func(st *closing) {
		if st == nil || !st.open {
			return
		}
		finish := func(proceed bool) {
			if a.closing != st || !st.open {
				return
			}
			st.open, st.saving = false, false
			a.closing = nil
			a.closeChanged()
			if proceed {
				st.Proceed()
			}
		}
		var cancel func()
		ui.OnCleanup(func() {
			if cancel != nil {
				cancel()
			}
		})
		var poll func()
		poll = func() {
			if a.prompt != prompt || a.closing != st || !st.open || !st.saving {
				return
			}
			if st.Saving() {
				cancel = c.After(closePoll, poll)
				return
			}
			finish(len(st.Documents()) == 0)
		}
		if st.saving {
			cancel = c.After(closePoll, poll)
			return
		}
		kit.Confirm(c, ui.NewSignal(true), func() kit.Confirmation {
			if len(st.names) == 0 {
				message := ""
				if st.StopsLocalWork {
					message = i18n.T(c, "app_exit_description")
				}
				return kit.Confirmation{Title: i18n.T(c, "app_exit_confirm"), Message: message,
					Buttons: []string{i18n.T(c, "settings_cancel"), i18n.T(c, "app_exit")}, Default: 1, Destructive: []int{1}}
			}
			return kit.Confirmation{Title: i18n.T(c, "files_unsaved"), Message: strings.Join(st.names, "\n") + "\n\n" + i18n.T(c, "files_unsaved_description"),
				Buttons: []string{i18n.T(c, "settings_cancel"), i18n.T(c, "files_unsaved_discard"), i18n.T(c, "files_save_all")}, Default: 2, Destructive: []int{1}}
		}, func(answer int) {
			if a.prompt != prompt || a.closing != st || !st.open || st.saving {
				return
			}
			switch answer {
			case 1:
				documents := st.Documents()
				for _, document := range documents {
					if !st.shown[document] {
						st.open = false
						a.closing = newClosePrompt(st.CloseRequest, documents)
						a.closeChanged()
						return
					}
				}
				finish(true)
			case 2:
				st.saving = true
				st.Save()
				cancel = c.After(closePoll, poll)
			default:
				finish(false)
			}
		})
	})
}
