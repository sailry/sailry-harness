package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// DockSplit lays out keyed panes along one axis. Resizing a handle updates
// sizes in place and notifies the caller once when the drag ends. Resizing
// the window only adjusts displayed shares. Neither remounts pane content.
func DockSplit(c *ui.Context, vertical bool, gap float32, sizes, minimums []float32, keys []any, pane func(i int), resized ...func()) ui.Element {
	return DockSplitFunc(c, vertical, func() float32 { return gap }, sizes, func() []float32 { return minimums }, keys, nil, pane, resized...)
}

// DockSplitFunc binds the handle width and pane minimums without remounting
// the panes. A drag writes the displayed shares back to sizes immediately;
// resized callbacks run once on release or cancellation if anything changed.
// only selects one visible child or returns -1 for the full split. Hiding
// siblings and handles preserves their mounted contents and saved shares.
func DockSplitFunc(c *ui.Context, vertical bool, gap func() float32, sizes []float32, minimums func() []float32, keys []any, only func() int, pane func(i int), resized ...func()) ui.Element {
	if only == nil {
		only = func() int { return -1 }
	}
	var stack ui.Element
	if vertical {
		stack = ui.Column()
	} else {
		stack = ui.Row()
	}
	stack.Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch))
	bounds := stack.Size()
	limits := ui.NewMemoFunc(minimums, nil)
	room := ui.NewMemo(func() float32 {
		size := bounds.Get()
		length := size.Width
		if vertical {
			length = size.Height
		}
		return length - float32(len(sizes)-1)*gap()
	})
	saved := ui.NewSignalFunc(sizes, nil)
	shares := ui.NewMemoFunc(func() []float32 {
		if vertical {
			return saved.Get()
		}
		return dockShares(saved.Get(), limits.Get(), room.Get())
	}, nil)
	return stack.Children(func() {
		for i := range sizes {
			if i > 0 {
				DockHandle(c, vertical, gap, i, func() bool { return only() >= 0 }, func(delta float32) bool {
					if ui.Untrack(only) >= 0 {
						return false
					}
					current := shares.Peek()
					if !resizeDock(vertical, current, limits.Peek(), i, room.Peek(), delta) {
						return false
					}
					copy(sizes, current)
					saved.Set(sizes)
					return true
				}, resized)
			}
			minimum := func() float32 {
				if vertical || only() >= 0 {
					return 0
				}
				return limits.Get()[i]
			}
			grow := func() float32 {
				if only() >= 0 {
					return 1
				}
				return shares.Get()[i]
			}
			ui.Column().Key(keys[i]).Hidden(func() bool {
				selected := only()
				return selected >= 0 && selected != i
			}).Style(s.Basis(0), s.Grow(grow),
				s.Shrink(1), s.MinWidth(minimum), s.MinHeight(0), s.Align(s.Stretch)).Children(func() { pane(i) })
		}
	})
}

// DockHandle builds the same draggable divider for flex and explicitly placed panes.
func DockHandle(c *ui.Context, vertical bool, gap func() float32, i int, hidden func() bool, resize func(float32) bool, resized []func()) ui.Element {
	h := ui.Box().Key(dockKey{i}).Hidden(hidden).Role(ui.RoleSplitter).Style(s.Shrink(0), s.ZIndex(1), s.Justify(s.Center), s.Align(s.Center))
	if vertical {
		h.Style(s.Height(gap), s.Cursor(s.CursorResizeNS))
	} else {
		h.Style(s.Width(gap), s.Cursor(s.CursorResizeEW))
	}
	hover, held := ui.NewSignal(false), ui.NewSignal(false)
	var last float32
	var changed bool
	finish := func() {
		held.Set(false)
		if changed {
			changed = false
			for _, notify := range resized {
				notify()
			}
		}
	}
	h.OnHover(hover.Set).OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 && ev.Kind != ui.PointerCancel {
			return
		}
		at := ev.Window.X
		if vertical {
			at = ev.Window.Y
		}
		switch ev.Kind {
		case ui.PointerPress:
			last = at
			held.Set(true)
		case ui.PointerCancel:
			finish()
		case ui.PointerMove, ui.PointerRelease:
			if held.Peek() {
				if at != last && resize(at-last) {
					changed = true
				}
				last = at
				if ev.Kind == ui.PointerRelease {
					finish()
				}
			}
		}
	}).Children(func() {
		ui.Show(func() bool { return held.Get() || hover.Get() }, func() {
			line := ui.Box().IgnoreInput(true).Style(s.Background(func() s.Color { return theme.Of(c).Ring.Alpha(.5) }))
			if vertical {
				line.Style(s.Height(2), s.Width(s.Fill))
			} else {
				line.Style(s.Width(2), s.Height(s.Fill))
			}
		})
	})
	return h
}

// DockDrop draws a moving inset preview but computes the actual drop from
// the release point in the pane's own coordinates, not the animated bounds.
func DockDrop[T any](c *ui.Context, e ui.Element, allow func(T, Zone) bool, content func(), drop func(T, Zone)) {
	zone := func(at ui.Point) (Zone, ui.Rect) {
		x, y, _ := e.WindowToLocal(at.X, at.Y)
		r := e.LayoutBounds()
		return ZoneAt(x, y, r.W, r.H), r
	}
	preview := ui.NewSignal(ui.Rect{})
	e.OnDragMove(func(v T, at ui.Point) {
		z, r := zone(at)
		if !allow(v, z) {
			preview.Set(ui.Rect{})
			return
		}
		box := zoneRect(z, r.W, r.H)
		inset := min(6, box.W/4, box.H/4)
		preview.Set(ui.Rect{X: box.X + inset, Y: box.Y + inset, W: box.W - 2*inset, H: box.H - 2*inset})
	}).OnDragOver(func(_ T, over bool) {
		if !over {
			preview.Set(ui.Rect{})
		}
	}).OnDrop(func(v T, at ui.Point) {
		if z, _ := zone(at); allow(v, z) {
			drop(v, z)
		}
	}).Children(func() {
		content()
		ui.Show(func() bool { return preview.Get() != (ui.Rect{}) }, func() {
			x := ui.AnimateTo(func() float32 { return preview.Get().X }, dockMotion)
			y := ui.AnimateTo(func() float32 { return preview.Get().Y }, dockMotion)
			w := ui.AnimateTo(func() float32 { return preview.Get().W }, dockMotion)
			h := ui.AnimateTo(func() float32 { return preview.Get().H }, dockMotion)
			ui.Box().Key(dockKey{-1}).IgnoreInput(true).Style(s.Position(s.Absolute),
				s.Left(x.Get), s.Top(y.Get), s.Width(w.Get), s.Height(h.Get), s.Dynamic(func() s.Attr {
					p := theme.Of(c)
					return s.Of(s.Radius(p.RadiusLg), s.BorderWidth(1.5), s.BorderColor(p.Primary.Alpha(.55)), s.Background(p.Primary.Alpha(.06)))
				}))
		})
	})
}

// DragChip replaces the source's normal content while MyGo paints its copy
// under the pointer. The returned reader also follows cancelled drags.
func DragChip(c *ui.Context, e ui.Element, title string, content ...func()) ui.Reader[bool] {
	dragging := ui.NewSignal(false)
	e.OnDragging(dragging.Set).Style(s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		return s.When(dragging.Get(), s.Padding(8, 12), s.Background(p.Popover), s.TextColor(p.PopoverForeground), s.Radius(p.Radius))
	})).Children(func() {
		ui.Show(dragging, func() {
			ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(1))
		}, content...)
	})
	return dragging
}
