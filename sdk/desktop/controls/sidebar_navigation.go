package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// SidebarPane lays out the navigation column's standard header, scrolling
// body, and optional footer scaffold.
type SidebarPane = kit.SidebarPane

// SidebarGroup draws a native collapsible title and optional actions.
type SidebarGroup = kit.SidebarGroup

// SidebarFolderRow draws a generic collapsible folder row with optional
// badge, hover actions, context menu, and indented children.
type SidebarFolderRow = kit.SidebarFolderRow

// SidebarListRow draws a selectable flat or nested sidebar row with optional
// leading mark, 12px detail line, hover-aware trailing slot, and context menu.
type SidebarListRow = kit.SidebarListRow

// SidebarProjectRow draws a generic project row. For an inventory project,
// Services.ProjectActions.DrawRow also binds the Shell menu and folding prefs.
type SidebarProjectRow = kit.SidebarProjectRow

func SidebarEntry(c *ui.Context, key, title string, selected, nested bool, activate func()) {
	kit.SidebarEntry(c, key, title, selected, nested, activate)
}

// SidebarIconEntry is SidebarEntry with an optional leading mark before the
// title, such as ui.Image of a colored SVG, which keeps its own colors when
// the row hovers or is selected. A nil leading draws SidebarEntry.
func SidebarIconEntry(c *ui.Context, key, title string, selected, nested bool, leading func(), activate func()) {
	kit.SidebarIconEntry(c, key, title, selected, nested, leading, activate)
}

// SidebarIconEntryTrailing is SidebarIconEntry with an optional trailing slot
// after the title, such as a count badge or health indicator. A nil trailing
// draws SidebarIconEntry.
func SidebarIconEntryTrailing(c *ui.Context, key, title string, selected, nested bool, leading, trailing func(), activate func()) {
	kit.SidebarIconEntryTrailing(c, key, title, selected, nested, leading, trailing, activate)
}

// SidebarDetailRowHeight is a SidebarDetailEntry's height.
const SidebarDetailRowHeight = kit.SidebarDetailRowHeight

// SidebarDetailEntry is SidebarIconEntry with a short detail line under the
// title; the whole row is one button. An empty detail draws SidebarIconEntry.
func SidebarDetailEntry(c *ui.Context, key, title, detail string, selected, nested bool, leading func(), activate func()) {
	kit.SidebarDetailEntry(c, key, title, detail, selected, nested, leading, activate)
}

// NewSessionButton is the Shell sidebar's full-width "+ label" primary
// button, in the theme's new-session look, for a page's own "new" entry
// at the head of its navigation. The caller binds OnClick.
func NewSessionButton(c *ui.Context, key any, label string) ui.Element {
	return kit.NewSessionButton(c, key, label)
}
