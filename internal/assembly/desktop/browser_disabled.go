//go:build sailry_no_browser

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func appendBrowser(modules []shell.Module) []shell.Module {
	return modules
}
