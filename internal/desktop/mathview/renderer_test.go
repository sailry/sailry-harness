package mathview

import (
	"math"
	"os"
	"testing"

	"github.com/caelyreth/untie"
)

func testRenderer(t *testing.T) *Renderer {
	t.Helper()
	data, err := os.ReadFile("../conversation/math.otf")
	if err != nil {
		t.Fatal(err)
	}
	fonts, err := untie.LoadMathFont(data)
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(fonts, 2)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestInlineMath(t *testing.T) {
	r := testRenderer(t)
	const tex = `\frac{1}{x_2}`
	small, ok := r.InlineMath(tex, 0)
	if !ok || small.Draw == nil || small.Width <= 0 || small.Height <= 0 || small.Depth <= 0 {
		t.Fatalf("missing inline fraction: %+v", small)
	}
	large, ok := r.InlineMath(tex, 24)
	if !ok || large.Width <= small.Width || large.Height <= small.Height {
		t.Fatalf("size change did not affect layout: %+v", large)
	}
	if _, ok := r.InlineMath(tex, float32(math.NaN())); ok {
		t.Fatal("accepted a non-finite size")
	}
	if _, ok := (*Renderer)(nil).InlineMath(tex, 16); ok {
		t.Fatal("unavailable renderer must leave the source to Markdown")
	}
}
