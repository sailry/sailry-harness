//go:build mygo1

package desktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestGroupRoundTrip(t *testing.T) {
	f := newEditorFixture(t)
	tab := &canvasTab{canvas: f.canvas.Clone(), selected: "a"}
	e := &tab.editor
	e.canvasID = tab.canvas.ID
	e.selectOnly("a")
	if tab.canGroup() {
		t.Fatal("a single member cannot form a group")
	}
	e.selected["f"] = true
	if tab.canGroup() {
		t.Fatal("frames cannot be nested")
	}
	delete(e.selected, "f")
	e.selected["b"] = true
	if !tab.canGroup() {
		t.Fatal("multiple cards on this canvas should be groupable")
	}
	original := tab.canvas.Clone()
	groupView := ui.NewTester(func() { tab.group(ui.Current()) }, 400, 300)
	t.Cleanup(groupView.Close)
	groupView.Frame()
	frame := tab.node(tab.selected)
	if frame == nil || frame.Kind != "frame" || frame.ID == "f" || len(tab.undo) != 1 || tab.canvas.Validate() != nil {
		t.Fatalf("invalid group: %+v", tab.canvas)
	}
	for _, id := range []string{"a", "b"} {
		n := tab.node(id)
		if n.Parent != frame.ID || frame.X >= n.X || frame.Y >= n.Y || n.X+n.W >= frame.X+frame.W || n.Y+n.H >= frame.Y+frame.H {
			t.Fatalf("frame %+v does not enclose %+v", frame, n)
		}
	}
	grouped := tab.canvas.Clone()
	tab.ungroup()
	if len(tab.undo) != 2 || !slices.Equal(e.selectedIDs(&tab.canvas, tab.selected), []string{"a", "b"}) {
		t.Fatal("ungroup should leave the released members selected")
	}
	want := original.Clone()
	want.Nodes[0].Parent = ""
	if !sameContents(want, tab.canvas) {
		t.Fatalf("lost members, edges or geometry: %+v", tab.canvas)
	}
	tab.undoLast()
	if !sameContents(grouped, tab.canvas) {
		t.Fatal("undo ungroup did not restore group")
	}
	tab.undoLast()
	if !sameContents(original, tab.canvas) || !tab.redoChange() || !sameContents(grouped, tab.canvas) {
		t.Fatal("group undo/redo failed")
	}
}

func TestGroupDropAndUndo(t *testing.T) {
	f := newEditorFixture(t)
	tab := &canvasTab{canvas: f.canvas.Clone()}
	e := &tab.editor
	e.canvasID, e.zoom, e.width, e.height = tab.canvas.ID, 2, 2000, 1000
	e.x, e.y = 500, 250
	e.selectOnly("")
	var before model.Canvas
	e.beforeChange = func() { before = tab.canvas.Clone() }
	input := func(kind ui.PointerEventKind, x, y float32) {
		e.input(ui.PointerEvent{Kind: kind, X: x * 2, Y: y * 2}, &tab.canvas, func(id string) { tab.selected = id }, func() { tab.checkpoint(before) }, nil)
	}
	input(ui.PointerPress, 80, 80)
	input(ui.PointerMove, 570, 100)
	if e.drag.drop != "" || tab.node("a").Parent != "f" || len(tab.undo) != 0 {
		t.Fatal("preview should not commit a change")
	}
	input(ui.PointerRelease, 570, 100)
	if a := tab.node("a"); a.Parent != "" || a.X != 540 || a.Y != 80 || len(tab.undo) != 1 {
		t.Fatalf("bad detach at zoom 2: %+v", a)
	}
	detached := tab.canvas.Clone()
	input(ui.PointerPress, 570, 100)
	input(ui.PointerMove, 350, 250)
	if e.drag.drop != "f" || !sameContents(tab.canvas, detached) {
		t.Fatal("missing destination highlight or premature commit")
	}
	input(ui.PointerRelease, 350, 250)
	if a := tab.node("a"); a.Parent != "f" || a.X != 320 || a.Y != 230 || tab.node("f").H < a.Y+a.H || len(tab.undo) != 2 {
		t.Fatalf("bad drop: %+v", tab.canvas)
	}
	tab.undoLast()
	if !sameContents(detached, tab.canvas) {
		t.Fatal("undo must restore membership and frame size together")
	}
	tab.undoLast()
	if !sameContents(f.canvas, tab.canvas) {
		t.Fatal("undo detach did not restore old frame")
	}
}

func TestGroupDoubleClickTargets(t *testing.T) {
	f := newEditorFixture(t)
	tab := &canvasTab{canvas: f.canvas.Clone()}
	e := &tab.editor
	e.tab, e.canvasID, e.zoom = tab, tab.canvas.ID, 2
	e.x, e.y, e.width, e.height = 300, 200, 1400, 900
	var edited string
	double := func(x, y float32) {
		edited = ""
		for _, kind := range []ui.PointerEventKind{ui.PointerPress, ui.PointerRelease} {
			e.input(ui.PointerEvent{Kind: kind, X: x, Y: y, Clicks: 2}, &tab.canvas, func(id string) { tab.selected = id }, nil, func(id string) { edited = id })
		}
	}
	double(180, 70)
	if edited != "f" || tab.inline != nil {
		t.Fatal("frame title must rename")
	}
	double(260, 210)
	if edited != "a" || tab.inline != nil {
		t.Fatal("card should win over frame")
	}
	double(400, 550)
	if d := tab.inline; d == nil || d.node.Parent != "f" || d.node.X != 150 || d.node.Y != 250 || edited != "" {
		t.Fatalf("blank frame body is not a world-space insertion: %+v", d)
	}
	tab.finishInline(nil, true)
	double(1300, 550)
	if d := tab.inline; d == nil || d.node.Parent != "" || d.node.X != 600 || d.node.Y != 250 || edited != "" {
		t.Fatalf("blank stage is not a world-space insertion: %+v", d)
	}
}

func TestGroupDropCancelAndTransfer(t *testing.T) {
	f := newEditorFixture(t)
	f.canvas.Nodes = append(f.canvas.Nodes, model.Node{ID: "front", Kind: "frame", Name: "Front", X: 260, Y: 110, W: 240, H: 190})
	v := f.view
	v.Frame()
	original := f.canvas.Clone()
	v.PressButton(ui.Point{X: 220, Y: 270}, 0, 1)
	v.MoveTo(ui.Point{X: 490, Y: 390})
	v.Frame()
	if f.e.drag == nil || f.e.drag.drop != "front" || !sameContents(original, f.canvas) {
		t.Fatal("expected the foremost frame preview without mutation")
	}
	v.CancelPress()
	v.Frame()
	if f.e.drag != nil || f.changes != 0 || !sameContents(original, f.canvas) {
		t.Fatal("cancelled drop changed the board")
	}
	v.PressButton(ui.Point{X: 220, Y: 270}, 0, 1)
	v.MoveTo(ui.Point{X: 490, Y: 390})
	v.ReleaseButton(ui.Point{X: 490, Y: 390}, 0)
	v.Frame()
	if f.canvas.Nodes[0].Parent != "front" || f.canvas.Nodes[2] != original.Nodes[2] || f.changes != 1 {
		t.Fatalf("transfer did not switch frames atomically: %+v", f.canvas)
	}
}

func TestGroupArrangeUndo(t *testing.T) {
	f := newEditorFixture(t)
	tab := &canvasTab{canvas: f.canvas.Clone(), selected: "f"}
	tab.arrange()
	if len(tab.undo) != 1 || tab.node("a").X == f.canvas.Nodes[0].X || *tab.node("b") != f.canvas.Nodes[1] {
		t.Fatalf("arrange must only change selected frame contents: %+v", tab.canvas)
	}
	tab.undoLast()
	if !sameContents(f.canvas, tab.canvas) {
		t.Fatal("arrange must be a single undo step")
	}
}
