//go:build mygo1

package settings

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

func Switch(c *ui.Context, key any, title, description string, on *bool, disabled bool) ui.Element {
	return settings.Switch(c, key, title, description, on, disabled)
}
