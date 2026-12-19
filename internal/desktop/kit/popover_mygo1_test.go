//go:build mygo1

package kit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestPopoverPlacementAndDismissal(t *testing.T) {
	open := ui.NewSignal(false)
	var c *ui.Context
	var inside bool
	tt := uitest.Fast(func(ctx *ui.Context) {
		c = ctx
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(20), s.Gap(6)).Children(func() {
			anchor := ui.Button("Open").Style(s.Width(200)).OnClick(func() { open.Set(!open.Peek()) })
			Popover(c, anchor, open, func(panel ui.Element) {
				inside = !TipsHidden(c)
				Snapped(panel).Label("Panel")
				ui.Text("Details")
			})
		})
	}, 480, 320, "")
	defer tt.Close()
	for _, escape := range []bool{true, false} {
		if err := tt.Click("Open"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(250 * time.Millisecond)
		b, _ := tt.AccessNamed("Open")
		p, ok := tt.AccessByRole(ui.RolePopup, "Panel")
		if !ok || p.Bounds.W < b.Bounds.W || p.Bounds.Y < b.Bounds.Y+b.Bounds.H || !inside || !TipsHidden(c) {
			t.Fatalf("popover: panel=%+v anchor=%+v inside=%t hidden=%t", p.Bounds, b.Bounds, inside, TipsHidden(c))
		}
		if escape {
			tt.Key(0, ui.KeyEscape)
		} else {
			tt.ClickAt(ui.Point{X: 450, Y: 300})
		}
		tt.Advance(250 * time.Millisecond)
		if open.Peek() || TipsHidden(c) || tt.HasText("Details") {
			t.Fatalf("popover still open after escape=%t", escape)
		}
	}
}
