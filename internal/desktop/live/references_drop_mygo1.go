//go:build mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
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
