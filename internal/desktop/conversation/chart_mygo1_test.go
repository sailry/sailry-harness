//go:build mygo1

package conversation

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestChartPickMovesWithoutRemounting(t *testing.T) {
	for _, kind := range []string{"bars", "horizontal", "pie"} {
		t.Run(kind, func(t *testing.T) {
			d := &dataChart{
				labels: []string{"First", "Second"}, ticks: []string{"First", "Second"},
				series: []series{{values: []float64{31, 69}}}, hi: 100, total: 100,
				pie: kind == "pie", horizontal: kind == "horizontal",
			}
			mounts := 0
			tt := uitest.Fast(func(c *ui.Context) {
				mounts++
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(style.Size(style.Fill), style.Padding(12)).Children(func() {
					d.build(c, kind, 500)
				})
			}, 540, 300, "en")
			t.Cleanup(tt.Close)
			check := func(want string) ui.Rect {
				t.Helper()
				tt.Frame()
				plot, ok := tt.AccessByRole(ui.RoleImage, kind)
				if !ok || plot.Value != want || plot.Bounds.W <= 0 || plot.Bounds.H <= 0 || mounts != 1 {
					t.Fatalf("plot %+v, want %q, mounts %d", plot, want, mounts)
				}
				return plot.Bounds
			}
			b := check("")
			point := ui.Point{X: b.X + b.W/4, Y: b.Y + b.H/4}
			if d.pie {
				point.X = b.X + b.W*3/4
			}
			tt.MoveTo(point)
			check(d.describe(0))
			tt.MoveTo(ui.Point{})
			check("")
			tt.ClickAt(point)
			check(d.describe(0))
			tt.Announcements()
			tt.Key(0, ui.KeyRight)
			check(d.describe(1))
			if !d.pie && (!tt.HasText("69") || tt.HasText("31")) {
				t.Fatalf("wrong tooltip after Right: %q", tt.Texts())
			}
			if said := tt.Announcements(); !slices.Contains(said, d.describe(1)) {
				t.Fatalf("missing announcement: %q", said)
			}
			tt.Key(0, ui.KeyHome)
			check(d.describe(0))
			tt.Key(0, ui.KeyEnd)
			check(d.describe(1))
			tt.Resize(460, 300)
			check(d.describe(1))
			tt.Key(0, ui.KeyEscape)
			check("")
		})
	}
}
