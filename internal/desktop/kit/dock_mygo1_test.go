//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDockSplitResize(t *testing.T) {
	sizes := []float32{.2, .4, .4}
	mounted, changed := 0, 0
	tt := uitest.Fast(func(c *ui.Context) {
		DockSplit(c, false, 10, sizes, []float32{150, 150, 150}, []any{"a", "b", "c"}, func(i int) {
			mounted++
			ui.Text([]string{"A", "B", "C"}[i]).Style(s.Width(s.Fill))
		}, func() { changed++ })
	}, 620, 200, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	a, ok := tt.Find("A")
	if !ok || a.W != 150 || sizes[0] != .2 || changed != 0 {
		t.Fatalf("minimum changed saved shares: %v, %v", a, sizes)
	}
	tt.Press(ui.Point{X: 155, Y: 60}, 0)
	tt.MoveTo(ui.Point{X: 280, Y: 60})
	tt.Release(ui.Point{X: 280, Y: 60})
	tt.Frame()
	b, ok := tt.Find("B")
	if !ok || b.W != 150 || sizes[0] != .375 || sizes[1] != .25 || sizes[2] != .375 || changed != 1 || mounted != 3 {
		t.Fatalf("resize: B %v, shares %v, changes %d, mounts %d", b, sizes, changed, mounted)
	}
}

func TestDockDropZonesAndChip(t *testing.T) {
	var dropped []Zone
	var dragging ui.Reader[bool]
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Row().Style(s.Size(s.Fill)).Children(func() {
			source := ui.ButtonBase().Drag("pane").Style(s.Width(100), s.Height(100))
			dragging = DragChip(c, source, "Chip", func() { ui.Text("Source") })
			DockDrop(c, ui.Column().Style(s.Size(200)), func(v string, z Zone) bool {
				return v == "pane" && z != ZoneLeft
			}, func() { ui.Text("Pane") }, func(v string, z Zone) { dropped = append(dropped, z) })
		})
	}, 300, 200, "en")
	t.Cleanup(tt.Close)
	for _, x := range []float32{110, 280} {
		tt.Press(ui.Point{X: 50, Y: 90}, 0)
		tt.MoveTo(ui.Point{X: 200, Y: 110})
		tt.Frame()
		if !dragging.Peek() || !tt.HasText("Chip") {
			t.Fatalf("missing preview: %v", tt.Texts())
		}
		tt.MoveTo(ui.Point{X: x, Y: 110})
		tt.Frame()
		tt.Release(ui.Point{X: x, Y: 110})
		tt.Frame()
		if dragging.Peek() || !tt.HasText("Source") {
			t.Fatalf("source not restored: %v", tt.Texts())
		}
	}
	if len(dropped) != 1 || dropped[0] != ZoneRight {
		t.Fatalf("accepted zones %v", dropped)
	}
}
