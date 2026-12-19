//go:build mygo1

package toast

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestStack(t *testing.T) {
	var c *ui.Context
	var clicks, actions, closed int
	w := uitest.Fast(func(ctx *ui.Context) {
		c = ctx
		theme.Apply(c, "", theme.Light)
		ui.ButtonBase().Style(s.Size(s.Fill)).OnClick(func() { clicks++ })
		Host(c)
	}, 600, 400, "en")
	defer w.Close()
	for _, title := range []string{"First", "Second"} {
		c.AddToast(ui.Toast{ID: title, Title: title, Timeout: 3 * time.Second, Action: "Apply", OnAction: func() { actions++ }, OnClose: func() { closed++ }})
	}
	w.Frame()
	w.Advance(time.Second)
	status := func(title string) ui.Rect {
		t.Helper()
		a, ok := w.AccessByRole(ui.RoleStatus, title)
		if !ok {
			t.Fatalf("missing %q: %+v", title, w.AccessAll())
		}
		return a.Bounds
	}
	front, back := status("Second"), status("First")
	if front.Y != 56 || front.X+front.W/2 != 300 || back.Y <= front.Y || back.Y >= front.Y+front.H || w.HasText("Apply") {
		t.Fatalf("unexpected stack: front=%v back=%v", front, back)
	}
	y := front.Y + front.H/2
	for _, x := range []float32{120, 480} {
		w.ClickAt(ui.Point{X: x, Y: y})
	}
	if clicks != 2 {
		t.Fatalf("margins swallowed clicks: %d", clicks)
	}
	center := ui.Point{X: 300, Y: y}
	w.MoveTo(center)
	w.Frame()
	w.Advance(time.Second)
	if r := status("First"); r.Y <= front.Y+front.H {
		t.Fatalf("hover did not expand: %v %v", front, r)
	}
	w.ClickAt(center)
	w.Advance(4 * time.Second)
	if clicks != 2 || actions != 0 || closed != 0 || !w.HasText("First") || !w.HasText("Second") {
		t.Fatalf("hover: clicks=%d actions=%d closed=%d", clicks, actions, closed)
	}
	w.MoveTo(ui.Point{X: 480, Y: y})
	w.Advance(4 * time.Second)
	if closed != 2 || w.HasText("First") || w.HasText("Second") {
		t.Fatalf("expiry: closed=%d", closed)
	}
	if len(w.Untracked())+len(w.OwnedWrites()) != 0 {
		t.Fatalf("untracked=%v writes=%v", w.Untracked(), w.OwnedWrites())
	}
}

func TestAboveDialogs(t *testing.T) {
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		for _, reduce := range []bool{false, true} {
			var c *ui.Context
			outer, inner := ui.NewSignal(true), ui.NewSignal(false)
			w := uitest.New(func(ctx *ui.Context) {
				c = ctx
				theme.Apply(c, "", mode)
				ui.Dialog(outer, func(p ui.Element) { p.Style(s.Size(480, 280)) })
				ui.Dialog(inner, func(p ui.Element) { p.Style(s.Size(552, 352)).Label("Picker") })
				Host(c)
			}, 600, 400, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: reduce}})
			t.Cleanup(w.Close)
			publish := func() {
				c.AddToast(ui.Toast{ID: "error", Title: "Failed", Type: "error", Timeout: time.Minute})
				w.Frame()
				w.Advance(time.Second)
			}
			publish()
			ink := theme.Look("", mode == theme.Dark).Danger.SRGB()
			check := func() {
				t.Helper()
				a, ok := w.AccessByRole(ui.RoleStatus, "Failed")
				if !ok {
					t.Fatal("missing toast")
				}
				r := a.Bounds
				img := w.Image()
				pixels := 0
				for y := int(r.Y); y < int(r.Y+r.H); y++ {
					for x := int(r.X); x < int(r.X+r.W); x++ {
						p := img.RGBAAt(x, y)
						if near(p.R, ink.R) && near(p.G, ink.G) && near(p.B, ink.B) {
							pixels++
						}
					}
				}
				if pixels < 4 {
					t.Fatalf("icon covered: mode=%v reduce=%v bounds=%v pixels=%d", mode, reduce, r, pixels)
				}
			}
			check()
			inner.Set(true)
			w.Frame()
			for range 10 {
				w.Advance(40 * time.Millisecond)
				check()
			}
			w.ClickAt(ui.Point{X: 300, Y: 75})
			w.Frame()
			if !outer.Peek() || !inner.Peek() {
				t.Fatal("toast dismissed a dialog")
			}
			c.CloseToast("")
			w.Advance(time.Second)
			publish()
			check()
		}
	}
}
func near(a, b uint8) bool { return max(a, b)-min(a, b) <= 2 }
