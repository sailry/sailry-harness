package desktop

import (
	"math"
	"slices"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func (e *editor) press(canvas *model.Canvas, ev ui.PointerEvent) {
	d := &editorDrag{startX: ev.X, startY: ev.Y, cameraX: e.x, cameraY: e.y}
	e.drag = d
	if ev.Button == 2 {
		d.middle = true
		return
	}
	d.id, d.resize = e.hit(canvas.Nodes, ev.X, ev.Y)
	// Delay modifier-click toggles until release. A modifier drag can
	// start even inside a frame without moving it or changing selection.
	d.additive = ev.Mods&(ui.Ctrl|ui.Cmd) != 0
	d.marquee = !d.resize && (d.additive || ev.Mods&ui.Shift != 0)
	if d.id == "" || d.marquee {
		return
	}
	if !e.selected[d.id] {
		e.selectOnly(d.id)
	}
	e.primary = d.id
	e.selected[d.id] = true
	// Frames cannot nest. Apply one delta for a selected node or its
	// selected parent, bounded as a group so children cannot drift apart.
	if !d.resize {
		d.moving = make(map[string]bool)
		d.cardsOnly = true
		for _, n := range canvas.Nodes {
			if e.selected[n.ID] || e.selected[n.Parent] {
				if n.Kind == "frame" {
					d.cardsOnly = false
				}
				d.moving[n.ID] = true
				d.left, d.top = min(d.left, n.X), min(d.top, n.Y)
				d.right, d.bottom = max(d.right, n.X), max(d.bottom, n.Y)
			}
		}
	}
}

func (e *editor) input(ev ui.PointerEvent, canvas *model.Canvas, selectNode func(string), changed func(), edit func(string)) bool {
	d := e.drag
	switch ev.Kind {
	case ui.PointerPress:
		if d != nil || ev.Button != 0 && ev.Button != 2 {
			return false
		}
		e.press(canvas, ev)
		if !e.drag.marquee && e.drag.id != "" && selectNode != nil {
			selectNode(e.primary)
		}
		return true
	case ui.PointerMove, ui.PointerRelease, ui.PointerCancel:
		if d == nil {
			return false
		}
	default:
		return false
	}
	if ev.Kind == ui.PointerRelease {
		e.drag = nil
	}
	if ev.Kind == ui.PointerCancel {
		e.drag = nil
		e.x, e.y = d.cameraX, d.cameraY
		return true
	}
	dx, dy := float64(ev.X-d.startX), float64(ev.Y-d.startY)
	if d.moved || dx*dx+dy*dy >= 9 {
		d.moved = true
		d.dx, d.dy = dx/e.zoom, dy/e.zoom
		if d.marquee {
			d.box = ui.Rect{X: min(d.startX, ev.X), Y: min(d.startY, ev.Y), W: float32(math.Abs(dx)), H: float32(math.Abs(dy))}
		} else if d.id == "" {
			e.x, e.y = d.cameraX-d.dx, d.cameraY-d.dy
		} else if d.cardsOnly {
			d.drop = e.dropFrame(canvas.Nodes, ev.X, ev.Y)
		}
	}
	if ev.Kind != ui.PointerRelease || d.middle {
		return true
	}
	if d.marquee {
		if d.moved {
			e.selectBox(canvas.Nodes, d)
		} else if d.id != "" {
			e.toggleNode(canvas.Nodes, d.id)
		}
		if selectNode != nil {
			selectNode(e.primary)
		}
	} else if !d.moved {
		if !d.resize {
			e.selectOnly(d.id)
			if d.id == "" && selectNode != nil {
				selectNode("")
			}
			if ev.Clicks == 2 {
				// The title is drawn at a fixed DIP height. Double-clicking
				// empty space below it adds text rather than renaming the frame.
				blank := d.id == ""
				if e.tab != nil && !blank {
					if n := e.tab.node(d.id); n != nil && n.Kind == "frame" {
						blank = ev.Y >= e.rect(*n).Y+36
					}
				}
				if blank && e.tab != nil {
					e.tab.insertTextAt(e.worldAt(float64(ev.X), float64(ev.Y)))
				} else if d.id != "" && edit != nil {
					edit(d.id)
				}
			}
		}
	} else if d.id != "" && (d.dx != 0 || d.dy != 0) {
		next := d.result(*canvas)
		if sameContents(*canvas, next) || next.Validate() != nil {
			return true
		}
		if e.beforeChange != nil {
			e.beforeChange()
		}
		canvas.Nodes = next.Nodes
		if changed != nil {
			changed()
		}
	}
	return true
}

func (e *editor) render(c *ui.Context, canvas *model.Canvas, selected string, selectNode func(string), changed func(), edit func(string)) {
	if canvas == nil {
		e.close()
		return
	}
	if e.zoom == 0 || e.canvasID != canvas.ID {
		*e = editor{
			tab: e.tab, preview: e.preview, beforeChange: e.beforeChange,
			canvasID: canvas.ID, zoom: 1, pendingFit: true, focusNode: e.focusNode,
		}
	}
	if e.selected == nil || selected != e.primary {
		e.selectOnly(selected)
	}
	// The input surface and text client survive every camera and preview
	// update. Only the visible world layer depends on the camera revision.
	stage := ui.Box().Key("creative-editor").Style(st.Grow(1), st.Width(st.Fill), st.MinHeight(0), st.Overflow(st.Clip), st.Background(func() st.Color { return theme.Of(c).Background })).Label(func() string { e.observe(); return canvas.Name })
	size := stage.Size()
	pose := ui.NewSignal(uint64(0))
	e.repaint = func() { pose.Set(pose.Peek() + 1) }
	// A page-to-split handoff can mount the new stage before retiring the
	// old one. Only the current stage owns the input and preview callbacks.
	e.stage = stage
	ui.OnCleanup(func() {
		if e.stage != stage {
			return
		}
		e.stage = ui.Element{}
		e.drag, e.repaint, e.menu = nil, nil, nodeMenuTarget{}
		e.preview, e.beforeChange = nil, nil
		if t := e.tab; t != nil && t.owner != nil && t.owner.workspace != nil {
			p := t.owner
			if p.previews.key == p.scope && p.previews.canvas == t.canvas.ID {
				p.previews.close()
			}
		}
	})

	ready := func() bool {
		return e.stage == stage && e.zoom > 0 && e.canvasID == canvas.ID && e.width > 0 && e.height > 0
	}
	finish := func() bool { return e.tab == nil || e.tab.inline == nil || e.tab.finishInline(c, false) }
	var pointer ui.Point
	var over bool
	stage.OnPointer(func(ev ui.PointerEvent) {
		if !ready() || ev.Button == 1 || ev.Kind == ui.PointerPress && !finish() {
			return
		}
		pointer = ui.Point{X: ev.X, Y: ev.Y}
		if e.input(ev, canvas, selectNode, changed, edit) {
			if ev.Kind == ui.PointerMove {
				e.redraw()
			} else {
				e.publish()
			}
		}
	}).OnScroll(func(ev ui.ScrollEvent) bool {
		if !ready() || e.drag != nil || !finish() {
			return true
		}
		if ev.DY == 0 || ev.Precise && ev.Mods&(ui.Ctrl|ui.Cmd) == 0 {
			e.x += float64(ev.DX) / e.zoom
			e.y += float64(ev.DY) / e.zoom
		} else {
			e.zoomAt(ev.X, ev.Y, math.Exp(-float64(ev.DY)*.004))
		}
		e.redraw()
		return true
	}).OnPinch(func(ev ui.Pinch) {
		if ready() && e.drag == nil && finish() {
			e.zoomAt(ev.X, ev.Y, float64(ev.Scale))
			e.redraw()
		}
	}).OnMenuPress(func(at ui.Point) {
		bounds := stage.Bounds()
		e.targetMenu(canvas, ui.Point{X: at.X - bounds.X, Y: at.Y - bounds.Y})
		e.publish()
	}).ContextMenu(func(m *ui.Menu) { e.nodeMenu(c, m, canvas, edit) })
	type hit struct {
		id     string
		resize bool
		at     ui.Point
	}
	hover := ui.NewSignal(hit{})
	stage.OnPointerMove(func(x, y float32) {
		over, pointer = true, ui.Point{X: x, Y: y}
		id, resize := e.hit(canvas.Nodes, x, y)
		hover.Set(hit{id, resize, pointer})
	}).OnHover(func(in bool) {
		over = in
		if !in {
			hover.Set(hit{})
		}
	})
	stage.Style(st.Cursor(func() st.CursorShape {
		pose.Get()
		if d := e.drag; d != nil {
			if d.marquee {
				return st.CursorCrosshair
			}
			if d.resize {
				return st.CursorResizeNWSE
			}
			return st.CursorGrabbing
		}
		h := hover.Get()
		if h.resize {
			return st.CursorResizeNWSE
		}
		if h.id != "" {
			return st.CursorMove
		}
		return st.CursorGrab
	}))
	// The draft can change in place without a revision bump. Keep a snapshot
	// of just the painted content, independent of list and save notifications.
	type world struct {
		content           uint64
		selected, editing string
	}
	var nodes []model.Node
	var edges []model.Edge
	var content uint64
	visible := ui.NewMemo(func() world {
		e.observe()
		if !slices.Equal(nodes, canvas.Nodes) || !slices.Equal(edges, canvas.Edges) {
			nodes, edges = slices.Clone(canvas.Nodes), slices.Clone(canvas.Edges)
			content++
		}
		v := world{content: content}
		if t := e.tab; t != nil {
			v.selected = t.selected
			if t.inline != nil {
				v.editing = t.inline.node.ID
			}
		}
		return v
	})
	stage.Children(func() {
		ui.Dynamic(func() {
			pose.Get()
			visible.Get()
			bounds := size.Get()
			if e.stage != stage || bounds.Width <= 0 || bounds.Height <= 0 || e.canvasID != canvas.ID || e.zoom <= 0 {
				return
			}
			e.width, e.height = float64(bounds.Width), float64(bounds.Height)
			if e.pendingFit {
				e.fitNodes(canvas.Nodes)
			}
			if e.focusNode != "" {
				for _, n := range canvas.Nodes {
					if n.ID == e.focusNode {
						e.fitNodes([]model.Node{n})
						break
					}
				}
				e.focusNode = ""
			}
			if t := e.tab; t != nil {
				if t.selected != e.primary {
					e.selectOnly(t.selected)
				}
				if p := t.owner; p != nil && p.workspace != nil && e.preview != nil {
					p.previews.begin(p.ctx, p.services, p.scope, canvas.ID)
					if p.previews.ctx != nil {
						p.previews.repaint = e.redraw
					}
				}
			}
			// Recheck a stationary pointer after a camera change. Moving to
			// another card then updates just the two background bindings.
			initial := hover.Peek()
			hovered := ui.NewSelector(ui.NewMemo(func() string {
				h := hover.Get()
				if h == initial && over && e.drag == nil {
					id, _ := e.hit(canvas.Nodes, pointer.X, pointer.Y)
					return id
				}
				return h.id
			}))
			layer := ui.Box().Key("world").Style(st.Position(st.Absolute), st.Left(0), st.Top(0), st.Right(0), st.Bottom(0)).IgnoreInput(true)
			e.paint(c, layer, theme.Of(c), canvas, hovered.Is)
		})
		if t := e.tab; t != nil {
			ui.DynamicOn(func() *inlineEdit {
				pose.Get()
				e.observe()
				bounds := size.Get()
				if bounds.Width <= 8 || bounds.Height <= 8 || t.inline == nil || t.inline.node.ID == "" {
					return nil
				}
				return t.inline
			}, func(d *inlineEdit) {
				if d != nil {
					t.renderInline(c, d, size)
				}
			})
		}
	})
}

func (e *editor) observe() {
	if t := e.tab; t != nil && t.owner != nil {
		t.owner.workspace.watch()
	}
}

func (e *editor) publish() {
	e.redraw()
	if t := e.tab; t != nil && t.owner != nil {
		t.owner.workspace.publish()
	}
}

func (p *previewCache) previewReady(_ *ui.Context) {
	if p.repaint != nil {
		p.repaint()
	}
}
