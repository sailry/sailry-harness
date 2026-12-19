//go:build mygo1

package mathview

import (
	"image"
	"testing"

	"github.com/caelyreth/untie"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDisplayMath(t *testing.T) {
	r := testRenderer(t)
	const source = `\frac{x^2+1}{y}`
	for _, width := range []float32{200, 32} {
		view := ui.NewTester(func() { Display(ui.Current(), r, source) }, width, 100)
		t.Cleanup(view.Close)
		info, ok := view.AccessByRole(ui.RoleImage, "")
		if !ok || info.Name == "" || info.Name == source || info.Value != source || info.Bounds.W != width {
			t.Fatalf("unexpected formula: %+v", info)
		}
		ink := inkBounds(view.Image())
		if ink.Empty() || ink.Dx() > 80 || ink.Dy() < 10 {
			t.Fatalf("incorrect fraction ink in %v DIP: %v", width, ink)
		}
	}
}

func TestDisplayFallback(t *testing.T) {
	const source = `x^2`
	for _, renderer := range []*Renderer{nil, {}} {
		view := ui.NewTester(func() { Display(ui.Current(), renderer, source) }, 200, 100)
		t.Cleanup(view.Close)
		if _, ok := view.Find(source); !ok {
			t.Fatalf("missing source after render failure: %v", view.Texts())
		}
	}
}

func TestInlineDraw(t *testing.T) {
	r := testRenderer(t)
	obj, ok := r.InlineMath(`\sqrt{x}`, 18)
	if !ok {
		t.Fatal("inline radical not laid out")
	}
	rect := ui.Rect{X: 12, Y: 8, W: obj.Width, H: obj.Height + obj.Depth}
	view := ui.NewTester(func() {
		ui.Box().Style(style.Size(100)).Draw(func(p *ui.Painter, _ ui.Rect) { obj.Draw(p, rect) })
	}, 100, 100)
	defer view.Close()
	ink := inkBounds(view.Image())
	if ink.Empty() || ink.Min.X < 12 || ink.Min.Y < 8 || ink.Max.X > 13+int(rect.W) || ink.Max.Y > 9+int(rect.H) {
		t.Fatalf("inline ink %v outside %+v", ink, rect)
	}
}

func inkBounds(img *image.RGBA) image.Rectangle {
	bg := img.RGBAAt(img.Rect.Max.X-1, img.Rect.Max.Y-1)
	var bounds image.Rectangle
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if img.RGBAAt(x, y) != bg {
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return bounds
}

func TestLayoutReuse(t *testing.T) {
	r := testRenderer(t)
	key := formula{"x", untie.Inline, 24}
	first, err := r.layout(key)
	if err != nil {
		t.Fatal(err)
	}
	block, err := r.layout(formula{"x", untie.Display, 24})
	if err != nil || block == first {
		t.Fatalf("display layout: %v", err)
	}
	if hit, err := r.layout(key); err != nil || hit != first {
		t.Fatalf("inline layout was not reused: %v", err)
	}
	if _, err := r.layout(formula{"y", untie.Inline, 24}); err != nil || len(r.boxes) != 2 || r.boxes[key] == nil {
		t.Fatalf("incorrect layout eviction: %v", err)
	}
}
