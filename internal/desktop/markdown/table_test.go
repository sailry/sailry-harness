package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTableFillsWidthAndScrollsInternally(t *testing.T) {
	t.Run("narrow table fills container width", func(t *testing.T) {
		src := "| 角色 | 职责 |\n| --- | --- |\n| 后端 | API |\n"
		o := &Options{Theme: &Theme{FontSize: 14, TableBorder: ui.Hex("#444444"), TableHeader: ui.Hex("#222222")}}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				View(c, src, o)
			})
		}, 600, 240)
		tt.Frame()
		tt.Frame()
		tt.Frame()

		tbl, ok := tt.AccessByRole(ui.RoleTable, "")
		if !ok {
			t.Fatal("table not found in accessibility tree")
		}
		// Inside a 600px container with 1px left/right border on the outer frame,
		// the inner table grid should span ~598px rather than shrinking to content.
		if tbl.Bounds.W < 595 || tbl.Bounds.W > 600 {
			t.Fatalf("narrow table width = %.1f, want ~598 (full container width)", tbl.Bounds.W)
		}
	})

	t.Run("wide table keeps natural width inside horizontal scroll", func(t *testing.T) {
		src := "| Col1 | Col2 | Col3 | Col4 | Col5 | Col6 |\n" +
			"| --- | --- | --- | --- | --- | --- |\n" +
			"| Alpha value | Beta value | Gamma value | Delta value | Epsilon value | Zeta value |\n"
		o := &Options{Theme: &Theme{FontSize: 14, TableBorder: ui.Hex("#444444"), TableHeader: ui.Hex("#222222")}}
		var viewBounds ui.Rect
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				viewEl := View(c, src, o)
				viewBounds = viewEl.LayoutBounds()
			})
		}, 320, 240)
		tt.Frame()
		tt.Frame()
		tt.Frame()

		if viewBounds.W > 321 {
			t.Fatalf("outer markdown view overflowed container width: %.1f > 320", viewBounds.W)
		}
		tbl, ok := tt.AccessByRole(ui.RoleTable, "")
		if !ok {
			t.Fatal("wide table not found in accessibility tree")
		}
		zeta, ok := tt.AccessByRole(ui.RoleText, "Zeta value")
		if !ok {
			t.Fatal("rightmost wide table cell not found in accessibility tree")
		}
		if tbl.Bounds.W <= 320 && !zeta.Offscreen {
			t.Fatalf("wide table width = %.1f and rightmost cell not offscreen (%+v), want horizontal overflow for scrolling", tbl.Bounds.W, zeta.Bounds)
		}
	})
}
