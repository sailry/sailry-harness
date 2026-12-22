package desktop

import (
	"image"
	"image/color"
	"math"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

type editorFixture struct {
	e                editor
	canvas           model.Canvas
	view             *ui.Tester
	selected, edited string
	changes          int
}

func newEditorFixture(t *testing.T) *editorFixture {
	t.Helper()
	// The frame is deliberately last, and the unparented card overlaps it.
	f := &editorFixture{canvas: model.Canvas{ID: "board", Name: "Board", Nodes: []model.Node{
		{ID: "a", Name: "Brief", Kind: "text", Text: "Night sky", Parent: "f", X: 50, Y: 60, W: 160, H: 100},
		{ID: "b", Name: "Photo", Kind: "image", Path: "art/stars.png", X: 300, Y: 60, W: 160, H: 100},
		{ID: "f", Name: "Scene", Kind: "frame", X: 0, Y: 0, W: 500, H: 300},
	}, Edges: []model.Edge{{From: "a", To: "b", Kind: "sequence"}}}}
	f.view = ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			ui.Box().Style(st.Height(40), st.Width(st.Fill))
			f.e.render(c, &f.canvas, f.selected, func(id string) { f.selected = id }, func() { f.changes++ }, func(id string) { f.edited = id })
		})
	}, 800, 640)
	t.Cleanup(f.view.Close)
	t.Cleanup(f.e.close)
	f.view.Frame()
	f.view.Frame()
	if !f.view.HasText("Brief") || !f.view.HasText("Night sky") || !f.view.HasText("art/stars.png") || !f.view.HasText("Scene") {
		t.Fatalf("missing card contents: %q, viewport %v x %v", f.view.Texts(), f.e.width, f.e.height)
	}
	return f
}

func TestEditorHoverKeepsWorld(t *testing.T) {
	v := newEditorFixture(t).view
	before := len(v.Remakes())
	fill := v.Image().RGBAAt(250, 316)
	for i := range 12 {
		x := float32(220)
		if i%2 == 1 {
			x = 480
		}
		v.MoveTo(ui.Point{X: x, Y: 270})
		v.Frame()
		if tinted := v.Image().RGBAAt(250, 316) != fill; tinted != (i%2 == 0) {
			t.Fatalf("wrong card tint after move %d", i)
		}
	}
	for _, r := range v.Remakes()[before:] {
		if r.Remade() {
			t.Fatalf("hover replaced the world: %+v", r)
		}
	}
}

func TestEditorImagePreview(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	pic := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			pic.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	bitmap := ui.NewBitmap(pic)
	defer bitmap.ReleasePixels()
	f.canvas.Nodes = append(f.canvas.Nodes,
		model.Node{ID: "off", Kind: "image", Path: "off.png", X: 1200, W: 160, H: 100},
		model.Node{ID: "tiny", Kind: "image", Path: "tiny.png", W: 40, H: 60},
		model.Node{ID: "clip", Kind: "video", Path: "clip.mp4", Y: 180, W: 150, H: 90},
	)
	var ready bool
	f.e.preview = func(path string) ui.ImageSource {
		if path != "art/stars.png" {
			t.Fatalf("unexpected preview request for %q", path)
		}
		if ready {
			return bitmap
		}
		return nil
	}
	f.e.redraw()
	v.Frame()
	if !v.HasText("art/stars.png") {
		t.Fatal("missing path fallback while loading")
	}
	ready = true
	f.e.redraw()
	v.Frame()
	if v.HasText("art/stars.png") || !v.HasText("Photo") {
		t.Fatalf("preview should replace only the path: %q", v.Texts())
	}
	img := v.Image()
	red := func(x int) bool {
		r, g, b, _ := img.At(x, 315).RGBA()
		return r > 60000 && g < 1000 && b < 1000
	}
	if !red(530) || red(475) {
		t.Fatal("expected a centered, aspect-fit image under the title")
	}
	f.e.close()
	if f.e.preview != nil {
		t.Fatal("close retained the workspace callback")
	}
}

func TestEditorSelectionAndEdit(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	v.ClickAt(ui.Point{X: 220, Y: 270})
	v.Frame()
	if f.selected != "a" || f.edited != "" {
		t.Fatalf("single click: selected %q, edited %q", f.selected, f.edited)
	}
	v.PressButton(ui.Point{X: 220, Y: 270}, 0, 2)
	v.ReleaseButton(ui.Point{X: 220, Y: 270}, 0)
	v.Frame()
	if f.edited != "a" {
		t.Fatalf("double click: edited %q", f.edited)
	}
	v.HoldModifiers(ui.Shift)
	v.ClickAt(ui.Point{X: 480, Y: 270})
	v.HoldModifiers(0)
	v.Frame()
	if f.selected != "b" || !f.e.selected["a"] {
		t.Fatalf("multiple selection: %v", f.e.selected)
	}
	v.HoldModifiers(ui.Shift)
	v.ClickAt(ui.Point{X: 480, Y: 270})
	v.HoldModifiers(0)
	v.Frame()
	if f.selected != "a" || f.e.selected["b"] {
		t.Fatalf("toggle: %v", f.e.selected)
	}
	v.ClickAt(ui.Point{X: 10, Y: 80})
	v.Frame()
	if f.selected != "" || len(f.e.selected) != 0 || f.changes != 0 {
		t.Fatal("click on empty space should only clear selection")
	}
}

func TestEditorMoveFrameAndSelection(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	v.ClickAt(ui.Point{X: 220, Y: 270})
	v.HoldModifiers(ui.Shift)
	v.ClickAt(ui.Point{X: 170, Y: 210})
	v.HoldModifiers(0)
	v.Frame()
	v.PressButton(ui.Point{X: 170, Y: 210}, 0, 1)
	v.MoveTo(ui.Point{X: 200, Y: 230})
	v.Frame()
	if f.canvas.Nodes[0].X != 50 || f.changes != 0 || f.e.rect(f.canvas.Nodes[0]).X != 230 {
		t.Fatal("a drag must preview without committing")
	}
	v.ReleaseButton(ui.Point{X: 200, Y: 230}, 0)
	v.Frame()
	a, b, frame := f.canvas.Nodes[0], f.canvas.Nodes[1], f.canvas.Nodes[2]
	if a.X != 80 || a.Y != 80 || frame.X != 30 || frame.Y != 20 || b.X != 300 || b.Y != 60 || f.changes != 1 {
		t.Fatalf("bad frame movement: %+v (%d changes)", f.canvas.Nodes, f.changes)
	}
	v.ClickAt(ui.Point{X: 480, Y: 270})
	v.HoldModifiers(ui.Shift)
	v.ClickAt(ui.Point{X: 270, Y: 300})
	v.HoldModifiers(0)
	v.Frame()
	v.PressButton(ui.Point{X: 480, Y: 270}, 0, 1)
	v.MoveTo(ui.Point{X: 420, Y: 260})
	v.ReleaseButton(ui.Point{X: 420, Y: 260}, 0)
	v.Frame()
	if f.canvas.Nodes[0].X != 20 || f.canvas.Nodes[1].X != 240 || f.canvas.Nodes[2] != frame || f.changes != 2 {
		t.Fatalf("group move: %+v", f.canvas.Nodes)
	}
}

func TestEditorFrameMembership(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	v.PressButton(ui.Point{X: 170, Y: 210}, 0, 1)
	v.MoveTo(ui.Point{X: 160, Y: 230})
	v.ReleaseButton(ui.Point{X: 160, Y: 230}, 0)
	v.Frame()
	a, b, frame := f.canvas.Nodes[0], f.canvas.Nodes[1], f.canvas.Nodes[2]
	if frame.X != -10 || frame.Y != 20 || a.X != 40 || a.Y != 80 || b.X != 300 || b.Y != 60 || f.changes != 1 {
		t.Fatalf("only explicit members should follow their frame: %+v", f.canvas.Nodes)
	}
}

func TestEditorRelations(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	f.canvas.Edges = nil
	f.e.redraw()
	v.Frame()
	// Inspect the horizontal gap between cards, not the text or icons.
	strip := func() string {
		img := v.Image()
		var pixels []byte
		for x := 365; x < 448; x++ {
			r, g, b, _ := img.At(x, 300).RGBA()
			pixels = append(pixels, byte(r>>8), byte(g>>8), byte(b>>8))
		}
		return string(pixels)
	}
	seen := map[string]string{strip(): "no edge"}
	for _, kind := range []string{"reference", "derived", "sequence"} {
		f.canvas.Edges = []model.Edge{{From: "a", To: "b", Kind: kind}}
		f.e.redraw()
		v.Frame()
		pixels := strip()
		if other := seen[pixels]; other != "" {
			t.Fatalf("%s rendered like %s", kind, other)
		}
		seen[pixels] = kind
	}
}

func TestEditorResizeAndCancel(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	v.ClickAt(ui.Point{X: 220, Y: 270})
	v.Frame()
	v.PressButton(ui.Point{X: 360, Y: 350}, 0, 1)
	v.MoveTo(ui.Point{X: 380, Y: 380})
	v.CancelPress()
	v.Frame()
	if f.changes != 0 || f.canvas.Nodes[0].W != 160 || f.e.drag != nil {
		t.Fatal("cancel left an active or committed resize")
	}
	v.PressButton(ui.Point{X: 360, Y: 350}, 0, 1)
	v.MoveTo(ui.Point{X: 390, Y: 370})
	v.ReleaseButton(ui.Point{X: 390, Y: 370}, 0)
	v.Frame()
	if a := f.canvas.Nodes[0]; a.W != 190 || a.H != 120 || a.X != 50 || f.changes != 1 {
		t.Fatalf("resize: %+v", a)
	}
	v.ClickAt(ui.Point{X: 170, Y: 210})
	v.Frame()
	v.PressButton(ui.Point{X: 650, Y: 490}, 0, 1)
	v.MoveTo(ui.Point{X: 850, Y: 680})
	v.ReleaseButton(ui.Point{X: 850, Y: 680}, 0)
	v.Frame()
	if frame := f.canvas.Nodes[2]; frame.W != 700 || frame.H != 490 || f.canvas.Nodes[0].X != 50 || f.changes != 2 {
		t.Fatalf("captured frame resize: %+v", f.canvas.Nodes)
	}
}

func TestEditorPanZoomAndFit(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	v.PressButton(ui.Point{X: 40, Y: 75}, 0, 1)
	v.MoveTo(ui.Point{X: 160, Y: 145})
	v.ReleaseButton(ui.Point{X: 160, Y: 145}, 0)
	v.Frame()
	if x, y := f.e.center(); x != 130 || y != 80 {
		t.Fatalf("pan center: %v,%v", x, y)
	}
	v.Pinch(ui.Point{X: 320, Y: 320}, 2)
	v.Frame()
	if r := f.e.rect(f.canvas.Nodes[0]); r.X != 320 || r.Y != 280 || r.W != 320 {
		t.Fatalf("pinch anchor moved: %v", r)
	}
	v.PressButton(ui.Point{X: 360, Y: 350}, 0, 1)
	v.MoveTo(ui.Point{X: 440, Y: 390})
	v.ReleaseButton(ui.Point{X: 440, Y: 390}, 0)
	v.Frame()
	if a := f.canvas.Nodes[0]; a.X != 90 || a.Y != 80 {
		t.Fatalf("expected scaled world drag: %+v", a)
	}
	v.Wheel(ui.Point{X: 460, Y: 350}, 0, -60, false, 0)
	v.Frame()
	if f.e.zoom <= 2 {
		t.Fatalf("wheel did not zoom in: %v", f.e.zoom)
	}
	f.canvas.Nodes[0].X = -10000
	f.e.fit()
	v.Frame()
	if x, y := f.e.center(); x != -4750 || y != 150 || f.e.zoom >= 1 || f.changes != 1 {
		t.Fatalf("fit center: %v,%v, zoom %v", x, y, f.e.zoom)
	}
	if r := f.e.rect(f.canvas.Nodes[0]); math.Abs(float64(r.X)-32) > .01 {
		t.Fatalf("fit margin: %v", r)
	}
}
