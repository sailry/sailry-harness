//go:build !mygo1

package desktop

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func (e *editor) press(canvas *model.Canvas, ev ui.InputEvent) {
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

func (e *editor) input(ev ui.InputEvent, canvas *model.Canvas, selectNode func(string), changed func(), edit func(string)) bool {
	d := e.drag
	switch ev.Kind {
	case ui.InputZoom, ui.InputScroll:
		if d != nil {
			return true
		}
		if ev.Kind == ui.InputZoom {
			e.zoomAt(ev.X, ev.Y, float64(ev.Scale))
		} else if ev.DY == 0 || (ev.Precise && ev.Mods&(ui.Ctrl|ui.Cmd) == 0) {
			e.x += float64(ev.DX) / e.zoom
			e.y += float64(ev.DY) / e.zoom
		} else {
			e.zoomAt(ev.X, ev.Y, math.Exp(-float64(ev.DY)*.004))
		}
		return true
	case ui.InputPointerDown:
		if d != nil || ev.Button != 0 && ev.Button != 2 {
			return false
		}
		e.press(canvas, ev)
		if !e.drag.marquee && e.drag.id != "" && selectNode != nil {
			selectNode(e.primary)
		}
		return true
	case ui.InputPointerMove, ui.InputPointerUp:
		if d == nil {
			return false
		}
	default:
		return false
	}
	if ev.Kind == ui.InputPointerUp {
		e.drag = nil
	}
	if ev.Canceled {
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
	if ev.Kind != ui.InputPointerUp || d.middle {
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
	p := theme.Of(c)
	stage := ui.Box(c.Key("creative-editor")).Grow(1).FillWidth().MinHeight(0).Clip().Background(p.Background).Label(canvas.Name)
	bounds := stage.Bounds()
	if bounds.W <= 0 || bounds.H <= 0 {
		if !e.waiting {
			c.Invalidate()
			e.waiting = true
		}
		return
	}
	e.waiting = false
	e.width, e.height = float64(bounds.W), float64(bounds.H)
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
	stage.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && ev.Button == 1 {
			e.targetMenu(canvas, ev)
			return false // Let MyGo open the innermost menu, including text editing.
		}
		if e.tab != nil && e.tab.inline != nil && (ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputZoom || ev.Kind == ui.InputScroll) {
			if !e.tab.finishInline(c, false) {
				return true
			}
		}
		return e.zoom > 0 && e.canvasID == canvas.ID && e.input(ev, canvas, selectNode, changed, edit)
	})
	if e.tab != nil && e.tab.inline == nil {
		stage.ContextMenu(func(m *ui.Menu) { e.nodeMenu(c, m, canvas, edit) })
	}
	cursor := ui.CursorGrab
	var hover string
	if e.drag != nil {
		cursor = ui.CursorGrabbing
		if e.drag.marquee {
			cursor = ui.CursorCrosshair
		} else if e.drag.resize {
			cursor = ui.CursorResizeNWSE
		}
	} else if x, y, ok := stage.PointerPosition(); ok {
		var resize bool
		hover, resize = e.hit(canvas.Nodes, x, y)
		if resize {
			cursor = ui.CursorResizeNWSE
		} else if hover != "" {
			cursor = ui.CursorMove
		}
	}
	stage.Cursor(cursor)
	e.paint(c, stage, p, canvas, hover)
}

func (p *previewCache) previewReady(c *ui.Context) { c.Invalidate() }
