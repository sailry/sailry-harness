package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTableFillsWidthAndScrollsInternally(t *testing.T) {
	t.Run("narrow table fills container width", func(t *testing.T) {
		src := "| 角色 | 职责 |\n| --- | --- |\n| 后端 | API |\n"
		o := &Options{Theme: &Theme{FontSize: 14, TableBorder: hex("#444444"), TableHeader: hex("#222222")}}
		tt, _ := tableWindow(t, src, o, 600)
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
		o := &Options{Theme: &Theme{FontSize: 14, TableBorder: hex("#444444"), TableHeader: hex("#222222")}}
		tt, view := tableWindow(t, src, o, 320)
		tt.Frame()
		tt.Frame()
		tt.Frame()

		viewBounds := view()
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

func TestTableFitsOnFirstFrame(t *testing.T) {
	const src = "| Part | Requirements |\n| --- | --- |\n| Body | The shoulder and jacket measurements must match the original example. |\n| Fit | Keep the existing pattern and colours exactly as they are. |\n"
	tt, _ := tableWindow(t, src, &Options{Theme: &Theme{FontSize: 14}}, 800)
	for _, width := range []float32{800, 620, 760} {
		tt.Resize(width, 240)
		first, ok := tt.AccessByRole(ui.RoleTable, "")
		var headers, cells []float32
		for _, item := range tt.AccessAll() {
			switch item.Role {
			case ui.RoleColumnHeader:
				headers = append(headers, item.Bounds.W)
			case ui.RoleCell:
				cells = append(cells, item.Bounds.W)
			}
		}
		if len(headers) != 2 || len(cells) != 4 || headers[0] <= 0 || headers[0] >= headers[1] ||
			headers[0]+headers[1] < first.Bounds.W-1 || headers[0]+headers[1] > first.Bounds.W+1 {
			t.Fatalf("width %.0f: unexpected column widths %v, cells %v, table %v", width, headers, cells, first.Bounds)
		}
		for i, cell := range cells {
			if cell != headers[i%2] {
				t.Fatalf("width %.0f: misaligned columns %v and %v", width, headers, cells)
			}
		}
		tt.Frame()
		next, _ := tt.AccessByRole(ui.RoleTable, "")
		if !ok || first.Bounds.W < width-3 || first.Bounds != next.Bounds {
			t.Errorf("width %.0f: first frame %v, next frame %v", width, first.Bounds, next.Bounds)
		}
	}
}
