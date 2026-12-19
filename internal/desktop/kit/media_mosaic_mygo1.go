//go:build mygo1

package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// A native interpretation of Runeglow's Organic image loader
// (https://runeglow.dev/img-fx). Sample a moving field once per cell.
// Only the painter requests frames, so a pending image never rebuilds the chat.
const mediaReveal = 360 * time.Millisecond

type mosaicState struct {
	loading bool
	ready   time.Time
	fps     float32
}

// The mounted box owns one painter. Only input changes adjust its clock;
// motion itself is paint-only, including the final frame of the reveal.
func mediaCover(c *ui.Context, box ui.Element, radius float32, loading, inView func() bool) {
	var st mosaicState
	pending := false
	ui.Effect(func() {
		st.fps = ActivityFrameRate(c)
		st.loading = loading()
		if st.loading {
			pending = inView() && st.fps > 0
			st.ready = time.Time{}
		} else if pending {
			pending = false
			st.ready = c.Now()
		}
		if st.fps == 0 {
			st.ready = time.Time{}
		}
		box.Repaint()
	})
	paintMosaic(c, box, radius, &st)
}

func paintMosaic(c *ui.Context, box ui.Element, radius float32, st *mosaicState) {
	var pal *theme.Palette
	ui.Effect(func() {
		pal = theme.Of(c)
		box.Repaint()
	})
	blue, violet, mint := theme.Tints[0][0], theme.Tints[1][0], theme.Tints[2][0]
	phase := float64(box.ID()%997) * (2 * math.Pi / 997)
	draw := box.Draw
	if st != nil {
		draw = box.DrawOver
	}
	draw(func(p *ui.Painter, r ui.Rect) {
		var ready time.Time
		var fps float32
		if st != nil {
			if !st.loading && st.ready.IsZero() {
				return
			}
			ready, fps = st.ready, st.fps
		}
		base := pal.Surface.Mix(pal.Muted, .5)
		visible := visibleMotionRect(p, r)
		if visible.W <= 0 || visible.H <= 0 {
			return
		}
		reveal := 0.
		if !ready.IsZero() {
			reveal = float64(p.Now().Sub(ready)) / float64(mediaReveal)
			if reveal >= 1 {
				st.ready = time.Time{}
				return
			}
		}
		// A static tile may be remounted when only its accessible label
		// changes. Its pixels must not depend on the new native node ID.
		t := 0.
		if fps > 0 {
			t = phase
			p.AnimationFrameRate(fps)
			t += float64(p.Now().UnixMilli()%12000) * (2 * math.Pi / 12000)
		}
		p.Clip(r, radius, func() {
			step := max(float32(10), max(r.W, r.H)/20)
			cols, rows := max(2, int(r.W/step+.5)), max(2, int(r.H/step+.5))
			dx, dy := r.W/float32(cols), r.H/float32(rows)
			for j := range rows {
				y := r.Y + float32(j)*dy
				if y+dy <= visible.Y || y >= visible.Y+visible.H {
					continue
				}
				v := (float64(j) + .5) / float64(rows)
				wave := math.Sin(5*v + 2*t)
				for i := range cols {
					x := r.X + float32(i)*dx
					if x+dx <= visible.X || x >= visible.X+visible.W {
						continue
					}
					u := (float64(i) + .5) / float64(cols)
					// Break up the moving ridges without randomizing cells between frames.
					hash := uint32(i+1)*0x9e3779b1 ^ uint32(j+1)*0x85ebca77
					hash = (hash ^ (hash >> 16)) * 0x7feb352d
					grain := float64(hash>>24) / 255
					swirl := math.Sin(6*u + 1.8*wave - t)
					field := .52*swirl + .32*math.Sin(7*v+2*swirl+t) + .16*math.Cos(12*(u-v)+3*t)
					light := 1 - math.Abs(field)
					strength := float32(.09 + .15*grain + .36*light*light)
					ink := blue.Mix(violet, float32(.5+.5*swirl)).Mix(mint, float32(.4+.4*wave))
					cell := base.Mix(ink, strength)
					if reveal > 0 {
						k := min(1., max(0., (reveal-.32*u-.18*v-.22*grain)/.28))
						if k >= 1 {
							continue
						}
						cell = cell.Alpha(float32(1 - k*k*(3-2*k)))
					}
					p.Fill(ui.Rect{X: x, Y: y, W: dx, H: dy}, cell, 0)
				}
			}
		})
	})
}
