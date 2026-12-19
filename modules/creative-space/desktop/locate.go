package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// Only a user click may navigate. Resolve the file against the current draft
// after loading; a receipt is not permission to recreate a removed card.
type outputLocation struct {
	scope
	model.Destination
	file   string
	opened bool
}

func (p *destinationPicker) reveal(c *ui.Context, r *model.OutputReceipt, file string) {
	if p.App == nil || p.App.DemoOn() || p.OwnerNode == "" || p.current == nil || r == nil || r != p.receipt || r.Status != "placed" || r.CanvasID != p.current.CanvasID || r.FrameID != p.current.FrameID || !model.ValidPath(file) || !slices.Contains(r.Paths, file) {
		return
	}
	w := workspaceFor(p.App)
	if w == nil || w.app.Data == nil {
		return
	}
	key := projectScope(p.OwnerNode, p.Project, w.services.Node)
	pr := w.app.Data.ProjectOf(p.Session)
	if pr == nil || pr.Offline || key.project == "" || key != projectScope(pr.Host, pr.ID, w.services.Node) {
		return
	}
	defer w.publish()
	w.chosen = key
	w.locate = &outputLocation{scope: key, Destination: *p.current, file: file}
	if !w.app.OpenBesideConversation(c, canvasPane, canvasPaneID) {
		w.app.Navigate(PageID)
	}
	if state := w.projects[key]; state != nil {
		state.refresh()
	}
}

func (w *workspace) locateOutput(p *projectState) {
	l := w.locate
	if l.scope != p.scope || p.dialog != nil {
		w.locate = nil
		return
	}
	if !l.opened {
		l.opened = true
		for _, s := range p.summaries {
			if s.ID == l.CanvasID {
				p.open(s)
				break
			}
		}
	}
	t := p.active
	if t == nil || t.canvas.ID != l.CanvasID || t.deleting {
		w.locate = nil
		return
	}
	if t.loading || t.saving || t.importing {
		return
	}
	w.locate = nil
	for _, n := range t.canvas.Nodes {
		if n.Parent == l.FrameID && n.Path == l.file {
			t.selected = n.ID
			t.editor.selectOnly(n.ID)
			t.editor.focusNode = n.ID
			w.previews.refresh()
			t.editor.redraw()
			return
		}
	}
	// A user may have moved or removed the result since the delivery.
	t.editor.fit()
}
