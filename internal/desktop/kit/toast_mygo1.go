//go:build mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/toast"
)

var cssEase = ui.CubicBezier(.25, .1, .25, 1)

// ToastHost mounts the same top layer as the standalone host windows.
func ToastHost(c *ui.Context) { toast.Host(c) }
