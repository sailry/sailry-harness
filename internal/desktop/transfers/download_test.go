//go:build !mygo1

package transfers

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func testDownloadDismissal(t *testing.T) {
	download := &Download{Open: true, Name: "captured.txt", Destination: "/captured.txt", Status: Publishing}
	cancelled := 0
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		DownloadDialog(c, download, func() { cancelled++ })
	}, 640, 480)
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if !download.Open || cancelled != 0 || download.Canceled {
		t.Fatalf("publication dismissed: %#v, cancellations=%d", download, cancelled)
	}
	download.Status = Receiving
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	if cancelled != 1 || !download.Canceled {
		t.Fatalf("receiving transfer did not cancel: %#v, cancellations=%d", download, cancelled)
	}
}
