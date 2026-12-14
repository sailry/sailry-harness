// Package projectsdesktop provides the opt-in Harness Desktop module that
// enables the Projects workspace (ConversationPage) and registers the
// "project" memory kind and scope when memory is enabled.
package projectsdesktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

// PageID is the stable navigation ID for the Projects workspace page.
const PageID shell.Page = shell.ConversationPage

// Register enables the Projects workspace in assembly and registers the
// "project" memory kind and scope when memory is enabled.
func Register(assembly *shell.Assembly) {
	assembly.EnableProjects = true
	assembly.ProjectOverviewRenderer = renderOverview
	registerProjectMemory()
}
