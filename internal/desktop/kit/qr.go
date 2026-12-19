//go:build !mygo1

package kit

import (
	"image"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

const maxQRCodeBytes = 2048

type qrCodeCacheKey struct{}

type qrCodeCache struct {
	payload string
	bitmap  *ui.Bitmap
}

// QRCode renders a scannable QR code for payload inside a crisp white frame so
// it scans reliably in both light and dark themes.
func QRCode(c *ui.Context, key any, payload string, size float32) ui.Element {
	if len(payload) == 0 || len(payload) > maxQRCodeBytes || size <= 0 {
		return ui.Box(c.Key(key)).Size(0, 0)
	}
	frame := ui.Box(c.Key(key))
	cache := ui.Local(frame, qrCodeCacheKey{}, func() qrCodeCache { return qrCodeCache{} })
	if cache.bitmap == nil || cache.payload != payload {
		code, err := qr.Encode(payload, qr.M)
		if err != nil {
			return frame.Size(0, 0)
		}
		width := (code.Size + 8) * 4
		if width > 768 {
			return frame.Size(0, 0)
		}
		pixels := image.NewGray(image.Rect(0, 0, width, width))
		for row := range width {
			for col := range width {
				if !code.Black(col/4-4, row/4-4) {
					pixels.Pix[row*pixels.Stride+col] = 255
				}
			}
		}
		cache.payload = payload
		cache.bitmap = ui.NewBitmap(pixels).Pixelated()
	}
	return frame.Background(ui.RGB(255, 255, 255)).Radius(8).Padding(8).Children(func() {
		ui.Image(c.Key("img"), cache.bitmap).Size(size, size).Fit(ui.Contain)
	})
}
