//go:build !mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestInspectorActionRowMenu(t *testing.T) {
	opened := false
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			InspectorActionRow(c, "project", "Docs", "Configure", false, func() { opened = true }, func() {
				ui.Text(c, "Docs").Grow(1)
				ui.Text(c, "Off")
			}, func(m *Menu) { m.Item("Pause") })
		})
	}, 268, 160, "en")
	tt.Move(100, 100)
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
	menu, found := tt.Find("Configure")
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
		ui.Column(c).Fill().PaddingX(21).Children(func() {
			InspectorStatusRow(c, "inspection", "Project", "Configure", false, func() { opened = true }, func() {
				ui.Text(c, "Long project title").Grow(1).Basis(0).MinWidth(0).SingleLine().Ellipsis("…")
			}, func() { ui.Text(c, "Every 30 min").SingleLine() }, func(m *Menu) { m.Item("Pause") })
		})
	}, 310, 190, 1, "en", uitest.Quiet)
	tt.Move(50, 100)
	tt.Frame()
	before, ok := tt.Find("Long project title")
	status, found := tt.Find("Every 30 min")
	if !ok || !found || before.X != 21 || status.X+status.W != 289 {
		t.Fatalf("unaligned idle row: %v %v", before, status)
	}
	for _, x := range []float32{62, 274} {
		tt.Move(x, 22)
		tt.Frame()
		after, _ := tt.Find("Long project title")
		menu, ok := tt.Find("Configure")
		if !ok || menu.W != 30 || menu.X+menu.W != 289 || after != before {
			t.Fatalf("hover changed layout: %v -> %v, menu %v", before, after, menu)
		}
	}
	tt.ClickAt(274, 22)
	tt.Frame()
	if opened || !tt.HasText("Pause") {
		t.Fatalf("floating menu click reached primary action: opened=%v %v", opened, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Move(42, 22)
	tt.ClickAt(42, 22)
	tt.Frame()
	if !opened {
		t.Fatal("main row no longer opens")
	}
}
