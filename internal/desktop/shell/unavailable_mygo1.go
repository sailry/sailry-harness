//go:build mygo1

package shell

import (
	"github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (a *App) unavailable(c *ui.Context) {
	kit.Result(c, kit.ResultProps{Title: i18n.T(c, "unavailable")}).Style(style.Grow(1), style.Justify(style.Center))
}
