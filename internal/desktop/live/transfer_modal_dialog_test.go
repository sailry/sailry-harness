package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/transfers"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestTransferDialogHostUpdates(t *testing.T) {
	app := shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
	view := transfers.EntryTransfer{Open: true, Upload: true, Status: transfers.EntryRunning, Phase: "files_upload_sending", Copied: 1, Size: 4, SourcePath: "first.bin"}
	mounts, closed := 0, 0
	observed := false
	app.Hooks.DownloadDialog = func(c *ui.Context) {
		mounts++
		mountTransferDialog(c, app, &view, transfers.EntryTransferActions{Close: func() { closed++ }})
		ui.Effect(func() { app.Observe(); observed = !view.Open })
	}
	tt := uitest.Fast(app.View, 1000, 700, "en")
	t.Cleanup(tt.Close)
	progress := func(want float64) {
		t.Helper()
		bar, ok := tt.AccessByRole(ui.RoleProgress, i18n.In("en", "files_upload"))
		if !ok || bar.Now != want || !tt.HasText(view.SourcePath) || mounts != 1 {
			t.Fatalf("progress %+v want %v, mounts=%d texts=%q", bar, want, mounts, tt.Texts())
		}
	}
	progress(.25)
	view.Copied = 3
	app.Notify()
	tt.Frame()
	progress(.75)
	view.SourcePath, view.Copied = "second.bin", 0
	app.Notify()
	tt.Frame()
	progress(0)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if writes := tt.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("transfer dialog wrote signals during rendering: %v", writes)
	}
	if view.Open || !observed || closed != 1 {
		t.Fatalf("close did not notify the owner: open=%v observed=%v closed=%d", view.Open, observed, closed)
	}
}
