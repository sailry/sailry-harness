// Package projectsdesktop provides the opt-in Harness Desktop module that
// enables the Projects workspace (ConversationPage) and registers the
// "project" memory kind and scope for Memory settings.
package projectsdesktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	memorydesktop "github.com/sailry/sailry-harness/modules/memory/desktop"
)

// PageID is the stable navigation ID for the Projects workspace page.
const PageID shell.Page = shell.ConversationPage

// Register enables the Projects workspace in assembly and registers the
// "project" memory kind and scope for Memory settings UI.
func Register(assembly *shell.Assembly) {
	assembly.EnableProjects = true
	memorydesktop.RegisterKind("project")
	memorydesktop.RegisterScope("project")
}
