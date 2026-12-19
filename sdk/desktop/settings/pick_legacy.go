//go:build !mygo1

package settings

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// Pick fills the available row and reports whether its indexed selection changed.
func Pick(c *ui.Context, key any, title string, chosen *int, options []string, disabled bool) bool {
	return settings.Pick(c, key, title, chosen, options, disabled).Fill().Changed()
}
