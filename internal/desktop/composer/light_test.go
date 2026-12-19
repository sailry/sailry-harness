//go:build !mygo1

package composer

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"testing"
)

func TestLightComposerKeepsContrastBeforeAndAfterFocus(t *testing.T) {
	draft := New("")
	ctx := &Context{Activity: Activity{Connected: true}}
	var scheme string
	tt := uitest.New(func(c *ui.Context) {
		theme.ApplyWithScheme(c, "", scheme, theme.Light)
		p := theme.Of(c)
		ui.Column(c).Fill().Padding(20).Background(p.Background).Children(func() { View(c, draft, ctx, struct{ Actions }{}) })
	}, 480, 180, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, focused := range []bool{false, true} {
		if focused {
			draft.Focus()
		}
		for _, sc := range theme.ColorSchemes() {
			scheme = sc.ID
			tt.Frame()
			tt.Frame()
			field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
			if !ok || field.Bounds.W < 200 {
				t.Fatal("missing message field")
			}
			im, r := tt.Image(), field.Bounds
			pane, body := im.RGBAAt(4, 50), im.RGBAAt(int(r.X+r.W)-16, int(r.Y+r.H/2))
			if int(pane.G)-int(body.G) < 8 {
				t.Errorf("%s focused=%v body %v indistinguishable from pane %v", scheme, focused, body, pane)
			}
		}
	}
}
