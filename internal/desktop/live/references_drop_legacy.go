//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProjectEntityDrop accepts native context from providers registered for this window.
func ProjectEntityDrop(app *shell.App, node protocol.NodeID, project string) func(ui.Element) (composer.Reference, bool) {
	resolve := func(drag shell.EntityReferenceDrag) composer.Reference {
		for _, provider := range app.EntityReferenceProviders() {
			if provider.ProjectItems != nil && provider.ID == drag.Provider {
				page := composer.Reference{Kind: composer.Page, Source: projectEntitySource(node, project) + provider.ID}
				return droppedEntity(app, node, project, []composer.Reference{page}, drag)
			}
		}
		return composer.Reference{}
	}
	return func(surface ui.Element) (composer.Reference, bool) {
		if drop, ok := ui.Drop[shell.EntityReferenceDrag](surface); ok {
			return resolve(drop), false
		}
		if drag, ok := ui.DragOver[shell.EntityReferenceDrag](surface); ok {
			return composer.Reference{}, resolve(drag).Kind == composer.Entity
		}
		return composer.Reference{}, false
	}
}
