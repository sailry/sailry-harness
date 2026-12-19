//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// NewSessionButton is the session sidebar's full-width "+ label" primary
// button: the theme's new_session fill and button.new_session ornament
// over a plus and the 14 DIP label. The caller binds OnClick.
func NewSessionButton(c *ui.Context, key any, label string) ui.Element {
	b := Primary(c.Key(key), label, false).FillWidth()
	if v := theme.Of(c).Variant; v != nil {
		Fill(c, b, v.NewSession, false)
	}
	return NewSessionArt(c, b).Children(func() {
		ui.Icon(c, icons.Plus).FontSize(16)
		ui.Text(c, label).FontSize(RowFont).SingleLine()
	})
}
