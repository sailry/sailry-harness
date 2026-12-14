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

// SidebarTree indents a group of child rows with the session tree guide.
func SidebarTree(c *ui.Context, children func()) { kit.SidebarTree(c, children) }

// SidebarTreeGuide uses the same guide inside a native tree item group.
func SidebarTreeGuide(c *ui.Context, center float32) { kit.SidebarTreeGuide(c, center) }

// SidebarSearch draws a full-width filter with an inset clear and close action.
func SidebarSearch(c *ui.Context, query *string, open *bool, label, placeholder, closeLabel string) {
	kit.SidebarSearch(c, query, open, label, placeholder, closeLabel)
}

// SidebarEmptyRow aligns a non-interactive hint with the child labels.
func SidebarEmptyRow(c *ui.Context, text string) { kit.SidebarEmptyRow(c, text) }

// SidebarFolderRow draws a generic collapsible folder row with optional
// badge, hover actions, context menu, and indented children.
type SidebarFolderRow = kit.SidebarFolderRow

// SidebarListRow draws a selectable flat or nested sidebar row with optional
// leading mark, detail line, hover-aware trailing slot, and context menu.
// DrawConnection uses the shared single-line layout with a trailing status dot.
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

// InspectorScroll places the scrollbar outside the shared content gutter.
func InspectorScroll(c *ui.Context) ui.Element { return kit.InspectorScroll(c) }

// InspectorList shows a limited set of rows with a local expansion control.
func InspectorList(c *ui.Context, count, limit int, row func(*ui.Context, int)) {
	kit.InspectorList(c, count, limit, row)
}

// InspectorActionRow shares one hover surface between a row and its menu.
func InspectorActionRow(c *ui.Context, id, title, menuLabel string, disabled bool, open func(), content func(), menu func(*Menu)) {
	kit.InspectorActionRow(c, id, title, menuLabel, disabled, open, content, menu)
}

// InspectorButton aligns an action with the context panel's content edges.
func InspectorButton(c *ui.Context, title string) ui.Element { return kit.InspectorButton(c, title) }

// InspectorStatusRow floats a menu over the status without resizing the title.
func InspectorStatusRow(c *ui.Context, id, title, menuLabel string, disabled bool, open func(), content, status func(), menu func(*Menu)) {
	kit.InspectorStatusRow(c, id, title, menuLabel, disabled, open, content, status, menu)
}
