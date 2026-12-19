//go:build mygo1

package transfers

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func transferTester(t *testing.T, view func(*ui.Context)) *ui.Tester {
	t.Helper()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		view(c)
	}, 640, 480, "")
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	return tt
}

func clickButton(t *testing.T, tt *ui.Tester, key string) {
	t.Helper()
	b, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", key))
	if !ok || b.Disabled || b.Offscreen {
		t.Fatalf("no active %s: %+v, visible text %v", key, b, tt.Texts())
	}
	tt.ClickAt(b.Bounds.Center())
	tt.Frame()
}

func testDownloadDismissal(t *testing.T) {
	download := &Download{Open: true, Name: "captured.txt", Destination: "/captured.txt", Status: Publishing}
	state := ui.NewSignal(download)
	cancelled := 0
	tester := transferTester(t, func(c *ui.Context) {
		DownloadDialog(c, state, func() { cancelled++ })
	})
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if !download.Open || cancelled != 0 || download.Canceled {
		t.Fatalf("publication dismissed: %#v, cancellations=%d", download, cancelled)
	}
	if b, ok := tester.AccessByRole(ui.RoleButton, i18n.In("en", "settings_cancel")); !ok || !b.Disabled {
		t.Fatalf("publication cancellation not disabled: %+v", b)
	}
	download.Status = Receiving
	state.Notify()
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	if cancelled != 1 || !download.Canceled || download.Open {
		t.Fatalf("receiving transfer did not cancel: %#v, cancellations=%d", download, cancelled)
	}
}

func TestDownloadProgressAndPendingCancel(t *testing.T) {
	d := &Download{Open: true, Name: "a", Destination: "b", Status: Receiving, Size: 8, Copied: 2}
	state := ui.NewSignal(d)
	cancelled := 0
	tt := transferTester(t, func(c *ui.Context) {
		DownloadDialog(c, state, func() { cancelled++ })
	})
	title := i18n.In("en", "files_download")
	if bar, ok := tt.AccessByRole(ui.RoleProgress, title); !ok || bar.Now != .25 {
		t.Fatalf("receiving progress = %+v", bar)
	}
	d.Copied = 6
	state.Notify()
	tt.Frame()
	if bar, ok := tt.AccessByRole(ui.RoleProgress, title); !ok || bar.Now != .75 {
		t.Fatalf("updated progress = %+v", bar)
	}
	clickButton(t, tt, "settings_cancel")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !d.Open || !d.Canceled || cancelled != 1 {
		t.Fatalf("pending cancellation: %+v, calls = %d", d, cancelled)
	}
	d.Status, d.Error = Finished, "files_download_cancelled"
	state.Notify()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleProgress, title); ok {
		t.Fatal("failed download still has progress")
	}
	clickButton(t, tt, "files_download_close")
	if d.Open || cancelled != 1 {
		t.Fatalf("finished download: %+v, calls = %d", d, cancelled)
	}
}

func TestEntryTransferDraftAndActions(t *testing.T) {
	d := &EntryTransfer{Open: true, SourceLabel: "source", SourcePath: "item"}
	state := ui.NewSignal(d)
	var started string
	checked, replaced, closed := 0, 0, 0
	tt := transferTester(t, func(c *ui.Context) {
		EntryTransferDialog(c, state, EntryTransferActions{
			Start: func(path string) { started = path; d.Status = EntryRunning },
			Check: func() { checked++ }, Replace: func() { replaced++ }, Close: func() { closed++ },
		})
	})
	label := i18n.In("en", "files_paste_directory")
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || field.Disabled {
		t.Fatalf("missing destination: %+v", field)
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Type("dir/")
	d.Remaining = []string{"same", "same"}
	state.Notify()
	tt.Frame()
	tt.Type("file")
	if d.Destination != "dir/file" {
		t.Fatalf("destination draft lost: %q", d.Destination)
	}
	clickButton(t, tt, "files_paste")
	if field, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || !field.Disabled || started != "dir/file" {
		t.Fatalf("start = %q, field = %+v", started, field)
	}
	d.Status = EntryUncertain
	state.Notify()
	tt.Frame()
	clickButton(t, tt, "files_check_result")
	d.Status = EntryExists
	state.Notify()
	tt.Frame()
	clickButton(t, tt, "files_upload_replace")
	d.Status, d.Destination = EntryFailed, "changed"
	state.Notify()
	tt.Frame()
	if field, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || field.Disabled || field.Value != "changed" {
		t.Fatalf("failed destination not editable: %+v", field)
	}
	clickButton(t, tt, "files_upload_retry")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if checked != 1 || replaced != 1 || closed != 1 || started != "changed" || d.Open {
		t.Fatalf("check=%d replace=%d close=%d start=%q open=%v", checked, replaced, closed, started, d.Open)
	}
}

func TestUploadProgressAndCancelRemaining(t *testing.T) {
	d := &EntryTransfer{Open: true, Upload: true, Status: EntryRunning, Phase: "files_upload_sending", Size: 8, Copied: 3, Remaining: []string{"next"}}
	state := ui.NewSignal(d)
	canceled, closed := 0, 0
	tt := transferTester(t, func(c *ui.Context) {
		EntryTransferDialog(c, state, EntryTransferActions{Cancel: func() { canceled++; d.Open = false }, Close: func() { closed++ }})
	})
	if _, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "files_paste_directory")); ok {
		t.Fatal("upload destination is editable")
	}
	title := i18n.In("en", "files_upload")
	if bar, ok := tt.AccessByRole(ui.RoleProgress, title); !ok || bar.Now != .375 {
		t.Fatalf("sending progress = %+v", bar)
	}
	clickButton(t, tt, "files_cancel_remaining")
	if canceled != 1 || closed != 0 || d.Open {
		t.Fatalf("cancel=%d close=%d open=%v", canceled, closed, d.Open)
	}
	d.Open, d.Status = true, EntryDone
	state.Notify()
	tt.Frame()
	if bar, ok := tt.AccessByRole(ui.RoleProgress, title); !ok || bar.Now != 1 {
		t.Fatalf("completed progress = %+v", bar)
	}
}
