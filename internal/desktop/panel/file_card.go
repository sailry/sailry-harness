//go:build !mygo1

package panel

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Keep the editor on a single neutral surface under the file tree.
func fileCard(c *ui.Context, closeFile, draw func()) {
	p := theme.Of(c)
	ui.Column(c.Key("file-card")).Grow(1).MinHeight(0).MinWidth(0).Margin(0, 0, 8, 0).
		Radius(p.RadiusLg + p.Radius/2).Background(p.Sidebar.Mix(p.MutedForeground, 0.09)).Clip().Children(func() {
		draw()
		// Keep the same target even during loading and error states.
		kit.IconButton(c.Key("close-file"), icons.Close, i18n.T(c, "close"), 28, false).
			Absolute().Top(8).Right(8).OnClick(closeFile)
	})
}
