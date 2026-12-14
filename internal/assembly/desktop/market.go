//go:build !sailry_no_market

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	market "github.com/sailry/sailry-harness/modules/market/desktop"
)

func appendMarket(modules []shell.Module) []shell.Module {
	return append(modules, market.Register)
}
