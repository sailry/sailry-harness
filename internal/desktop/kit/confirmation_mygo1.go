//go:build mygo1

package kit

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// Confirmation is a choice presented by the operating system. Button indexes
// keep the caller's action contract; dismissing the dialog chooses Cancel.
type Confirmation struct {
	Title, Message  string
	Buttons         []string
	Default, Cancel int
	Destructive     []int
}

// ConfirmationPresenter delivers its answer on the window's UI thread.
type ConfirmationPresenter func(Confirmation, func(answer int))

var confirmationPresenters = make(map[*ui.Context]ConfirmationPresenter)

// BindConfirmations binds the native window's dialog service before its view.
// Headless windows use MyGo's in-window alert.
func BindConfirmations(c *ui.Context, present ConfirmationPresenter) {
	confirmationPresenters[c] = present
	ui.OnCleanup(func() { delete(confirmationPresenters, c) })
}

func sameConfirmation(a, b Confirmation) bool {
	return a.Title == b.Title && a.Message == b.Message && a.Default == b.Default && a.Cancel == b.Cancel &&
		slices.Equal(a.Buttons, b.Buttons) && slices.Equal(a.Destructive, b.Destructive)
}

// Confirm observes the request only while open. Each request owns its own
// answer callback; replacing the request or unmounting invalidates it.
func Confirm(c *ui.Context, open *ui.Signal[bool], request func() Confirmation, answer func(int)) {
	ui.WatchFunc(func() *Confirmation {
		if !open.Get() {
			return nil
		}
		r := request()
		r.Buttons = slices.Clone(r.Buttons)
		r.Destructive = slices.Clone(r.Destructive)
		return &r
	}, func(r, _ *Confirmation) {
		if r == nil {
			return
		}
		NoteModal(c)
		live := true
		ui.OnCleanup(func() { live = false })
		finish := func(index int) {
			if !live || !open.Peek() || !sameConfirmation(*r, ui.Untrack(request)) {
				return
			}
			live = false
			if index < 0 || index >= len(r.Buttons) {
				index = r.Cancel
			}
			open.Set(false)
			if answer != nil {
				answer(index)
			}
		}
		if present := confirmationPresenters[c]; present != nil {
			present(*r, finish)
			return
		}
		// The alert's own signal distinguishes Escape from a programmatic
		// close of the owner. A button supplies its index before the watch runs.
		shown := ui.NewSignal(true)
		buttons := make([]ui.AlertButton, len(r.Buttons))
		for i, label := range r.Buttons {
			buttons[i] = ui.AlertButton{Label: label, Destructive: slices.Contains(r.Destructive, i), OnClick: func() { finish(i) }}
		}
		ui.AlertDialog(shown, r.Title, r.Message, buttons...)
		ui.Watch(shown.Get, func(on, _ bool) {
			if !on {
				finish(r.Cancel)
			}
		})
	}, func(a, b *Confirmation) bool {
		return a == b || a != nil && b != nil && sameConfirmation(*a, *b)
	})
}
