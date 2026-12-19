//go:build !mygo1

package kit

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Banner is a slot's full-width strip, as the new session's hero: the
// decoration's height, its effect layers under its picture. It builds nothing
// when the theme has no picture there.
//
// A cover or fill picture is a card: clipped to the theme's large radius and
// edged like the composer. A contain picture is a cutout drawn unclipped over
// its effects, so a halo fades out past the strip. The slot's optional .figure
// stands on the card's bottom edge, placed across it by its horizontal
// alignment, rises above the card where it is taller and drifts by its float;
// the strip reserves that room so it covers nothing above. Over a card the
// effects drift over the whole strip, figure and frame included.
func Banner(c *ui.Context, slot string) {
	p := theme.Of(c)
	v := p.Variant
	d := v.Asset(slot)
	if d == nil {
		return
	}
	layers := effects(c, v, slot)
	figure := v.Asset(slot + ".figure")
	var rise, drift float32
	if figure != nil {
		rise = max(0, figure.Height-d.Height)
		if moving(c) {
			drift = figure.Float
		}
	}
	card := d.Fit == theme.Cover || d.Fit == theme.Fill
	radius, frame := p.Radius2xl(), v.Hero
	strip := ui.Box(c.Key(slot)).FillWidth().Height(d.Height + rise).Shrink(0).PassThrough()
	if card {
		strip.Margin(0, 0, 12, 0) // a card keeps clear of the logo under it
	}
	strip.Draw(func(pt *ui.Painter, r ui.Rect) {
		band := ui.Rect{X: r.X, Y: r.Y + rise, W: r.W, H: d.Height}
		if card {
			if frame.Glow.OK {
				pt.Shadow(band, radius, 0, 0, 28, 0, frame.Glow.V)
			}
			pt.Clip(band, radius, func() {
				Picture(pt, d, band)
				paintSheen(pt, v.Asset(slot+".sheen"), band, layers)
			})
			edge := frame.Border.Or(p.Input)
			if end := frame.BorderGradient; end.OK {
				GradientEdge(pt, band, radius, 1.5, edge, end.V)
			} else {
				pt.Stroke(band, edge, radius, 1)
			}
		} else {
			paintEffects(pt, band, layers)
			Picture(pt, d, band)
			paintSheen(pt, v.Asset(slot+".sheen"), band, layers)
		}
		if figure != nil {
			y := band.Y + band.H - figure.Height
			if drift > 0 {
				// One slow breath every six seconds; the bottom edge rises
				// with it, so the waist never shows a gap below the card.
				pt.AnimationFrameRate(FPS)
				phase := float64(pt.Now().UnixMilli()%6000) / 6000
				y -= drift * float32(0.5-0.5*math.Cos(2*math.Pi*phase))
			}
			fr := ui.Rect{X: band.X, Y: y, W: band.W, H: figure.Height}
			// The figure is clipped at the card's bottom, so a rising waist
			// ends at the card's edge.
			pt.Clip(ui.Rect{X: r.X, Y: r.Y - figure.Height, W: r.W, H: band.Y + band.H - r.Y + figure.Height}, 0, func() {
				Picture(pt, figure, fr)
			})
		}
		if card {
			paintEffects(pt, r, layers)
		}
	})
}

// Fill colors a filled button b with a package's action colors in b's
// state, as a left-to-right gradient where they have one, with its glow
// and edge, its radius, a light inside its rim and one running around its
// edge where the package sets them; disabled, it keeps them slightly
// faded. nil leaves b.
func Fill(c *ui.Context, b ui.Element, a *theme.Action, disabled bool) {
	if a == nil {
		return
	}
	if disabled {
		b.Opacity(0.85)
	}
	if a.Glow.OK {
		b.Shadow(0, 0, 18, 0, a.Glow.V)
	}
	if a.Border.OK {
		b.Border(1, a.Border.V)
	}
	if a.Radius > 0 {
		b.Radius(a.Radius)
	}
	bg := a.Background.Or(ui.Transparent)
	switch {
	case disabled:
	case b.Pressed():
		bg = a.Active.Or(bg)
	case b.Hovered():
		bg = a.Hover.Or(bg)
	}
	b.Background(bg)
	if a.Gradient.OK {
		b.LinearGradient(ui.LinearGradient{From: bg, To: a.Gradient.V, Angle: 90, Oklab: true})
	}
	if a.Foreground.OK {
		b.TextColor(a.Foreground.V)
	}
	radius := a.Radius
	if radius <= 0 {
		radius = theme.Of(c).Radius
	}
	glow, end := a.InnerGlow, a.Gradient.Or(bg)
	flow := a.Flow.OK && !disabled && moving(c) // a disabled button rests
	if glow > 0 || flow {
		b.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			InnerGlow(pt, r, radius, glow, Opaque(bg).Mix(white, 0.35), Opaque(end).Mix(white, 0.35))
			if flow {
				EdgeFlow(pt, r, radius, a.Flow.V)
			}
		})
	}
}

// Brand is the theme's brand mark, a size square. It builds nothing when the
// theme has none.
func Brand(c *ui.Context, size float32) {
	d := theme.Of(c).Variant.Asset("brand")
	if d == nil || d.Bitmap() == nil {
		return
	}
	ui.Box(c.Key("brand")).Size(size, size).Shrink(0).PassThrough().Draw(func(pt *ui.Painter, r ui.Rect) {
		Picture(pt, d, r)
	})
}

// ArtIcon is the theme's raster icon.{key} at size, or the vector fallback.
// color tints only the fallback.
func ArtIcon(c *ui.Context, key string, fallback *ui.SVG, size float32, color ui.Color) ui.Element {
	if d := theme.Of(c).Variant.Asset("icon." + key); d != nil && d.Bitmap() != nil {
		return ui.Box(c).Size(size, size).Shrink(0).PassThrough().Draw(func(pt *ui.Painter, r ui.Rect) {
			Picture(pt, d, r)
		})
	}
	if fallback == nil {
		return ui.Box(c).Size(size, size).Shrink(0)
	}
	return ui.Icon(c, fallback).FontSize(size).TextColor(color)
}
