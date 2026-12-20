package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/transfers"
)

// Host updates mutate the operation in place, including the transition to the
// next file. Conversely, a local dismissal must let the host pick a new owner.
func mountTransferDialog(c *ui.Context, app *shell.App, view *transfers.EntryTransfer, actions transfers.EntryTransferActions) {
	state := ui.NewSignal(view)
	transfers.EntryTransferDialog(c, state, actions)
	if app == nil {
		return
	}
	ui.WatchFunc(func() *transfers.EntryTransfer {
		app.Observe()
		return view
	}, func(_, prev *transfers.EntryTransfer) {
		if prev != nil {
			state.Notify()
		}
	}, nil)
	ui.Watch(func() bool { return state.Get().Open }, func(open, was bool) {
		if was && !open {
			app.Notify()
		}
	})
}
