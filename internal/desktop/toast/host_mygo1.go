//go:build mygo1

// ToastHost is adapted from Lobe MyGo's feedback.ToastHost
// (github.com/lobehub/lobe-mygo pkg/feedback/toast.go at 5b3ecde):
//
// MIT License
//
// Copyright (c) 2026 LobeHub
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Changes: retained stack layout and motion, themed surfaces and information-only toasts.

package toast

import (
	"cmp"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/floating"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var (
	slide  = &ui.Transition{Animation: ui.Animation{Duration: 400 * time.Millisecond, Ease: ui.CubicBezier(.22, 1, .36, 1)}, Pose: true, Position: true, Colors: true}
	fade   = &ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.CubicBezier(.215, .61, .355, 1)}, Opacity: true}
	resize = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(.25, .1, .25, 1)}
)

type placement struct {
	offset, scale, height float32
	covered               bool
}
type card struct {
	root, body ui.Element
	hovered    bool
	place      *ui.Signal[placement]
}

// Host mounts once per window. MyGo owns the top layer, visible entries,
// expiry timers and pause on hover. Never replace the viewport's OnHover.
func Host(c *ui.Context) {
	var cards []*card
	ui.ToastViewportBase(func(v ui.Element) {
		v.PassThrough(true).Style(s.AlignSelf(s.Center), s.Margin(56, 16, 16, 16), s.MaxWidth(420), s.Align(s.Center), s.Reverse(true), s.Gap(12), s.Shrink(0))
		// The reversed column is the expanded layout. Derive collapsed poses
		// from the actual positions, including when an ID is replaced in place
		// or a previously hidden toast reappears. Never sort by mount time.
		ui.AfterFrame(func() {
			if len(cards) == 0 {
				return
			}
			slices.SortFunc(cards, func(a, b *card) int {
				return cmp.Compare(a.root.LayoutBounds().Y, b.root.LayoutBounds().Y)
			})
			expanded := slices.ContainsFunc(cards, func(it *card) bool { return it.hovered })
			top := cards[0].root.LayoutBounds().Y
			front := cards[0].body.LayoutBounds().H
			for i, it := range cards {
				p := placement{scale: 1, height: it.body.LayoutBounds().H}
				if !expanded && i > 0 && front > 0 {
					p.covered = true
					p.height = front
					p.scale = 1 - .05*float32(i)
					p.offset = top - it.root.LayoutBounds().Y + 12*float32(i) + (1-p.scale)*front
				}
				it.place.Set(p)
			}
		})
	}, func(t ui.ToastParts) {
		it := &card{root: t.Root, place: ui.NewSignal(placement{scale: 1})}
		cards = append(cards, it)
		ui.OnCleanup(func() {
			if i := slices.Index(cards, it); i >= 0 {
				cards = slices.Delete(cards, i, i+1)
			}
		})
		it.draw(c, t.Toast)
	})
}

func (it *card) draw(c *ui.Context, t ui.Toast) {
	height := ui.NewAnimated(0, resize)
	ui.Watch(func() float32 { return it.place.Get().height }, func(h, prev float32) {
		if prev == 0 {
			height.Jump(h)
		} else {
			height.Set(h)
		}
	})
	floating.Panel(c, it.root).OnHover(func(in bool) {
		it.hovered = in
		it.root.Repaint()
	}).Style(
		s.MinWidth(160), s.MaxWidth(s.Percent(100)), s.Shrink(0), s.FontSize(14), s.Overflow(s.Clip), s.Origin(.5, 0),
		s.Dynamic(func() s.Attr {
			if h := height.Get(); h > 0 {
				return s.Height(h)
			}
			return s.Attr{}
		}),
		s.Y(func() float32 { return it.place.Get().offset }), s.Scale(func() float32 { return it.place.Get().scale }),
		s.Enter(s.TranslatePercent(0, -150)), s.Exit(s.TranslatePercent(0, -150)), ui.Animate(slide))
	it.body = ui.Row().Style(s.Gap(12), s.Padding(12, 16), s.Align(s.Start), s.Shrink(0), s.Opacity(func() float32 {
		if it.place.Get().covered {
			return 0
		}
		return 1
	}), ui.Animate(fade))
	it.body.Children(func() {
		icon, ink := iconFor(t.Type)
		ui.Row().Style(s.Height(21), s.Align(s.Center), s.Shrink(0)).Children(func() { ui.Icon(icon).Style(s.FontSize(18), s.TextColor(func() s.Color { return ink(theme.Of(c)) })) })
		ui.Column().Style(s.Shrink(1), s.MinWidth(0)).Children(func() {
			title := t.Title
			if title == "" {
				title = t.Description
			}
			ui.Text(title).Style(s.LineHeight(1.5), s.MinWidth(0))
			if t.Title != "" && t.Description != "" {
				ui.Text(t.Description).Style(s.LineHeight(1.5), s.MaxLines(2), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.MarginTop(4))
			}
		})
	})
}

func iconFor(kind string) (*ui.SVG, func(*theme.Palette) s.Color) {
	switch kind {
	case "info":
		return icons.Info, func(p *theme.Palette) s.Color { return p.Primary }
	case "success":
		return icons.CircleCheck, func(p *theme.Palette) s.Color { return p.Success }
	case "warning":
		return icons.TriangleAlert, func(p *theme.Palette) s.Color { return p.Warning }
	case "error":
		return icons.CircleX, func(p *theme.Palette) s.Color { return p.Danger }
	default:
		return icons.Info, func(p *theme.Palette) s.Color { return p.Foreground }
	}
}
