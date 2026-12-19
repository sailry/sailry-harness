package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// The camera stores the world point at the center, so resizing a pane does
// not change the placement of new nodes relative to the viewport.
type editor struct {
	tab                 *canvasTab
	preview             func(string) ui.ImageSource
	beforeChange        func()
	repaint             func()
	stage               ui.Element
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

func (e *editor) redraw() {
	if e.repaint != nil {
		e.repaint()
	}
}

func (e *editor) fit() {
	defer e.redraw()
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

func (e *editor) zoomAt(x, y float32, factor float64) {
	if !(factor > 0) {
		return
	}
	next := min(5, max(min(e.zoom, .05), e.zoom*factor))
	delta := 1/e.zoom - 1/next
	e.x += (float64(x) - e.width/2) * delta
	e.y += (float64(y) - e.height/2) * delta
	e.zoom = next
}

func (e *editor) rect(n model.Node) ui.Rect {
	if e.drag != nil {
		n = e.drag.preview(n)
	}
	return ui.Rect{X: float32((n.X-e.x)*e.zoom + e.width/2), Y: float32((n.Y-e.y)*e.zoom + e.height/2),
		W: float32(n.W * e.zoom), H: float32(n.H * e.zoom)}
}

func inside(r ui.Rect, x, y float32) bool { return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H }

// A single input surface keeps capture across card boundaries. Hit testing
// mirrors paint order: handles, then cards, then the frames underneath.
func (e *editor) hit(nodes []model.Node, x, y float32) (string, bool) {
	var frame, card string
	for i := len(nodes) - 1; i >= 0; i-- {
		n := nodes[i]
		r := e.rect(n)
		if e.selected[n.ID] && inside(editorHandle(r), x, y) {
			return n.ID, true
		}
		if !inside(r, x, y) {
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
