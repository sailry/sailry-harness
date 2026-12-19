//go:build mygo1

package conversation

import (
	"math"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dockFadeEffect keeps the native list and its scroll bar in one layer.
// MyGo's layered masks rasterize a full-size CPU image whenever the list's
// width changes. Its Effect API reuses a layer, but Painter has no gradient
// clip. Copying the fade's device pixel rows with native image tint keeps
// GPU batching and software rendering inexpensive without a shader interpreter.
type dockFadeEffect struct {
	reserve  float32
	scrolled bool
}

const headerFade = 20

func headerOpacity(t float32) float32 { return t * t * (3 - 2*t) }

// Sample the docked header's smooth step in a single gradient over the
// leading band. This leaves the native scroll bar and body untouched.
func paintHeaderFade(p *ui.Painter, box ui.Rect, fill st.Color) {
	if box.W <= scrollStrip || box.H <= 0 {
		return
	}
	box.W -= scrollStrip
	box.H = min(headerFade, box.H/3)
	var stops [5]ui.GradientStop
	for i := range stops {
		t := float32(i) / float32(len(stops)-1)
		stops[i] = ui.GradientStop{At: t, Color: fill.Alpha(1 - headerOpacity(t))}
	}
	p.FillGradient(box, ui.LinearGradient{Angle: 180, Stops: stops[:]}, 0)
}

func (dockFadeEffect) EffectMargin() ui.Point { return ui.Point{} }

func (f dockFadeEffect) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	scale := p.Scale()
	width := max(box.W-scrollStrip, 0)
	// The fade runs under the dock's top, its padding and status strip,
	// rather than over the transcript above it: what shows above the dock
	// stays whole, with no faded band of its own.
	start := min(max(box.H-f.reserve, 0), box.H)
	end := min(start+dockFade, box.H)
	// The layer starts on a device pixel. Snap all three regions to the
	// same boundaries so fractional animation positions never resample text.
	pixel := func(dip float32) float32 { return float32(math.Round(float64(dip * scale))) }
	layerX, layerY := box.X*scale-inset.X, box.Y*scale-inset.Y
	left, right := pixel(box.X), pixel(box.X+box.W)
	top, bottom := pixel(box.Y), pixel(box.Y+box.H)
	strip, fadeStart, fadeEnd := pixel(box.X+width), pixel(box.Y+start), pixel(box.Y+end)
	copy := func(x0, y0, x1, y1 float32, options ui.ImageOptions) {
		p.ImageRegion(content,
			ui.Rect{X: x0 - layerX, Y: y0 - layerY, W: x1 - x0, H: y1 - y0},
			ui.Rect{X: x0 / scale, Y: y0 / scale, W: (x1 - x0) / scale, H: (y1 - y0) / scale}, options)
	}
	// Ease clipped turns into the header without dimming the first message
	// at rest or applying a second mask to the scroll bar.
	solidTop := top
	if f.scrolled {
		solidTop = pixel(box.Y + min(headerFade, start/3))
		for y := top; y < solidTop; y++ {
			t := (y + 0.5 - top) / (solidTop - top)
			copy(left, y, strip, y+1, ui.ImageOptions{Tint: st.RGBA(255, 255, 255, headerOpacity(t))})
		}
	}
	copy(left, solidTop, strip, fadeStart, ui.ImageOptions{})
	copy(strip, top, right, bottom, ui.ImageOptions{})
	for y := fadeStart; y < fadeEnd; y++ {
		alpha := 1 - (y+0.5-fadeStart)/(fadeEnd-fadeStart)
		copy(left, y, strip, y+1, ui.ImageOptions{Tint: st.RGBA(255, 255, 255, alpha)})
	}
}
