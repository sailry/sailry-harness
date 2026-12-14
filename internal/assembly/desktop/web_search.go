//go:build !sailry_no_web_search

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	websearch "github.com/sailry/sailry-harness/modules/web-search/desktop"
)

func appendWebSearch(modules []shell.Module) []shell.Module {
	return append(modules, websearch.Register)
}
