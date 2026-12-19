//go:build mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestFloatingDepth(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		for _, sc := range theme.ColorSchemes() {
			tt := uitest.New(func(c *ui.Context) {
				theme.ApplyWithScheme(c, "", sc.ID, theme.Dark)
				p := theme.Of(c)
				ui.Row().Style(style.Size(style.Fill), style.Padding(24), style.Gap(24), style.Background(p.Sidebar)).Children(func() {
					box := func() ui.Element { return ui.Box().Style(style.Size(80, 48)) }
					Floating(c, box())
					FloatingWithTint(c, box(), .6)
					FloatingDialog(c, box())
				})
			}, 336, 96, scale, "en", ui.TesterOptions{})
			im := tt.Image()
			tt.Close()
			at := func(x, y int) int {
				px := im.RGBAAt(x*int(scale), y*int(scale))
				return (int(px.R) + 2*int(px.G) + int(px.B) + 2) / 4
			}
			base := at(6, 48)
			for _, x := range []int{64, 168, 272} {
				top, body, shade := at(x, 24), at(x, 48), at(x, 74)
				if !(top > body && body > base && base > shade) {
					t.Errorf("%q at %gx, x=%d: rim=%d fill=%d pane=%d shadow=%d", sc.ID, scale, x, top, body, base, shade)
				}
			}
			if delta := at(64, 48) - at(168, 48); delta < -2 || delta > 2 {
				t.Errorf("%q at %gx: fills differ by %d", sc.ID, scale, delta)
			}
		}
	}
}
