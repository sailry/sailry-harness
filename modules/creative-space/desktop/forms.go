package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// Only destructive actions and recovery need a window-level decision.
type form struct {
	action, name string
	revision     uint64
	tab          *canvasTab
}

func (p *projectState) apply(c *ui.Context, f *form) {
	t := f.tab
	if p.dialog != f || t == nil || t.deleting || p.tab(t.canvas.ID) != t {
		return
	}
	switch f.action {
	case "reload", "replace":
		p.resolve(c, f)
	case "copy":
		canvas := t.canvas.Clone()
		canvas.ID, canvas.Name, canvas.Revision = model.NewID(), strings.TrimSpace(f.name), 0
		if canvas.Validate() != nil {
			p.notice(c, "creative_invalid", true)
			return
		}
		p.createCanvas(c, canvas)
	case "discard":
		p.drop(t)
	case "clear":
		if p.active == t && t.canvas.Revision == f.revision && t.canClear() {
			t.clearContents()
			p.notice(c, "creative_clear_done", false)
		}
	case "delete":
		p.deleteCanvas(t)
	}
	p.dialog = nil
}

func (p *projectState) createCanvas(c *ui.Context, canvas model.Canvas) {
	t := &canvasTab{owner: p, canvas: canvas}
	p.tabs = append(p.tabs, t)
	p.active = t
	p.write(c, t, true)
}
