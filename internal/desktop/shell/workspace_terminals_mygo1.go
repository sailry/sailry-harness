//go:build mygo1

package shell

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The process belongs to the Node; the preview never starts a shell.
func (a *App) terminalPane(c *ui.Context, id string) {
	if actions := a.Panel.TerminalActions; actions != nil && actions.Pane != nil {
		ui.Column().Key("terminal").Style(s.Grow(1), s.MinHeight(0), s.Background(func() s.Color { return theme.Of(c).Background })).Children(func() { actions.Pane(c, id) })
		return
	}
	if a.Demo() {
		a.Panel.TerminalView(c, id)
		return
	}
	ui.Column().Key("terminal").Style(s.Grow(1), s.MinHeight(0), s.Background(func() s.Color { return theme.Of(c).Muted }),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
		muted := func() s.Color { return theme.Of(c).MutedForeground }
		ui.Icon(icons.Terminal).Style(s.FontSize(32), s.TextColor(muted))
		kit.Tag(c, i18n.T(c, "preview"))
		ui.Text(i18n.T(c, "workspace_terminal_preview")).Style(s.FontSize(kit.RowFont), s.TextAlign(s.Center), s.TextColor(muted))
	})
}
