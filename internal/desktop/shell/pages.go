package shell

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// ResourceTarget identifies the independent Files and Git workspace. An empty
// Worktree selects the project's main worktree.
type ResourceTarget struct {
	Node, Project, Worktree string
}

// ResourceTarget returns the explicit selection when Files or Git is shown.
// The zero value follows the current conversation.
func (a *App) ResourceTarget() ResourceTarget {
	if a.paged() == "" {
		return ResourceTarget{}
	}
	return a.resourceTarget
}

// SetResourceTarget selects the workspace shared by Files and Git.
func (a *App) SetResourceTarget(target ResourceTarget) {
	if target.Project == "" {
		target = ResourceTarget{}
	}
	a.resourceTarget = target
}

// ResourceProject is the project named in the Files or Git tab strip.
func (a *App) ResourceProject() *viewmodel.Project {
	target := a.ResourceTarget()
	if target.Project == "" {
		return a.Data.ProjectOf(a.Sidebar.Selected)
	}
	for _, project := range a.Data.Projects {
		if project.ID == target.Project && project.Host == target.Node {
			return project
		}
	}
	return nil
}

// project resolves the explicit Files or Git selection, or the current
// conversation's (or active split tab owner's) workspace for right panels.
func (a *App) project() *panel.Project {
	owner := ""
	if a.Page == ConversationPage && a.panels.splitMounted {
		owner = a.activePanelTabOwner()
	} else if t := a.panes.Active; a.Page == ConversationPage && a.HasWorkspacePane(t.Kind) {
		owner = panePanelKey(t)
	} else {
		owner = a.Sidebar.Selected
	}
	return a.projectForOwner(owner)
}

func (a *App) projectForOwner(owner string) *panel.Project {
	if target := a.ResourceTarget(); target.Project != "" {
		project := a.ResourceProject()
		if project == nil || project.Offline {
			return nil
		}
		if a.sampled() {
			return a.Projects.Of(project.ID)
		}
		if a.Hooks.ResourceWorkspace != nil {
			return a.Hooks.ResourceWorkspace(target)
		}
		return nil
	}
	if owner != "" && a.panels.moduleProjects != nil {
		if pr := a.panels.moduleProjects[owner]; pr != nil {
			return pr
		}
	}
	if !a.sampled() {
		if a.Hooks.WorkspaceProject != nil {
			return a.Hooks.WorkspaceProject()
		}
		return nil
	}
	target, ok := a.targetForOwner(owner)
	if !ok {
		return nil
	}
	if pane := a.workspacePane(target.Kind); pane != nil && pane.Project != nil {
		return pane.Project(a, target.ID)
	}
	pr := a.panelProjectFor(target)
	if pr == nil {
		return nil
	}
	return a.Projects.Of(pr.ID)
}

// OpenPage shows a local page, or "page#subview" one of its registered
// subviews, and reports whether it could.
func (a *App) OpenPage(target string) bool { return a.navigateWelcome(target) }

// navigateWelcome resolves only local pages and their registered subviews.
func (a *App) navigateWelcome(target string) bool {
	id, subview, nested := strings.Cut(target, "#")
	page := Page(id)
	if !a.hasPage(page) {
		return false
	}
	if nested {
		binding := a.nativeWindowBindings[page]
		definition := a.nativePage(page)
		if binding.OpenSubview == nil || definition == nil || a.DemoOn() && !definition.SupportsDemo || !binding.OpenSubview(subview) {
			return false
		}
	}
	a.Navigate(page)
	return true
}

// Navigate shows an available page in the main column.
func (a *App) Navigate(p Page) {
	if !a.hasPage(p) {
		return
	}
	if p != a.Page {
		defer a.Notify()
		a.Settings.CloseFloatingEditor()
		a.Settings.CloseDetails()
	}
	a.sidebarPage = ""
	if page := a.nativePage(p); page != nil && page.HideRail {
		a.sidebarPage = p
	}
	if p == SettingsPage && a.Page != SettingsPage {
		a.before = a.Page
	}
	a.Page, a.shown = p, a.Sidebar.Selected
}

// ToggleSettings opens Settings, or from Settings goes back to the page it
// opened over: the rail's button opens and closes it (user decision
// 2026-11-12).
func (a *App) ToggleSettings() {
	if a.Page == SettingsPage {
		a.Navigate(a.before)
		return
	}
	a.Navigate(SettingsPage)
}

// HomePage returns the assembly's configured default landing page when
// available, falling back to ConversationPage when Projects are enabled or
// the first registered visible workspace page.
func (a *App) HomePage() Page { return a.homePage() }

// homePage returns the assembly's configured default page when available,
// falling back to ConversationPage when Projects are enabled, the first
// registered visible workspace page, or SettingsPage.
func (a *App) homePage() Page {
	if a.defaultPage != "" && a.hasPage(a.defaultPage) {
		return a.defaultPage
	}
	if a.projectsEnabled {
		return ConversationPage
	}
	for _, p := range a.nativePages {
		if !p.HideRail {
			return p.Page
		}
	}
	return SettingsPage
}

// ClosePage closes the independent page shown, back to the home page.
// It reports whether there was one to close.
func (a *App) ClosePage() bool {
	if !a.closable() {
		return false
	}
	a.Navigate(a.homePage())
	return true
}

// closePageTab dispatches Close Tab to the workspace page. Focus stays in a
// project resource after the document leaves, so the next close can close it.
func (a *App) closePageTab(c *ui.Context) bool {
	if close := a.workspaceSlots().Close; close != nil {
		close(c)
		a.mainPane.Focus()
		return true
	}
	k, pr := a.paged(), a.project()
	if k == "" || pr == nil || !pr.CloseShown(k) {
		return false
	}
	a.mainPane.Focus()
	return true
}

// closable reports whether the page shown is an independent page, which
// ⌘W closes.
func (a *App) closable() bool {
	return a.Page != a.homePage() && a.Page != ConversationPage && a.Page != SettingsPage
}

// followSelection goes back to the conversation when the sidebar selects
// another one over a project page, as selecting a session does in the
// reference.
//
// The sidebar also shows beside a host and a project page, where a click on
// the selected session's row, or New session reusing the unsent chat, leaves
// the selection as it is: the sidebar marks those, so they go back too.
func (a *App) followSelection() {
	if !a.projectsEnabled {
		a.shown = a.Sidebar.Selected
		return
	}
	opened := a.Sidebar.TakeShown()
	if a.Sidebar.TakeDraft() {
		opened = true
		// New session: the draft's editor takes the focus, also when the
		// page already shows that draft.
		a.Composer(a.Sidebar.Selected).Focus()
	}
	if opened {
		// A clicked row can name another host's session with the same ID.
		// Record its host before focus restores the previous pane's host.
		target := session(a.Sidebar.Selected)
		a.panes.bind(target, a.Sidebar.SelectedNode())
		a.focusPane(target)
		// A sidebar row, also New session's draft, opens its tab.
		a.openTab(target)
	}
	switch a.Page {
	case ConversationPage, SettingsPage:
		return
	}
	if opened {
		a.Navigate(ConversationPage)
		return
	}
	// Only pages displaying the shared conversation sidebar auto-switch back to
	// ConversationPage when the selected session changes. Independent workspace
	// pages (such as a configured DefaultPage) ignore background SetData updates.
	if a.Page == HostPage || a.Page == ProjectPage || a.sidebarShown() {
		if a.Sidebar.Selected != a.shown {
			a.Navigate(ConversationPage)
		}
		return
	}
	a.shown = a.Sidebar.Selected
}

// extensionDetails reports whether the right column shows an extension's
// details: over the settings or the market.
func (a *App) extensionDetails() bool {
	page := a.nativePage(a.Page)
	return a.Settings.Details != nil && (a.Page == SettingsPage || page != nil && page.ExtensionDetails)
}

// resourceDetails is the project list beside a full-page Files or Git
// document. Panel tabs keep their own compact list-and-document layout.
func (a *App) resourceDetails() bool {
	page := a.nativePage(a.Page)
	return page != nil && page.Resource != "" && page.RenderDetails != nil && a.project() != nil
}

func (a *App) workspaceDetails() bool {
	return a.workspaceSlots().Details != nil || a.resourceDetails()
}

// RevealDetails shows the right column again after its toggle folded it.
func (a *App) RevealDetails() {
	switch {
	case a.Page == PluginPage || a.paged() != "":
		a.pluginWorkspacePrefs().Folded = false
	case a.nativeWorkspacePageDefinition() != nil:
		if a.nativeWorkspacePage != a.Page {
			a.syncNativeWorkspace()
		}
		a.pluginWorkspacePrefs().Folded = false
	case a.Page == HostPage && a.hasDeviceMonitor():
		a.Metrics = true
	case a.Page == ConversationPage:
		a.RevealConversationPanel()
	}
}

// RenderResource supplies the shared workspace project or shows the resource's
// empty state when the active page has no reachable project.
func (a *App) RenderResource(c *ui.Context, render func(*panel.Project)) {
	k := a.paged()
	if k == "" {
		return
	}
	pr := a.project()
	switch {
	case pr != nil:
		render(pr)
	case a.ResourceTarget().Project != "" || a.ResourceProject() != nil:
		// The selected project has no reachable worktree.
		a.unavailable(c)
	default:
		a.projectPrompt(c, k)
	}
}

// projectPrompt fills a Files or Git page without a project: the resource's
// empty state and New project, which opens the window's project editor.
func (a *App) projectPrompt(c *ui.Context, k panel.Kind) {
	kit.Result(c, kit.ResultProps{Icon: panel.ResourceOf(k).Icon, Title: i18n.T(c, "resource_project_empty"), Extra: func() {
		label := i18n.T(c, "project_new")
		kit.Primary(c, label, false).Children(func() {
			ui.Icon(icons.Plus).Style(s.FontSize(16))
			ui.Text(label).Style(s.FontSize(kit.RowFont))
		}).OnClick(a.action(func() { a.Sidebar.OpenEditor(nil) }))
	}}).Style(s.Grow(1), s.Justify(s.Center))
}

// paged is the project resource the page shows, "" for none.
func (a *App) paged() panel.Kind {
	if page := a.nativePage(a.Page); page != nil {
		return page.Resource
	}
	return ""
}

// feature is the rail feature of the page shown, "" for none.
func (a *App) feature() string {
	if a.Page == PluginPage {
		return a.pluginPage
	}
	if a.sidebarShown() {
		return string(ConversationPage)
	}
	if page := a.nativePage(a.Page); page != nil {
		return page.Feature.ID
	}
	return ""
}

// sidebarShown reports whether the page shown was opened from a
// conversation sidebar row, and so keeps that sidebar and the rail's
// conversation entry.
func (a *App) sidebarShown() bool { return a.sidebarPage != "" && a.sidebarPage == a.Page }

// showsConversationNavigation follows the same page slots the navigation column draws.
func (a *App) showsConversationNavigation() bool {
	return a.NavShown() && a.Page != SettingsPage && (a.sidebarShown() || a.workspaceSlots().Navigation == nil)
}
