//go:build mygo1

// SortableList is adapted from Lobe MyGo's layout.SortableList
// (github.com/lobehub/lobe-mygo pkg/layout/sortablelist.go at 5b3ecde):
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
// Changes: the borderless variant only (rows bring their own look), the
// handle a Sailry icon button labelled by the caller, the ease inlined,
// and OnMove telling the caller of a drop that moved a row; Divided rows
// for a settings card and Disabled handles.

package kit

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// SortableListProps are a SortableList's options.
type SortableListProps struct {
	// Gap is the space between rows: 8 DIPs when zero.
	Gap float32
	// Divided lays the rows against each other with a divider between
	// them, as the rows of a settings Card; Gap is not used.
	Divided bool
	// Disabled dims the handles and takes no drag or key: the order is
	// fixed for now, and the rows keep their places.
	Disabled bool
	// Handle names the drag handle for assistive technology.
	Handle string
	// OnMove runs after a drop moved the row at from to to, with *items
	// in the new order.
	OnMove func(from, to int)
}

type sortState struct {
	active, over int
	lifted       string
	keyboard     bool
	origin       float32
	bounds       []ui.Rect
}

type sortRow struct {
	box   ui.Element
	shift *ui.Animated
}

// sortLift is how far a divided row's lifted panel reaches past its place
// on each side.
const sortLift = 8

var (
	sortShift  = ui.Animation{Duration: 250 * time.Millisecond, Ease: EaseOut}
	sortSettle = ui.Animation{Duration: 250 * time.Millisecond, Ease: EaseOut}
)

// SortableList shows *items as rows that drag into a new order by the
// handle each row builds: row gets an item and a func building its handle
// where it goes (a row that cannot move builds none). key names an item
// for as long as it lives. The other rows make room as a row is dragged,
// and it settles in its place on the drop. The handle reorders from the
// keyboard too: Space or Enter picks the row up and drops it, the arrow
// keys move it, Escape puts it back.
func SortableList[T any](c *ui.Context, items *[]T, key func(T) string, o SortableListProps, row func(item T, handle func())) ui.Element {
	gap := o.Gap
	if gap <= 0 {
		gap = 8
	}
	if o.Divided {
		gap = 0
	}
	list := ui.Column().Style(s.Gap(gap), s.AlignSelf(s.Stretch))
	if o.Divided {
		ui.Effect(func() { list.Dividers(s.Rule{Width: 1, Color: theme.Of(c).Border}) })
	}
	// For keeps each handle (including its keyboard focus) with its item.
	order := ui.NewSignalFunc(*items, nil)
	rows := make(map[string]*sortRow)
	st := sortState{active: -1}
	top := ui.NewAnimated(0, sortShift)
	lift := ui.NewSignal[*sortRow](nil)
	moving := ui.NewSignal(false)
	visible := func() bool { return moving.Get() || !top.Settled() }
	reset := func(jump bool) {
		for _, r := range rows {
			if jump {
				r.shift.Jump(0)
			} else {
				r.shift.Set(0)
			}
		}
		st.active = -1
		moving.Set(false)
	}
	cancel := func() {
		if st.active < 0 {
			return
		}
		top.Jump(0)
		reset(false)
	}
	// Re-find the lifted item by key before each gesture step. A caller may
	// have reordered or removed it while the pointer was captured.
	locate := func(k string) bool {
		at := slices.IndexFunc(*items, func(it T) bool { return key(it) == k })
		if at < 0 {
			cancel()
			order.Set(*items)
			return false
		}
		if st.active < 0 {
			st.over = at
		} else {
			st.over = min(max(st.over+at-st.active, 0), len(*items)-1)
		}
		st.active = at
		st.bounds = st.bounds[:0]
		for _, it := range *items {
			r := rows[key(it)]
			if r == nil {
				// For mounts newly inserted rows after this event. The key and
				// target are still valid; only the layout is incomplete.
				order.Set(*items)
				st.bounds = st.bounds[:0]
				break
			}
			st.bounds = append(st.bounds, r.box.LayoutBounds())
		}
		return true
	}
	start := func(k string, keyboard bool, y float32) {
		if st.active >= 0 || !locate(k) {
			return
		}
		st.lifted, st.keyboard, st.origin = k, keyboard, y
		top.Jump(rows[k].box.LayoutBounds().Y)
		lift.Set(rows[k])
		moving.Set(true)
	}
	shift := func() {
		for i, it := range *items {
			rows[key(it)].shift.Set(sortShiftOf(&st, i, gap))
		}
	}
	drop := func() {
		from, to := st.active, st.over
		if len(st.bounds) != 0 {
			top.Animate(sortSlotTop(&st), sortSettle)
		} else {
			top.Jump(top.Peek())
		}
		reset(from != to)
		if from == to {
			return
		}
		it := (*items)[from]
		next := slices.Delete(slices.Clone(*items), from, from+1)
		*items = slices.Insert(next, to, it)
		if o.OnMove != nil {
			o.OnMove(from, to)
		}
		order.Set(*items)
	}
	list.Children(func() {
		ui.For(order, key, func(it T) {
			k := key(it)
			r := &sortRow{box: ui.Row().Key(k), shift: ui.NewAnimated(0, sortShift)}
			rows[k] = r
			ui.OnCleanup(func() {
				if rows[k] == r {
					delete(rows, k)
				}
			})
			r.box.Style(s.Align(s.Center), s.Width(s.Fill), s.MinWidth(0), ui.LivePose(ui.AnimatedPose{Y: r.shift}),
				s.When(func() bool { return lift.Get() == r && visible() }, s.Opacity(.4))).Children(func() {
				row(it, func() {
					h := IconButton(c, icons.EllipsisVertical, o.Handle, 24, false).Key("sort-handle").Style(s.Radius(12))
					if o.Disabled {
						h.Disabled(true)
						return
					}
					h.Style(s.Cursor(s.CursorGrab), s.Pressed(s.Cursor(s.CursorGrabbing)))
					h.OnPointer(func(ev ui.PointerEvent) {
						if ev.Button != 0 {
							return
						}
						if ev.Kind == ui.PointerPress {
							start(k, false, ev.Window.Y)
							return
						}
						if st.active < 0 || st.keyboard || st.lifted != k || !locate(k) {
							return
						}
						if ev.Kind == ui.PointerCancel || len(st.bounds) == 0 {
							cancel()
							return
						}
						dy := ev.Window.Y - st.origin
						top.Jump(max(0, st.bounds[st.active].Y+dy))
						st.over = sortOver(st.bounds, st.active, dy)
						if ev.Kind == ui.PointerRelease {
							drop()
						} else {
							shift()
						}
					})
					h.OnKey(func(ev ui.KeyEvent) bool {
						if ev.Mods != 0 {
							return false
						}
						activate := ev.Key == ui.KeyEnter || ev.Key == ui.KeySpace
						if st.active < 0 {
							if activate && !ev.Repeat {
								start(k, true, 0)
							}
							return activate
						}
						if !st.keyboard || st.lifted != k || !locate(k) {
							return false
						}
						switch ev.Key {
						case ui.KeyEnter, ui.KeySpace:
							if !ev.Repeat {
								drop()
							}
							return true
						case ui.KeyUp:
							st.over = max(0, st.over-1)
						case ui.KeyDown:
							st.over = min(len(*items)-1, st.over+1)
						case ui.KeyEscape:
							cancel()
							return true
						default:
							return false
						}
						if len(st.bounds) != 0 {
							top.Set(sortSlotTop(&st))
							shift()
						}
						return true
					})
				})
			})
			ui.Show(func() bool { return lift.Get() == r && visible() }, func() {
				b := r.box.LayoutBounds()
				ui.Overlay(func() {
					lifted := ui.Row().Key("sortable-overlay").IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(b.X), s.Top(0), s.Width(b.W), s.Align(s.Center), ui.LivePose(ui.AnimatedPose{Y: top}))
					if o.Divided {
						Floating(c, lifted.Style(s.Left(b.X-sortLift), s.Width(b.W+2*sortLift), s.PaddingX(sortLift)))
					}
					lifted.Children(func() {
						row(it, func() {
							IconButton(c, icons.EllipsisVertical, "", 24, false).Key("sort-handle").Style(s.Radius(12)).TabStop(false)
						})
					})
				})
			})
		})
	})
	return list
}

func sortOver(bounds []ui.Rect, active int, dy float32) int {
	center := bounds[active].Y + bounds[active].H/2 + dy
	best := active
	for i, b := range bounds {
		if abs32(b.Y+b.H/2-center) < abs32(bounds[best].Y+bounds[best].H/2-center) {
			best = i
		}
	}
	return best
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func sortSlotTop(st *sortState) float32 {
	a, o := st.bounds[st.active], st.bounds[st.over]
	if st.over > st.active {
		return o.Y + o.H - a.H
	}
	return o.Y
}

func sortShiftOf(st *sortState, i int, gap float32) float32 {
	if st.active < 0 || len(st.bounds) <= max(st.active, st.over, i) {
		return 0
	}
	room := st.bounds[st.active].H + gap
	switch {
	case i == st.active:
		return sortSlotTop(st) - st.bounds[st.active].Y
	case st.active < i && i <= st.over:
		return -room
	case st.over <= i && i < st.active:
		return room
	}
	return 0
}
