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
	Current          func() *viewmodel.Project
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

// A delivery may replace the entire project graph. Only the overview owner
// and displayed header fields determine the lifetime of the page.
func (a *App) projectView(c *ui.Context) {
	type header struct {
		owner                                 *ProjectOverview
		name, path, branch, icon, color, host string
		offline, sampled                      bool
	}
	ui.DynamicOn(func() header {
		a.Observe()
		p := a.overviewProject()
		if p == nil {
			return header{}
		}
		h := header{owner: a.overview, name: p.Name, path: p.Path, branch: p.Branch, icon: p.Icon, color: p.Color, offline: p.Offline, sampled: a.sampled()}
		if a.RemoteHostsEnabled() {
			for _, host := range a.Data.Hosts {
				if host.ID == p.Host {
					h.host = a.hostName(c, host.Name)
					break
				}
			}
		}
		return h
	}, func(h header) {
		if h.owner == nil || a.projectRenderer == nil {
			a.unavailable(c)
			return
		}
		a.projectRenderer(c, h.owner, ProjectView{Project: a.overviewProject(), Current: a.overviewProject, Sampled: h.sampled, HostName: h.host, BatchSessionMenu: a.Sidebar.BatchSessionMenu, Observe: a.Observe})
	})
}
