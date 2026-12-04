package theme

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type Palette = theme.Palette
type Tokens = theme.Tokens

func Of(c *ui.Context) *Palette       { return theme.Of(c) }
func LobeTokens(dark bool) Tokens     { return theme.LobeTokens(dark) }
