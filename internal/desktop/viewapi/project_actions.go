package viewapi

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type ProjectActions struct {
	// DrawDirectory uses the window's project order, sort menu and folder
	// disclosures. Only open folders mount their product-specific children.
	DrawDirectory func(c *ui.Context, title string, children func(protocol.ProjectID, bool))
	// DrawRow draws this Node's inventory project with its Shell menu and
	// persistent disclosure. The page supplies selection and filtered children.
	DrawRow   func(c *ui.Context, id protocol.ProjectID, selected bool, selectProject, children func()) bool
	Create    func() bool
	Edit      func(protocol.ProjectID) bool
	AskRemove func(*ui.Context, protocol.ProjectID) bool
}
