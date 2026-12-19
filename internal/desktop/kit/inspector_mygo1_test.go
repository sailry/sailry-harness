//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestInspectorActionRowMenu(t *testing.T) {
	opened := false
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			InspectorActionRow(c, "project", "Docs", "Configure", false, func() { opened = true }, func() {
				ui.Text("Docs").Style(s.Grow(1))
				ui.Text("Off")
			}, func(m *Menu) { m.Item("Pause") })
		})
	}, 268, 160, "en")
	t.Cleanup(tt.Close)
	tt.MoveTo(ui.Point{X: 100, Y: 100})
	tt.Frame()
	status, ok := tt.Find("Off")
	if !ok || status.X+status.W < 267 || status.X+status.W > 268.5 {
		t.Fatalf("hidden menu reserved space beside status: %v", status)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("Configure") {
		t.Fatal("keyboard focus did not reach the secondary action")
	}
	body, ok := tt.AccessByRole(ui.RoleButton, "Docs")
	// Find would return the focused trigger's tooltip, which has the same label.
	trigger, found := tt.AccessByRole(ui.RoleMenuButton, "Configure")
	menu := trigger.Bounds
	if !ok || !found || body.Bounds.H != 44 || body.Bounds.X+body.Bounds.W > menu.X || menu.Y+menu.H/2 != 22 {
		t.Fatalf("overlapping action targets: %v %v", body.Bounds, menu)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if opened || !tt.HasText("Pause") {
		t.Fatalf("menu key opened=%t texts=%v", opened, tt.Texts())
	}
}

func TestInspectorStatusMenuDoesNotReflow(t *testing.T) {
	opened := false
	tt := uitest.New(func(c *ui.Context) {
		ui.Column().Style(s.Size(s.Fill), s.PaddingX(21)).Children(func() {
			InspectorStatusRow(c, "inspection", "Project", "Configure", false, func() { opened = true }, func() {
				ui.Text("Long project title").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
			}, func() { ui.Text("Every 30 min").Style(s.SingleLine(true)) }, func(m *Menu) { m.Item("Pause") })
		})
	}, 310, 190, 1, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.MoveTo(ui.Point{X: 50, Y: 100})
	tt.Frame()
	before, ok := tt.Find("Long project title")
	status, found := tt.Find("Every 30 min")
	if !ok || !found || before.X != 21 || status.X+status.W != 289 {
		t.Fatalf("unaligned idle row: %v %v", before, status)
	}
	for _, x := range []float32{62, 274} {
		tt.MoveTo(ui.Point{X: x, Y: 22})
		tt.Frame()
		after, _ := tt.Find("Long project title")
		trigger, ok := tt.AccessByRole(ui.RoleMenuButton, "Configure")
		menu := trigger.Bounds
		if !ok || menu.W != 30 || menu.X+menu.W != 289 || after != before {
			t.Fatalf("hover changed layout: %v -> %v, menu %v", before, after, menu)
		}
	}
	tt.ClickAt(ui.Point{X: 274, Y: 22})
	tt.Frame()
	if opened || !tt.HasText("Pause") {
		t.Fatalf("floating menu click reached primary action: opened=%v %v", opened, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 42, Y: 22})
	tt.ClickAt(ui.Point{X: 42, Y: 22})
	tt.Frame()
	if !opened {
		t.Fatal("main row no longer opens")
	}
}
