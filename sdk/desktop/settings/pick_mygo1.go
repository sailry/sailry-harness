//go:build mygo1

package settings

import (
	"github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// Pick fills the available row and delivers an updated index through OnChange.
func Pick(c *ui.Context, key any, title string, chosen *int, options []string, disabled bool) ui.Element {
	return settings.Pick(c, key, title, chosen, options, disabled).Style(style.Width(style.Fill))
}
