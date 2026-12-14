//go:build !sailry_no_media

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	media "github.com/sailry/sailry-harness/modules/media/desktop"
)

func appendMedia(modules []shell.Module) []shell.Module {
	return append(modules, media.Register)
}
