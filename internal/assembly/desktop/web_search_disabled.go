//go:build sailry_no_web_search

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendWebSearch(modules []shell.Module) []shell.Module {
	return modules
}
