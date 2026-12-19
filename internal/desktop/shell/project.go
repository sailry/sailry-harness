package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

type ProjectRepository struct {
	Known, Directory bool
	Branch           string
	Repositories     []string
}

type ProjectActions struct {
	NewSession     func(*viewmodel.Project)
	VisibleSession func(*viewmodel.Conversation) bool
	OpenSession    func(*viewmodel.Conversation, func(bool))
	Repository     func() ProjectRepository
	Initialize     func(func(bool))
	// NewTerminal opens an independent terminal in the project's worktree.
	NewTerminal func(*viewmodel.Project)
	// Terminals lists the project's running Node terminals, whichever
	// controller started them; OpenTerminal shows one as a main surface.
	Terminals       func() []ProjectTerminal
	OpenTerminal    func(id string)
	ResourceActions []sidebar.ProjectResourceAction
	WorktreePath    string
	// Controls draws the controls packages add to the page, after its own.
	Controls func(*ui.Context)
}

// ProjectTerminal is a running terminal in one of a project's worktrees, the
// sidebar's row of it.
type ProjectTerminal = sidebar.Terminal

// ProjectView is resolved from the current window on each frame.
type ProjectView struct {
	Project          *viewmodel.Project
	HostName         string
	Sampled          bool
	BatchSessionMenu func(*ui.Context, *ui.Menu, []*viewmodel.Conversation)
	Observe          func()
}

type ProjectOverviewRenderer func(*ui.Context, *ProjectOverview, ProjectView)

// ProjectOverview belongs to one mounted project, including while hidden by a demo.
type ProjectOverview struct {
	Node, Project string
	Tab           int
	Search        string
	Selection     kit.RowSelection[string]
	Pending       bool
	Opening       string // the session row whose opening is pending
	Initialize    bool
	Repositories  []string
	Actions       ProjectActions
}

func (a *App) OpenProject(project *viewmodel.Project, actions ProjectActions) {
	if !a.projectsEnabled || project == nil {
		return
	}
	a.overview = &ProjectOverview{Node: project.Host, Project: project.ID, Actions: actions}
	a.Host = project.Host
	a.Navigate(ProjectPage)
}

func (a *App) ProjectOwner() (node, project string, shown bool) {
	if a.Page != ProjectPage || a.overview == nil {
		return "", "", false
	}
	return a.overview.Node, a.overview.Project, true
}

func (a *App) overviewProject() *viewmodel.Project {
	if a.overview == nil {
		return nil
	}
	for _, project := range a.Data.Projects {
		if project.Host == a.overview.Node && project.ID == a.overview.Project {
			return project
		}
	}
	return nil
}

func (a *App) projectView(c *ui.Context, observe func()) {
	project := a.overviewProject()
	if project == nil || a.projectRenderer == nil {
		a.unavailable(c)
		return
	}
	data := ProjectView{Project: project, Sampled: a.sampled(), BatchSessionMenu: a.Sidebar.BatchSessionMenu, Observe: observe}
	if a.RemoteHostsEnabled() {
		for _, host := range a.Data.Hosts {
			if host.ID == project.Host {
				data.HostName = a.hostName(c, host.Name)
				break
			}
		}
	}
	a.projectRenderer(c, a.overview, data)
}
