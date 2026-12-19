//go:build mygo1

package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQRCodeRendersValidAndIgnoresInvalid(t *testing.T) {
	var valid, empty, huge ui.Element
	tester := ui.NewTester(func() {
		c := ui.Current()
		ui.Column().Children(func() {
			valid = QRCode(c, "ok", "https://liteapp.weixin.qq.com/q/example", 160)
			empty = QRCode(c, "empty", "", 160)
			huge = QRCode(c, "huge", strings.Repeat("x", maxQRCodeBytes+1), 160)
		})
	}, 320, 320)
	t.Cleanup(tester.Close)
	tester.Frame()
	if valid.Bounds().H != 176 || empty.Bounds().H != 0 || huge.Bounds().H != 0 {
		t.Fatalf("unexpected QR bounds: valid=%v empty=%v huge=%v", valid.Bounds(), empty.Bounds(), huge.Bounds())
	}
}
