//go:build !mygo1

package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// terminalPane is a terminal's pane: the screen of the tab's Node terminal,
// which shows here instead of in its tab while the pane is displayed. The
// preview shows a static placeholder, marked as one; no shell starts.
func (a *App) terminalPane(c *ui.Context, id string) {
	p := theme.Of(c)
	if actions := a.Panel.TerminalActions; actions != nil && actions.Pane != nil {
		ui.Column(c.Key("terminal")).Grow(1).MinHeight(0).Background(p.Background).Children(func() { actions.Pane(c, id) })
		return
	}
	if a.Demo() {
		a.Panel.TerminalView(c, id)
		return
	}
	ui.Column(c.Key("terminal")).Grow(1).MinHeight(0).Background(p.Muted).Center().Gap(8).Padding(24).Children(func() {
		ui.Icon(c, icons.Terminal).FontSize(32).TextColor(p.MutedForeground)
		kit.Tag(c, i18n.T(c, "preview"))
		ui.Text(c, i18n.T(c, "workspace_terminal_preview")).FontSize(kit.RowFont).TextAlign(ui.Center).TextColor(p.MutedForeground)
	})
}
