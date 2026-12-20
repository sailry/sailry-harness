package panel

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Keep the editor on a single neutral surface under the file tree.
func fileCard(c *ui.Context, closeFile, draw func()) {
	ui.Column().Key("file-card").Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Margin(0, 0, 8, 0), style.Overflow(style.Clip), style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		return style.Of(style.Radius(p.RadiusLg+p.Radius/2), style.Background(p.Sidebar.Mix(p.MutedForeground, 0.09)))
	})).Children(func() {
		draw()
		// Keep the same target even during loading and error states.
		ui.Dynamic(func() {
			kit.IconButton(c, icons.Close, i18n.T(c, "close"), 28, false).Style(style.Position(style.Absolute), style.Top(8), style.Right(8)).OnClick(closeFile)
		})
	})
}
