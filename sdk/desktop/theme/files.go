package theme

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/style"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func MutedForeground(c *ui.Context) style.Color { return theme.Of(c).MutedForeground }
