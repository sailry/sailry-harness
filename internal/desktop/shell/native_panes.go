package shell

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

// WorkspacePane contributes one kind of main-workspace surface. Callbacks
// operate on the supplied window. Close releases the module's surface;
// the shell removes its tab, split placement and panel. The module's
// window binding releases window-scoped resources on shutdown. Split
// optionally opens a sibling surface and returns its ID.
type WorkspacePane struct {
	Kind   panes.Kind
	Icon   *ui.SVG
	Exists func(*App, string) bool
	Title  func(*App, *ui.Context, string) string
	Render func(*App, *ui.Context, string)
	// HeaderTitle can supply an identity distinct from the workspace tab title.
	HeaderTitle   func(*App, *ui.Context, string)
	HeaderActions func(*App, *ui.Context, string, float32)
	Project       func(*App, string) *panel.Project
	Close         func(*App, string)
	Split         func(*App, string) (string, bool)
	// Beside offers an optional creation action for a focused conversation.
	// Return nil when unavailable. Merely opening the menu must have no effects.
	Beside func(*App, *ui.Context, string) (label string, create func() (string, bool))
}

func (a *Assembly) RegisterWorkspacePane(pane WorkspacePane) {
	if a.HasWorkspacePane(pane.Kind) {
		panic(fmt.Sprintf("shell: duplicate workspace pane %q", pane.Kind))
	}
	a.SetWorkspacePane(pane)
}

// SetWorkspacePane replaces the pane together with its native page when a
// product reconfigures an existing module during assembly.
func (a *Assembly) SetWorkspacePane(pane WorkspacePane) {
	if pane.Kind == "" || pane.Kind == panes.Session || pane.Icon == nil || pane.Exists == nil || pane.Title == nil || pane.Render == nil || pane.Close == nil {
		panic(fmt.Sprintf("shell: workspace pane %q requires a module kind, icon, existence check, title, renderer and close action", pane.Kind))
	}
	if a.workspacePanes == nil {
		a.workspacePanes = make(map[panes.Kind]*WorkspacePane)
	}
	a.workspacePanes[pane.Kind] = &pane
}

func (a Assembly) HasWorkspacePane(kind panes.Kind) bool { return a.workspacePanes[kind] != nil }

func (a *App) workspacePane(kind panes.Kind) *WorkspacePane { return a.workspacePanes[kind] }

func (a *App) HasWorkspacePane(kind panes.Kind) bool { return a.workspacePane(kind) != nil }

// WorkspacePaneVisible includes inactive siblings in the current split.
func (a *App) WorkspacePaneVisible(kind panes.Kind, id string) bool {
	if a.Page != ConversationPage {
		return false
	}
	target := panes.Target{Kind: kind, ID: id}
	if target == a.panes.Active {
		return true
	}
	g := a.panes.Group(target)
	return g >= 0 && g == a.panes.Group(a.panes.Active)
}

// OpenBesideConversation uses normal tab docking, falling back to a kept
// workspace tab when the current split does not have room for another pane.
func (a *App) OpenBesideConversation(c *ui.Context, kind panes.Kind, id string) bool {
	if !a.projectsEnabled || !a.HasWorkspacePane(kind) || id == "" || !a.workspacePane(kind).Exists(a, id) {
		return false
	}
	target := panes.Target{Kind: kind, ID: id}
	dest := session(a.Sidebar.Selected)
	if dest.ID != "" && a.paneExists(dest) && !a.WorkspacePaneVisible(kind, id) && a.panes.Group(target) < 0 && a.canPlacePane(c, dest, target, panes.Right) {
		a.Navigate(ConversationPage)
		a.panes.seen = a.Sidebar.Selected
		a.dropPane(c, dest, target, "", panes.Right)
		if a.WorkspacePaneVisible(kind, id) {
			return true
		}
	}
	if !a.OpenWorkspacePane(kind, id) {
		return false
	}
	a.KeepWorkspacePane(kind, id)
	return true
}

// ActiveWorkspacePane identifies the focused module surface on the
// conversation page. A conversation or another page returns a zero target.
func (a *App) ActiveWorkspacePane() panes.Target {
	if t := a.panes.Active; a.Page == ConversationPage && a.HasWorkspacePane(t.Kind) {
		return t
	}
	return panes.Target{}
}
