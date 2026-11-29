package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// MyGo draws 32 stops of a gradient at most: the beam keeps within them,
// in order, transparent at both ends so the turn has no seam.
func TestBorderBeamGradientFitsMyGoStops(t *testing.T) {
	for _, turn := range []float32{0, 0.25, 0.5, 0.99} {
		g := beamGradient(ui.Rect{W: 400, H: 104}, turn, 12, true, 1)
		if len(g.Stops) > 32 {
			t.Fatalf("turn %v: %d stops", turn, len(g.Stops))
		}
		if g.Stops[0].Color.A != 0 || g.Stops[len(g.Stops)-1].Color.A != 0 {
			t.Fatalf("turn %v: the gradient's ends show", turn)
		}
		for i := 1; i < len(g.Stops); i++ {
			if g.Stops[i].At < g.Stops[i-1].At {
				t.Fatalf("turn %v: stops out of order at %d", turn, i)
			}
		}
	}
}

func TestBorderBeamWindowShowsItsMiddleOnly(t *testing.T) {
	if beamWindow(0.1) != 0 || beamWindow(0.97) != 0 || beamWindow(0.6) != 1 {
		t.Fatal("the window does not show its middle alone")
	}
	if beamHead(0.66) <= beamHead(0.58) || beamHead(0.5) != 0 {
		t.Fatal("the highlight does not peak at the head")
	}
}
