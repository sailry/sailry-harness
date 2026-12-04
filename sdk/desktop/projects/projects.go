// Package projects exposes the opt-in Harness Desktop Projects module for
// downstream products.
package projects

import (
	projectsdesktop "github.com/sailry/sailry-harness/modules/projects/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop"
)

// PageID is the stable navigation ID for the Projects workspace page.
const PageID desktop.Page = projectsdesktop.PageID

// Register enables the Projects workspace (ConversationPage) in assembly and
// registers the "project" memory kind and scope for Memory settings UI.
func Register(assembly *desktop.Assembly) {
	projectsdesktop.Register(assembly)
}
