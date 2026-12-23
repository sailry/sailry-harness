package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProjectEntityDrop accepts native context from providers registered for this window.
func ProjectEntityDrop(app *shell.App, node protocol.NodeID, project string) func(ui.Element, func(bool), func(composer.Reference)) {
	resolve := func(drag shell.EntityReferenceDrag) composer.Reference {
		for _, provider := range app.EntityReferenceProviders() {
			if provider.ProjectItems != nil && provider.ID == drag.Provider {
				page := composer.Reference{Kind: composer.Page, Source: projectEntitySource(node, project) + provider.ID}
				return droppedEntity(app, node, project, []composer.Reference{page}, drag)
			}
		}
		return composer.Reference{}
	}
	return func(surface ui.Element, over func(bool), drop func(composer.Reference)) {
		surface.OnDragOver(func(drag shell.EntityReferenceDrag, inside bool) {
			over(inside && resolve(drag).Kind == composer.Entity)
		}).OnDrop(func(drag shell.EntityReferenceDrag, _ ui.Point) {
			over(false)
			if item := resolve(drag); item.Kind == composer.Entity {
				drop(item)
			}
		})
	}
}

// A tree drag already names a path on its owning Node. Resolve the draft's
// current worktree at drop time and never interpret the path on this machine.
func (x *conversationActions) bindFolderDrop(surface ui.Element, over func(bool), drop func(composer.Reference)) {
	resolve := func(d panel.FileDrag) (composer.Reference, bool) {
		if !d.Directory || d.Source == nil || x.r.workspace == nil || x.readonly() {
			return composer.Reference{}, false
		}
		session, ok := x.r.session(x.cv.ID)
		if !ok {
			session, ok = x.r.draftWorkspaceSession(x.cv.ID)
		}
		project := x.r.workspace.projects[session.Worktree]
		if !ok || project == nil || project.panel != d.Source {
			return composer.Reference{}, false
		}
		return project.folderReference(d.Path)
	}
	surface.OnDragOver(func(d panel.FileDrag, inside bool) {
		if !inside {
			over(false)
			return
		}
		_, ok := resolve(d)
		over(ok)
	}).OnDrop(func(d panel.FileDrag, _ ui.Point) {
		over(false)
		if ref, ok := resolve(d); ok {
			drop(ref)
		}
	})
}
