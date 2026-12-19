package viewapi

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/style"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type ProjectActions struct {
	// DrawDirectory uses the window's project order, sort menu and folder
	// disclosures. Only open folders mount their product-specific children.
	DrawDirectory func(c *ui.Context, title string, children func(protocol.ProjectID, bool))
	// DrawDirectoryMenu is DrawDirectory whose project rows' Shell menus also
	// build menu's items after the new-session item. menu reports whether one
	// of its items was chosen, which opens that project's disclosure. Nil when
	// the host predates it; a nil menu draws DrawDirectory.
	DrawDirectoryMenu func(c *ui.Context, title string, menu func(protocol.ProjectID, *ui.Menu) bool, children func(protocol.ProjectID, bool))
	// DrawDirectoryWith is DrawDirectoryMenu for a page whose tree is not
	// sessions: its header carries the page's own actions in place of the
	// Shell's sort menu (and its archived sessions) and add-project button,
	// and children are never asked for archived ones. Nil when the host
	// predates it.
	DrawDirectoryWith func(c *ui.Context, o DirectoryOptions)
	// DrawRow draws this Node's inventory project with its Shell menu and
	// persistent disclosure. The page supplies selection and filtered children.
	DrawRow   func(c *ui.Context, id protocol.ProjectID, selected bool, selectProject, children func()) bool
	Create    func() bool
	Edit      func(protocol.ProjectID) bool
	AskRemove func(*ui.Context, protocol.ProjectID) bool
}

// DirectoryOptions are a page's project directory (DrawDirectoryWith).
type DirectoryOptions struct {
	Title string
	// Actions draws the header's actions, in color: the page's sort menu,
	// add button and the like. Nil leaves the header without any.
	Actions func(c *ui.Context, color style.Color)
	// Menu adds items to a project row's Shell menu, as DrawDirectoryMenu's.
	Menu func(protocol.ProjectID, *ui.Menu) bool
	// Children draws an open project's tree.
	Children func(protocol.ProjectID)
	// Before draws above the projects, under the header: a search line.
	Before func(c *ui.Context)
	// Filter, when set, lists a project only where shown, and holds it open
	// where open without changing its saved disclosure: a search keeps the
	// projects it found something in, open. Nil lists every project.
	Filter func(protocol.ProjectID) (shown, open bool)
}
