package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// SidebarGroup draws a native collapsible title and optional dividers/actions.
type SidebarGroup = kit.SidebarGroup

// SidebarProjectRow draws a generic project row. For an inventory project,
// Services.ProjectActions.DrawRow also binds the Shell menu and folding prefs.
type SidebarProjectRow = kit.SidebarProjectRow

func SidebarEntry(c *ui.Context, key, title string, selected, nested bool, activate func()) {
	kit.SidebarEntry(c, key, title, selected, nested, activate)
}
