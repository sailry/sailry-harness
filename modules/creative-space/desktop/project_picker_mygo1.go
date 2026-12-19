//go:build mygo1

package desktop

import "github.com/egoist/mygo/ui"

func (p *projectState) renderProjectPicker(c *ui.Context) {
	q := p.picker
	if q == nil {
		return
	}
	if !q.valid(p) || importTree(q.ctx, p.services, q.key) != q.tree {
		p.closeProjectPicker()
		p.publish()
		return
	}
	q.browser.View(c)
	// The picker owns its own Escape/close handling. Observe the outcome
	// after input without driving a frame loop or reopening the modal.
	ui.AfterFrame(func() {
		if p.picker != q {
			return
		}
		if q.failed {
			q.failed = false
			p.notice(c, "creative_import_failed", true)
		}
		if !q.browser.Showing() || !q.valid(p) {
			p.closeProjectPicker()
			p.publish()
		}
	})
}
