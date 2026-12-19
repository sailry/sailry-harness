//go:build !mygo1

package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQRCodeRendersValidAndIgnoresInvalid(t *testing.T) {
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			QRCode(c, "ok", "https://liteapp.weixin.qq.com/q/example", 160)
			QRCode(c, "empty", "", 160)
			QRCode(c, "huge", strings.Repeat("x", maxQRCodeBytes+1), 160)
		})
	}, 320, 320)
	tester.Frame()
}
