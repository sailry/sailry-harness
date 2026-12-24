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

func TestDockSplitBoundDimensionsRetainPanes(t *testing.T) {
	sizes := []float32{.25, .75}
	gap := ui.NewSignal(float32(10))
	mounts, changes := 0, 0
	tt := uitest.Fast(func(c *ui.Context) {
		minimums := func() []float32 {
			if gap.Get() == 10 {
				return []float32{200, 200}
			}
			return []float32{240, 300}
		}
		DockSplitFunc(c, false, gap.Get, sizes, minimums, []any{"a", "b"}, nil, func(i int) {
			mounts++
			ui.Text([]string{"A", "B"}[i]).Style(s.Width(s.Fill))
			if i == 0 {
				ui.TextInput(ui.NewSignal("")).Label("Draft").AutoFocus()
			}
		}, func() { changes++ })
	}, 620, 200, "en")
	defer tt.Close()
	tt.Frame()
	tt.Type("keep me")
	if a, ok := tt.Find("A"); !ok || a.W != 200 {
		t.Fatalf("initial pane: %v", a)
	}
	gap.Set(20)
	tt.Frame()
	a, _ := tt.Find("A")
	b, _ := tt.Find("B")
	if a.W != 240 || b.X != 260 || b.W != 360 || sizes[0] != .25 || changes != 0 || mounts != 2 {
		t.Fatalf("updated dimensions: A=%v B=%v shares=%v changes=%d mounts=%d", a, b, sizes, changes, mounts)
	}
	if field, ok := tt.AccessNamed("Draft"); !ok || !field.Focused || field.Value != "keep me" {
		t.Fatalf("lost draft after resizing: %+v", field)
	}
	// A drag must use both the new room and the new right-hand minimum.
	tt.Press(ui.Point{X: 250, Y: 60}, 0)
	tt.MoveTo(ui.Point{X: 410, Y: 60})
	tt.Release(ui.Point{X: 410, Y: 60})
	tt.Frame()
	if sizes[0] != .5 || sizes[1] != .5 || changes != 1 || mounts != 2 {
		t.Fatalf("drag: shares=%v changes=%d mounts=%d", sizes, changes, mounts)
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
