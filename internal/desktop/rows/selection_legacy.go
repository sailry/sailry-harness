//go:build !mygo1

package rows

import "github.com/egoist/mygo/ui"

// Selection must satisfy MyGo's sealed Selector for legacy tables and grids.
type Selection[K comparable] = ui.Selection[K]
