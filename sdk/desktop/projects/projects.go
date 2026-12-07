// Package projects exposes the opt-in Harness Desktop Projects module for
// downstream products.
package projects

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	projectsdesktop "github.com/sailry/sailry-harness/modules/projects/desktop"
)

// PageID is the stable navigation ID for the Projects workspace page.
const PageID shell.Page = projectsdesktop.PageID

// Register enables the Projects workspace (ConversationPage) in assembly and
// registers the "project" memory kind and scope for Memory settings UI.
func Register(assembly *shell.Assembly) {
	projectsdesktop.Register(assembly)
}
