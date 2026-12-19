//go:build !mygo1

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
	v.Pinch(400, 340, .5)
	v.Frame()
	// Board is now [275,525] x [265,415] in the window. Drag back
	// through both cards, but not the entirety of the frame.
	v.HoldModifiers(ui.Shift)
	v.Press(560, 375)
	v.Move(470, 310)
	v.Frame()
	if f.selected != "" || len(f.e.selected) != 0 {
		t.Fatal("marquee committed before release")
	}
	v.Release(290, 290)
	v.Frame()
	check := func(want ...string) {
		t.Helper()
		got := f.e.selectedIDs(&f.canvas, f.selected)
		if !slices.Equal(got, want) || f.e.drag != nil {
			t.Fatalf("got %v, want %v; drag=%v", got, want, f.e.drag)
		}
	}
	check("a", "b")
	v.Press(420, 365)
	v.Move(510, 280)
	v.Frame()
	v.CancelPress()
	v.Frame()
	check("a", "b")
	v.Press(420, 365)
	v.Move(510, 280)
	v.Release(510, 280)
	v.Frame()
	check("b")
	v.HoldModifiers(ui.Ctrl)
	v.Press(250, 275)
	v.Move(350, 330)
	v.Release(350, 330)
	v.Frame()
	check("a", "b")
	if f.selected != "b" {
		t.Fatal("additive selection lost the primary")
	}
	v.HoldModifiers(ui.Shift)
	v.Press(240, 220)
	v.Move(780, 610)
	v.Release(850, 680)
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
	v.Press(170, 210)
	v.Move(230, 260)
	v.Frame()
	v.CancelPress()
	v.Frame()
	v.Press(170, 210)
	v.Move(230, 260)
	v.Release(170, 210)
	v.Frame()
	if f.e.drag != nil || len(snapshots) != 0 || f.changes != 0 || !slices.Equal(f.canvas.Nodes, before) {
		t.Fatal("canceled or zero delta gestures committed")
	}
	v.Press(170, 210)
	v.Move(230, 260)
	v.Frame()
	if len(snapshots) != 0 {
		t.Fatal("snapshot before release")
	}
	v.Release(200, 240)
	v.Frame()
	if len(snapshots) != 1 || f.changes != 1 || !slices.Equal(snapshots[0], before) || f.canvas.Nodes[0].X != 80 || f.canvas.Nodes[2].X != 30 {
		t.Fatal("move did not capture exactly one original draft at release")
	}
	before = slices.Clone(f.canvas.Nodes)
	v.Press(680, 520)
	v.Move(700, 520)
	v.Release(710, 540)
	v.Frame()
	if len(snapshots) != 2 || f.changes != 2 || !slices.Equal(snapshots[1], before) || f.canvas.Nodes[2].W != 530 {
		t.Fatal("bad resize snapshot")
	}
}

func TestEditorWorldAtLocalDrop(t *testing.T) {
	f := newEditorFixture(t)
	v := f.view
	v.Press(50, 80)
	v.Move(90, 100)
	v.Release(90, 100)
	v.Pinch(240, 270, 2)
	v.Frame()
	r := f.e.rect(f.canvas.Nodes[0])
	x, y := f.e.worldAt(float64(r.X), float64(r.Y))
	if x != 50 || y != 60 {
		t.Fatalf("inverse camera transform: %v,%v", x, y)
	}
}
