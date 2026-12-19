//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/transfers"
)

// The immediate-mode window already reads dialog state on each frame.
func (r *Runtime) fileDialogsChanged() {}

func (r *Runtime) transferDialogs(c *ui.Context) {
	if owner := r.activeTransferOwner(); owner != nil {
		owner.ownedTransferDialogs(c)
	}
}

func (r *Runtime) ownedTransferDialogs(c *ui.Context) {
	if r.workspaceUploadOpen() {
		r.workspaceUploadDialog(c)
		return
	}
	if r.workspaceTransferOpen() {
		r.workspaceTransferDialog(c)
	}
}

func (r *Runtime) workspaceTransferDialog(c *ui.Context) {
	if !r.workspaceTransferOpen() {
		return
	}
	transfer := r.workspace.transfer
	transfers.EntryTransferDialog(c, &transfer.view, transfers.EntryTransferActions{Start: func(destination string) { transfer.start(c, destination) }, Check: transfer.check, Cancel: func() { transfer.cancel(c) }, Close: transfer.dismiss})
}

func (r *Runtime) workspaceUploadDialog(c *ui.Context) {
	if !r.workspaceUploadOpen() {
		return
	}
	upload := r.workspace.uploads.current
	transfers.EntryTransferDialog(c, &upload.view, transfers.EntryTransferActions{
		Start: func(string) { upload.start(false) }, Replace: func() { upload.start(true) },
		Check: upload.check, Cancel: upload.close, Close: upload.close,
	})
}
