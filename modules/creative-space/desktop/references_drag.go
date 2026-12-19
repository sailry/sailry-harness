//go:build !mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
)

func (w *workspace) renderReferenceDrag(c *ui.Context, p *projectState, t *canvasTab) {
	button := kit.IconButton(c.Key("drag-reference"), icons.Cards, i18n.T(c, "creative_drag_reference"), 28, false)
	if p == nil || p.workspace != w || t != p.active || !referenceableTab(t) {
		button.Disabled(true)
		return
	}
	item := canvasReference(p.project, &t.committed)
	if ids := t.editor.selectedIDs(&t.canvas, t.selected); len(ids) > 0 {
		selection := selectionReferences(p.project, &t.committed, ids)
		if len(selection) == 0 {
			button.Disabled(true)
			return
		}
		item = shell.EntityReferenceItem{Project: p.project, Label: "creative_reference_selection", Selection: selection}
	}
	button.Drag(shell.EntityReferenceDrag{App: w.app, Node: p.node, Provider: model.ModuleID, Item: item})
}
