//go:build mygo1

package desktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestEditorMarqueeAndReferences(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	original := slices.Clone(f.canvas.Nodes)
	f.e.beforeChange = func() { t.Fatal("selection captured an undo snapshot") }
	v.Pinch(ui.Point{X: 400, Y: 340}, .5)
	v.Frame()
	// Board is now [275,525] x [265,415] in the window. Drag back
	// through both cards, but not the entirety of the frame.
	v.HoldModifiers(ui.Shift)
	v.PressButton(ui.Point{X: 560, Y: 375}, 0, 1)
	v.MoveTo(ui.Point{X: 470, Y: 310})
	v.Frame()
	if f.selected != "" || len(f.e.selected) != 0 {
		t.Fatal("marquee committed before release")
	}
	v.ReleaseButton(ui.Point{X: 290, Y: 290}, 0)
	v.Frame()
	check := func(want ...string) {
		t.Helper()
		got := f.e.selectedIDs(&f.canvas, f.selected)
		if !slices.Equal(got, want) || f.e.drag != nil {
			t.Fatalf("got %v, want %v; drag=%v", got, want, f.e.drag)
		}
	}
	check("a", "b")
	v.PressButton(ui.Point{X: 420, Y: 365}, 0, 1)
	v.MoveTo(ui.Point{X: 510, Y: 280})
	v.Frame()
	v.CancelPress()
	v.Frame()
	check("a", "b")
	v.PressButton(ui.Point{X: 420, Y: 365}, 0, 1)
	v.MoveTo(ui.Point{X: 510, Y: 280})
	v.ReleaseButton(ui.Point{X: 510, Y: 280}, 0)
	v.Frame()
	check("b")
	v.HoldModifiers(ui.Cmd)
	v.PressButton(ui.Point{X: 250, Y: 275}, 0, 1)
	v.MoveTo(ui.Point{X: 350, Y: 330})
	v.ReleaseButton(ui.Point{X: 350, Y: 330}, 0)
	v.Frame()
	check("a", "b")
	if f.selected != "b" {
		t.Fatal("additive selection lost the primary")
	}
	v.HoldModifiers(ui.Shift)
	v.PressButton(ui.Point{X: 240, Y: 220}, 0, 1)
	v.MoveTo(ui.Point{X: 780, Y: 610})
	v.ReleaseButton(ui.Point{X: 850, Y: 680}, 0)
	v.HoldModifiers(0)
	v.Frame()
	check("a", "b", "f")
	if got := f.e.selectedIDs(&f.canvas, "f"); !slices.Equal(got, []string{"f"}) {
		t.Fatalf("external selection retained old IDs: %v", got)
	}
	if !slices.Equal(f.canvas.Nodes, original) || f.changes != 0 {
		t.Fatal("marquee changed the draft")
	}
	f.canvas.Nodes = slices.Delete(f.canvas.Nodes, 1, 2)
	check("a", "f")
}

func TestEditorCommitBoundary(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	var snapshots [][]model.Node
	f.e.beforeChange = func() {
		if len(snapshots) != f.changes {
			t.Fatal("unexpected snapshot order")
		}
		snapshots = append(snapshots, slices.Clone(f.canvas.Nodes))
	}
	before := slices.Clone(f.canvas.Nodes)
	v.PressButton(ui.Point{X: 170, Y: 210}, 0, 1)
	v.MoveTo(ui.Point{X: 230, Y: 260})
	v.Frame()
	v.CancelPress()
	v.Frame()
	v.PressButton(ui.Point{X: 170, Y: 210}, 0, 1)
	v.MoveTo(ui.Point{X: 230, Y: 260})
	v.ReleaseButton(ui.Point{X: 170, Y: 210}, 0)
	v.Frame()
	if f.e.drag != nil || len(snapshots) != 0 || f.changes != 0 || !slices.Equal(f.canvas.Nodes, before) {
		t.Fatal("canceled or zero delta gestures committed")
	}
	v.PressButton(ui.Point{X: 170, Y: 210}, 0, 1)
	v.MoveTo(ui.Point{X: 230, Y: 260})
	v.Frame()
	if len(snapshots) != 0 {
		t.Fatal("snapshot before release")
	}
	v.ReleaseButton(ui.Point{X: 200, Y: 240}, 0)
	v.Frame()
	if len(snapshots) != 1 || f.changes != 1 || !slices.Equal(snapshots[0], before) || f.canvas.Nodes[0].X != 80 || f.canvas.Nodes[2].X != 30 {
		t.Fatal("move did not capture exactly one original draft at release")
	}
	before = slices.Clone(f.canvas.Nodes)
	v.PressButton(ui.Point{X: 680, Y: 520}, 0, 1)
	v.MoveTo(ui.Point{X: 700, Y: 520})
	v.ReleaseButton(ui.Point{X: 710, Y: 540}, 0)
	v.Frame()
	if len(snapshots) != 2 || f.changes != 2 || !slices.Equal(snapshots[1], before) || f.canvas.Nodes[2].W != 530 {
		t.Fatal("bad resize snapshot")
	}
}

func TestEditorWorldAtLocalDrop(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	v.PressButton(ui.Point{X: 50, Y: 80}, 0, 1)
	v.MoveTo(ui.Point{X: 90, Y: 100})
	v.ReleaseButton(ui.Point{X: 90, Y: 100}, 0)
	v.Pinch(ui.Point{X: 240, Y: 270}, 2)
	v.Frame()
	r := f.e.rect(f.canvas.Nodes[0])
	x, y := f.e.worldAt(float64(r.X), float64(r.Y))
	if x != 50 || y != 60 {
		t.Fatalf("inverse camera transform: %v,%v", x, y)
	}
}
