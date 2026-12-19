//go:build mygo1

package composer

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestFocusedComposerSeparatesFromSchemePane(t *testing.T) {
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		state := New("")
		ctx := &Context{Activity: Activity{Connected: true}}
		scheme := ui.NewSignal("")
		tt := uitest.New(func(c *ui.Context) {
			ui.Watch(scheme.Get, func(id, _ string) { theme.ApplyWithScheme(c, "", id, mode) })
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Background(func() s.Color { return theme.Of(c).Sidebar })).Children(func() {
				View(c, state, ctx, struct{ Actions }{})
			})
		}, 480, 170, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		state.Focus()
		tt.Frame()
		tt.Frame()
		for _, sc := range theme.ColorSchemes() {
			scheme.Set(sc.ID)
			tt.Frame()
			im := tt.Image()
			// Sample an empty part of the editor away from the caret and rim.
			field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
			if !ok || field.Bounds.W < 200 {
				t.Fatalf("missing draft field: %+v", field)
			}
			r := field.Bounds
			pane, body := im.RGBAAt(4, 50), im.RGBAAt(int(r.X+r.W)-16, int(r.Y+r.H/2))
			delta := (int(body.R) - int(pane.R)) + 2*(int(body.G)-int(pane.G)) + (int(body.B) - int(pane.B))
			if mode == theme.Light && delta > -10 || mode == theme.Dark && delta < 10 {
				t.Errorf("%q mode %v: focused composer %v merges into pane %v", sc.ID, mode, body, pane)
			}
		}
	}
}
