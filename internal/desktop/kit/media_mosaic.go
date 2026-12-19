//go:build !mygo1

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
	pending bool
	ready   time.Time
}

func mediaCover(c *ui.Context, box ui.Element, radius float32, loading, inView bool) {
	st := ui.Local(box, "media-cover", func() mosaicState { return mosaicState{} })
	fps := ActivityFrameRate(c)
	if loading {
		// A cached tile scrolling back into view needs no second reveal.
		st.pending = inView && fps > 0
		st.ready = time.Time{}
	} else {
		if st.pending {
			st.pending = false
			st.ready = c.Now()
		}
		if fps == 0 || st.ready.IsZero() || c.Now().Sub(st.ready) >= mediaReveal {
			st.ready = time.Time{}
			return
		}
	}
	paintMosaic(c, box, radius, st.ready, fps)
}

func paintMosaic(c *ui.Context, box ui.Element, radius float32, ready time.Time, fps float32) {
	pal := theme.Of(c)
	base := pal.Surface.Mix(pal.Muted, .5)
	blue, violet, mint := theme.Tints[0][0], theme.Tints[1][0], theme.Tints[2][0]
	phase := float64(box.ID()%997) * (2 * math.Pi / 997)
	draw := box.Draw
	if !ready.IsZero() {
		draw = box.DrawOver
	}
	draw(func(p *ui.Painter, r ui.Rect) {
		visible := visibleMotionRect(p, r)
		if visible.W <= 0 || visible.H <= 0 {
			return
		}
		reveal := 0.
		if !ready.IsZero() {
			reveal = float64(p.Now().Sub(ready)) / float64(mediaReveal)
			if reveal >= 1 {
				return
			}
		}
		t := phase
		if fps > 0 {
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
