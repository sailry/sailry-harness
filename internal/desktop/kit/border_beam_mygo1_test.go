//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBorderBeamLevelRepaintsMountedSurface(t *testing.T) {
	running := ui.NewSignal(false)
	builds := 0
	var shown float32
	tt := ui.NewTester(func() {
		builds++
		surface := ui.Box().Style(s.Size(40))
		level := BorderBeamLevel(surface, running.Get)
		surface.DrawOver(func(_ *ui.Painter, _ ui.Rect) { shown = level.Peek() })
	}, 40, 40)
	t.Cleanup(tt.Close)
	if shown != 0 {
		t.Fatalf("initial level = %v", shown)
	}
	running.Set(true)
	tt.Advance(BorderBeamFade / 2)
	if shown <= 0 || shown >= 1 {
		t.Fatalf("mid-fade level = %v", shown)
	}
	tt.Advance(BorderBeamFade / 2)
	if shown != 1 {
		t.Fatalf("running level = %v", shown)
	}
	running.Set(false)
	tt.Advance(BorderBeamFade)
	if shown != 0 || builds != 1 {
		t.Fatalf("stopped level = %v, builds = %d", shown, builds)
	}
	tt.SetReduceMotion(true)
	running.Set(true)
	tt.Frame()
	if shown != 1 || tt.Animating() {
		t.Fatalf("reduced motion: level = %v, animating = %v", shown, tt.Animating())
	}
}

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

// The glow inside the edge stays faint wherever the turn is: the part of
// the turn the window has closed shows nothing, not a solid band.
func TestBorderBeamGlowStaysFaintInsideTheEdge(t *testing.T) {
	for _, turn := range []float32{0, 0.1, 0.25, 0.5, 0.6, 0.75} {
		img := ui.Render(func() {
			ui.Box().Style(s.Size(400, 104), s.Background(s.RGB(0, 0, 0))).Draw(func(p *ui.Painter, r ui.Rect) {
				drawBeam(p, r, 16, 1, true, turn, 0)
			})
		}, 400, 104, 1)
		var inside uint8
		for x := 40; x < 360; x++ {
			for _, y := range []int{6, 97} {
				in := img.RGBAAt(x, y)
				inside = max(inside, in.R, in.G, in.B)
			}
		}
		if inside > 60 {
			t.Fatalf("turn %v: 6 DIP inside the edge is %d bright, a solid band", turn, inside)
		}
	}
}

// Stops where the window is closed are transparent, whatever their hue.
func TestBorderBeamClosedWindowStopsAreTransparent(t *testing.T) {
	g := beamGradient(ui.Rect{W: 400, H: 104}, 0.3, 0, true, 1)
	for _, s := range g.Stops {
		if beamWindow(s.At)+beamHead(s.At) == 0 && s.Color.A != 0 {
			t.Fatalf("stop at %v shows (alpha %d) though the window is closed", s.At, s.Color.A)
		}
	}
}
