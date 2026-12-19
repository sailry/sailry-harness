//go:build mygo1

package shell

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

// changed counts the pixels inside r that differ between a and b.
func changed(a, b *image.RGBA, r ui.Rect) int {
	s := float32(a.Bounds().Dx()) / 1280
	n := 0
	for y := int(r.Y * s); y < int((r.Y+r.H)*s); y++ {
		for x := int(r.X * s); x < int((r.X+r.W)*s); x++ {
			p, q := a.RGBAAt(x, y), b.RGBAAt(x, y)
			if d := int(p.R) - int(q.R) + int(p.G) - int(q.G) + int(p.B) - int(q.B); d > 30 || d < -30 {
				n++
			}
		}
	}
	return n
}

// panels returns the boxes of the overlay panels of role showing.
func panels(tt *ui.Tester, role ui.AccessRole) []ui.Rect {
	var out []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == role {
			out = append(out, a.Bounds)
		}
	}
	return out
}

// hoverStill rests the pointer on the tooltip anchor at x, y and moves it
// by a DIP, frame by frame, while the open panel of role stays: no
// tooltip shows (it would draw beneath the panel), the panel's pixels
// never change, so its entrance never replays, and it stays one panel.
func hoverStill(t *testing.T, tt *ui.Tester, role ui.AccessRole, x, y float32) {
	t.Helper()
	ps := panels(tt, role)
	if len(ps) != 1 {
		t.Fatalf("%d panels open, want 1", len(ps))
	}
	// The panel within its rounded corners and edges, where the pixels are
	// its own: what moves in the conversation behind shows through those.
	panel := ps[0]
	const inset = 12
	panel.X, panel.Y, panel.W, panel.H = panel.X+inset, panel.Y+inset, panel.W-2*inset, panel.H-2*inset
	base := tt.Image()
	for i := range 40 {
		tt.MoveTo(ui.Point{X: x + float32(i%2), Y: y})
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		if tips := panels(tt, ui.RoleTooltip); len(tips) > 0 {
			t.Fatalf("frame %d: a tooltip shows at %v while a %v is open", i, tips[0], role)
		}
		if n := changed(base, tt.Image(), panel); n > 0 {
			t.Fatalf("frame %d: %d pixels of the open panel changed as the tooltip showed", i, n)
		}
		if got := len(panels(tt, role)); got != 1 {
			t.Fatalf("frame %d: %d panels, want 1", i, got)
		}
	}
}

// clickSummary clicks the context ring at x, y and reports whether its
// summary popover opens.
func clickSummary(tt *ui.Tester, x, y float32) bool {
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	return len(panels(tt, ui.RolePopup)) == 1
}

// restTip requires both a tooltip layer and the hovered button's text.
func restTip(tt *ui.Tester, anchor ui.AccessInfo) bool {
	tt.MoveTo(anchor.Bounds.Center())
	tt.Frame()
	for range 30 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		if len(panels(tt, ui.RoleTooltip)) > 0 && tt.HasText(anchor.Name) {
			return true
		}
	}
	return false
}

// TestTooltips groups the cases of one behavior; each keeps its own fixture.
// Over 1 s: three fresh Apps, each held through the tooltip's delay and the
// overlays' motion in full frames.
func TestTooltips(t *testing.T) {
	t.Run("TooltipKeepsPopover", testTooltipKeepsPopover)
	t.Run("TooltipShowsWhenNothingOpen", testTooltipShowsWhenNothingOpen)
	t.Run("TooltipKeepsMenu", testTooltipKeepsMenu)
}

// A tooltip showing beside an open popover leaves it be. Overlay panels
// were named by their place in MyGo's overlay layer, so the context ring's
// tooltip, built before the model chip, took the model popover's place:
// the popover replayed its entrance and the tip drew from its old frames.
// The ring opens its summary on click. Hovering it with another popover
// open must not open a second layer.
func testTooltipKeepsPopover(t *testing.T) {
	a, tt := newFastTester(t)
	m := a.Composer(a.Sidebar.Selected).Chosen(a.Data.Models)
	chip, ok := tt.AccessNamed(i18n.In("en", "composer_model_settings") + ": " + m.Name)
	if !ok {
		t.Fatal("no model chip")
	}
	tt.ClickAt(ui.Point{X: chip.Bounds.X + chip.Bounds.W/2, Y: chip.Bounds.Y + chip.Bounds.H/2})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	r := ring(t, a, tt)
	hoverStill(t, tt, ui.RolePopup, r.X+10, r.Y+10)
	snapshot(t, tt, "popover-tooltip")
	// Leave the ring first so Escape closes the popover alone. Render the
	// dismissal before advancing the clock through the exit transition.
	tt.MoveTo(ui.Point{X: 4, Y: 4})
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if len(panels(tt, ui.RolePopup)) != 0 {
		t.Fatal("Escape left the popover open")
	}
	if !clickSummary(tt, r.X+10, r.Y+10) {
		t.Error("clicking the ring does not open its summary once the popover closed")
	}
}

// With nothing open, clicking the ring opens its summary and tooltips show as before.
func testTooltipShowsWhenNothingOpen(t *testing.T) {
	a, tt := newTester(t)
	r := ring(t, a, tt)
	if !clickSummary(tt, r.X+10, r.Y+10) {
		t.Fatal("clicking the ring does not open its summary")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if len(panels(tt, ui.RolePopup)) != 0 || a.Composer(a.Sidebar.Selected).Meter.Open {
		t.Fatal("Escape left the context summary open")
	}
	attach, ok := tt.AccessNamed(i18n.In("en", "composer_attachment"))
	if !ok {
		t.Fatal("no attach button")
	}
	if !restTip(tt, attach) {
		t.Errorf("the attach button's tooltip does not show: layers %v, text visible %v", panels(tt, ui.RoleTooltip), tt.HasText(attach.Name))
	}
}

// The same with a menu open and the attach button's tooltip, built before
// the menu's button.
func testTooltipKeepsMenu(t *testing.T) {
	_, tt := newTester(t)
	clickItem(t, tt, i18n.In("en", "composer_permission_project"))
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	attach, ok := tt.AccessNamed(i18n.In("en", "composer_attachment"))
	if !ok {
		t.Fatal("no attach button")
	}
	b := attach.Bounds
	hoverStill(t, tt, ui.RoleMenu, b.X+b.W/2, b.Y+b.H/2)
}
