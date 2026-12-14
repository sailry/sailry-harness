//go:build !sailry_no_bot

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	botdesktop "github.com/sailry/sailry-harness/modules/bot/desktop"
)

func botModules() []shell.Module {
	return []shell.Module{
		func(a *shell.Assembly) { a.DefaultPage = botdesktop.PageID },
		botdesktop.Register(),
	}
}
