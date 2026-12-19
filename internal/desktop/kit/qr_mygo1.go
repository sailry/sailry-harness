//go:build mygo1

package kit

import (
	"image"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

const maxQRCodeBytes = 2048

// QRCode renders a scannable QR code for payload inside a crisp white frame so
// it scans reliably in both light and dark themes.
func QRCode(c *ui.Context, key any, payload string, size float32) ui.Element {
	frame := ui.Box().Key(key)
	if len(payload) == 0 || len(payload) > maxQRCodeBytes || size <= 0 {
		return frame.Style(s.Size(0))
	}
	code, err := qr.Encode(payload, qr.M)
	if err != nil {
		return frame.Style(s.Size(0))
	}
	width := (code.Size + 8) * 4
	if width > 768 {
		return frame.Style(s.Size(0))
	}
	pixels := image.NewGray(image.Rect(0, 0, width, width))
	for row := range width {
		for col := range width {
			if !code.Black(col/4-4, row/4-4) {
				pixels.Pix[row*pixels.Stride+col] = 255
			}
		}
	}
	// A retained frame owns a single bitmap for its entire lifetime.
	bitmap := ui.NewBitmap(pixels).Pixelated()
	ui.OnCleanup(bitmap.ReleasePixels)
	return frame.Style(s.Background(s.RGB(255, 255, 255)), s.Radius(8), s.Padding(8)).Children(func() {
		ui.Image(bitmap).Fit(ui.Contain).Key("img").Style(s.Size(size))
	})
}
