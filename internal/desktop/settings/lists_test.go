package settings

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestModalListClipsRowFillsToFrame(t *testing.T) {
	for _, mode := range []theme.Mode{theme.Dark, theme.Light} {
		for _, titles := range [][]string{{"API key"}, {"Anthropic", "Compatible"}} {
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", mode)
				ui.Dynamic(func() {
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(theme.Of(c).Background), style.Padding(16)).Children(func() {
						ModalList(c, "methods", "", "", "", len(titles), func() {
							for i, title := range titles {
								ListRow{Subtitle: "API key", Chevron: true, OnClick: func() {}}.Render(c, i, title)
							}
						}, nil)
					})
				})
			}, 360, 180, 2, "en", uitest.Quiet)
			tt.MoveTo(ui.Point{X: 1, Y: 1})
			tt.Frame()
			tt.Advance(time.Second)
			idle := tt.Image()

			for i, title := range titles {
				r := findButton(t, tt, title).Bounds
				x, y := r.X+r.W/2, r.Y+r.H/2
				check := func(state string) {
					t.Helper()
					tt.Frame()
					img := tt.Image()
					left, right := int(2*r.X)+1, int(2*(r.X+r.W))-2
					mid := int(2 * y)
					if img.RGBAAt(left+8, mid) == idle.RGBAAt(left+8, mid) {
						t.Errorf("%v %s: missing %s fill", mode, title, state)
					}
					// The first and last rows meet the frame. This includes
					// both ends when the list contains just one choice.
					for _, px := range []int{left, right} {
						if top := int(2*r.Y) + 1; i == 0 && img.RGBAAt(px, top) != idle.RGBAAt(px, top) {
							t.Errorf("%v %s: %s escapes top corner at %d", mode, title, state, px)
						}
						if bottom := int(2*(r.Y+r.H)) - 2; i == len(titles)-1 && img.RGBAAt(px, bottom) != idle.RGBAAt(px, bottom) {
							t.Errorf("%v %s: %s escapes bottom corner at %d", mode, title, state, px)
						}
					}
				}
				tt.MoveTo(ui.Point{X: x, Y: y})
				check("hover")
				tt.Press(ui.Point{X: x, Y: y}, 0)
				check("press")
				tt.Release(ui.Point{X: x, Y: y})
			}
		}
	}
}
