//go:build sailry_no_market

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendMarket(modules []shell.Module) []shell.Module {
	return modules
}
