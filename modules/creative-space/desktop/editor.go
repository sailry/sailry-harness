package desktop

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// The camera stores the world point at the center, so resizing a pane does
// not change the placement of new nodes relative to the viewport.
type editor struct {
	tab                 *canvasTab
	preview             func(string) ui.ImageSource
	beforeChange        func()
	canvasID            string
	x, y, zoom          float64
	width, height       float64
	pendingFit, waiting bool
	primary             string
	focusNode           string
	selected            map[string]bool
	drag                *editorDrag
	menu                nodeMenuTarget
}

func (e *editor) close()                     { *e = editor{} }
func (e *editor) center() (float64, float64) { return e.x, e.y }

// worldAt takes local viewport DIP, not window coordinates.
func (e *editor) worldAt(x, y float64) (float64, float64) {
	if e.zoom == 0 {
		return e.center()
	}
	return e.x + (x-e.width/2)/e.zoom, e.y + (y-e.height/2)/e.zoom
}

// selectedIDs is an independent snapshot in canvas order. A workspace
// selection change may precede render; do not reuse stale secondary IDs.
func (e *editor) selectedIDs(canvas *model.Canvas, primary string) []string {
	if canvas == nil || primary == "" {
		return nil
	}
	multi := canvas.ID == e.canvasID && primary == e.primary
	var ids []string
	for i := range canvas.Nodes {
		id := canvas.Nodes[i].ID
		if id == primary || (multi && e.selected[id]) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (e *editor) fit() {
	e.pendingFit = true
	e.drag = nil
}

func (e *editor) fitNodes(nodes []model.Node) {
	e.pendingFit = false
	e.x, e.y, e.zoom = 0, 0, 1
	if len(nodes) == 0 {
		return
	}
	left, top := nodes[0].X, nodes[0].Y
	right, bottom := left, top
	for _, n := range nodes {
		left, top = min(left, n.X), min(top, n.Y)
		right, bottom = max(right, n.X+n.W), max(bottom, n.Y+n.H)
	}
	e.x, e.y = (left+right)/2, (top+bottom)/2
	w, h := e.width, e.height
	e.zoom = min(1, max(w-64, w*.75)/max(1, right-left), max(h-64, h*.75)/max(1, bottom-top))
}

func (e *editor) zoomAt(ev ui.InputEvent, factor float64) {
	if !(factor > 0) {
		return
	}
	next := min(5, max(min(e.zoom, .05), e.zoom*factor))
	delta := 1/e.zoom - 1/next
	e.x += (float64(ev.X) - e.width/2) * delta
	e.y += (float64(ev.Y) - e.height/2) * delta
	e.zoom = next
}

func (e *editor) rect(n model.Node) ui.Rect {
	if e.drag != nil {
		n = e.drag.preview(n)
	}
	return ui.Rect{X: float32((n.X-e.x)*e.zoom + e.width/2), Y: float32((n.Y-e.y)*e.zoom + e.height/2),
		W: float32(n.W * e.zoom), H: float32(n.H * e.zoom)}
}

// A single input surface keeps capture across card boundaries. Hit testing
// mirrors paint order: handles, then cards, then the frames underneath.
func (e *editor) hit(nodes []model.Node, x, y float32) (string, bool) {
	var frame, card string
	for i := len(nodes) - 1; i >= 0; i-- {
		n := nodes[i]
		r := e.rect(n)
		if e.selected[n.ID] && editorHandle(r).Contains(x, y) {
			return n.ID, true
		}
		if !r.Contains(x, y) {
			continue
		}
		if n.Kind != "frame" {
			if card == "" {
				card = n.ID
			}
		} else if frame == "" {
			frame = n.ID
		}
	}
	if card != "" {
		return card, false
	}
	return frame, false
}

func (e *editor) selectOnly(id string) {
	e.primary, e.selected = id, make(map[string]bool)
	if id != "" {
		e.selected[id] = true
	}
}

func (e *editor) toggleNode(nodes []model.Node, id string) {
	if !e.selected[id] {
		e.selected[id], e.primary = true, id
		return
	}
	delete(e.selected, id)
	if id == e.primary {
		e.primary = ""
		for _, n := range nodes {
			if e.selected[n.ID] {
				e.primary = n.ID
				break
			}
		}
	}
}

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

// Positions stay in the draft's absolute coordinates. The transient preview
// never mutates that draft, so a canceled drag needs no rollback and a
// successful one is one change for the workspace's undo stack.
type editorDrag struct {
	id                       string
	startX, startY           float32
	cameraX, cameraY         float64
	dx, dy                   float64
	left, top, right, bottom float64
	middle, resize, moved    bool
	marquee, additive        bool
	box                      ui.Rect
	moving                   map[string]bool
	cardsOnly                bool
	drop                     string
}

// Cards need only intersect the marquee. Frames must be fully enclosed so
// selecting a few cards inside one does not bring all its children along.
func (d *editorDrag) includes(r ui.Rect, frame bool) bool {
	b := d.box
	if frame {
		return b.X <= r.X && b.Y <= r.Y && b.X+b.W >= r.X+r.W && b.Y+b.H >= r.Y+r.H
	}
	return b.X < r.X+r.W && b.Y < r.Y+r.H && b.X+b.W > r.X && b.Y+b.H > r.Y
}

func (e *editor) selectBox(nodes []model.Node, d *editorDrag) {
	if !d.additive {
		e.selectOnly("")
	}
	for _, n := range nodes {
		if d.includes(e.rect(n), n.Kind == "frame") {
			e.selected[n.ID] = true
			if e.primary == "" {
				e.primary = n.ID
			}
		}
	}
}

func (d *editorDrag) preview(n model.Node) model.Node {
	if !d.moved || d.id == "" || d.marquee {
		return n
	}
	if d.resize && n.ID == d.id {
		n.W = min(1e7, max(min(96, n.W), n.W+d.dx))
		n.H = min(1e7, max(min(56, n.H), n.H+d.dy))
	} else if d.moving[n.ID] {
		n.X += max(-1e8-d.left, min(1e8-d.right, d.dx))
		n.Y += max(-1e8-d.top, min(1e8-d.bottom, d.dy))
	}
	return n
}

func (e *editor) input(ev ui.InputEvent, canvas *model.Canvas, selectNode func(string), changed func(), edit func(string)) bool {
	d := e.drag
	switch ev.Kind {
	case ui.InputZoom, ui.InputScroll:
		if d != nil {
			return true
		}
		if ev.Kind == ui.InputZoom {
			e.zoomAt(ev, float64(ev.Scale))
		} else if ev.DY == 0 || (ev.Precise && ev.Mods&(ui.Ctrl|ui.Cmd) == 0) {
			e.x += float64(ev.DX) / e.zoom
			e.y += float64(ev.DY) / e.zoom
		} else {
			e.zoomAt(ev, math.Exp(-float64(ev.DY)*.004))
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
