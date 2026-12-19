package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

// Each window docks its existing editor; the split and full page never own
// separate copies of a draft. The project stays pinned while the split lives.
const canvasPane = "creative-space"
const canvasPaneID = "creative-editor"

func workspaceFor(a *native.App) *workspace {
	value, _ := windows.Load(a.Panel)
	w, _ := value.(*workspace)
	return w
}

func (w *workspace) dock(c *ui.Context, p *projectState) {
	w.chosen = p.scope
	if !w.app.OpenBesideConversation(c, canvasPane, canvasPaneID) {
		w.app.Navigate(PageID)
	}
}

func (t *canvasTab) arrange() {
	if t.deleting || t.loading || t.importing || t.recovery.blocked() || t.editor.drag != nil || !t.finishInline(nil, false) {
		return
	}
	ids := t.editor.selectedIDs(&t.canvas, t.selected)
	if t.selected != "" && len(ids) == 0 {
		return
	}
	before := t.canvas.Clone()
	model.ArrangeSelection(&t.canvas, ids)
	if t.canvas.Validate() != nil {
		t.canvas = before
		return
	}
	t.checkpoint(before)
	if len(ids) == 0 {
		t.editor.fit()
	}
}
