//go:build !mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
)

func (p *projectState) renderProjectPicker(c *ui.Context) {
	q := p.picker
	if q == nil {
		return
	}
	if !q.valid(p) || importTree(q.ctx, p.services, q.key) != q.tree {
		p.closeProjectPicker()
		return
	}
	q.browser.View(c.Key(q))
	if q.failed {
		q.failed = false
		p.notice(c, "creative_import_failed", true)
	}
	if p.picker == q && !q.browser.Showing() {
		p.closeProjectPicker()
	}
}
