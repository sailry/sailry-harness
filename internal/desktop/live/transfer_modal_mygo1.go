//go:build mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/transfers"
)

// UI actions belong to the window, even when a remote runtime owns the data.
func (r *Runtime) fileDialogsChanged() {
	if app := r.localRuntime().App; app != nil {
		app.Notify()
	}
}

// Keep a mounted destination field and its selection while the same operation
// advances. Only a new owner or operation replaces the modal and its actions.
func (r *Runtime) transferDialogs(c *ui.Context) {
	root := r.localRuntime()
	type target struct {
		owner    *Runtime
		upload   *workspaceUpload
		transfer *workspaceTransfer
	}
	ui.DynamicOn(func() target {
		if root.App != nil {
			root.App.Observe()
		}
		owner := root.activeTransferOwner()
		if owner == nil {
			return target{}
		}
		if owner.workspaceUploadOpen() {
			return target{owner: owner, upload: owner.workspace.uploads.current}
		}
		return target{owner: owner, transfer: owner.workspace.transfer}
	}, func(t target) {
		if t.owner == nil {
			return
		}
		var view *transfers.EntryTransfer
		var actions transfers.EntryTransferActions
		if u := t.upload; u != nil {
			view = &u.view
			actions = transfers.EntryTransferActions{
				Start: func(string) { u.start(false) }, Replace: func() { u.start(true) },
				Check: u.check, Cancel: u.close, Close: u.close,
			}
		} else {
			op := t.transfer
			view = &op.view
			actions = transfers.EntryTransferActions{
				Start: func(destination string) { op.start(c, destination) }, Check: op.check,
				Cancel: func() { op.cancel(c) }, Close: op.dismiss,
			}
		}
		mountTransferDialog(c, root.App, view, actions)
	})
}
