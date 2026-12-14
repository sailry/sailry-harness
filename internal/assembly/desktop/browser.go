//go:build !sailry_no_browser

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	browser "github.com/sailry/sailry-harness/modules/browser/desktop"
)

func appendBrowser(modules []shell.Module) []shell.Module {
	return append(modules, browser.Register)
}
