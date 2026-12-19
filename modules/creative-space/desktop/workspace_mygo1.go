//go:build mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

// The controller outlives any one mount (page, split or panel). Its local
// revision publishes edits and completed requests, never pointer motion.
func (w *workspace) binding() native.WindowBinding {
	w.initView()
	return native.WindowBinding{Render: w.render, Slots: w.slots, Sync: w.sync, Close: w.close}
}

func (w *workspace) initView() {
	if w == nil {
		return
	}
	if w.observe == nil {
		revision := ui.NewSignal(uint64(0))
		w.observe = func() { revision.Get() }
		w.notify = func() {
			revision.Set(revision.Peek() + 1)
			if w.app != nil {
				w.app.Notify()
			}
		}
	}
}
func (w *workspace) watch() {
	if w == nil {
		return
	}
	w.initView()
	w.observe()
}

func (w *workspace) action(run func()) func() {
	return func() { run(); w.publish() }
}

func (w *workspace) controls(render func()) {
	ui.Dynamic(func() { w.watch(); render() })
}

// Only switching the target or entering/leaving a loading state replaces
// the stage. Draft revisions, in-flight saves and selection are not keys.
type boardKey struct {
	project               *projectState
	tab                   *canvasTab
	loading, docked, demo bool
}

func (w *workspace) boardKey() boardKey {
	w.watch()
	w.app.Observe()
	p := w.current
	k := boardKey{project: p, demo: w.app.DemoOn(), docked: w.visible != nil && w.visible()}
	if p != nil {
		k.tab = p.active
		if t := p.active; t != nil {
			k.loading = t.deleting || t.loading && t.canvas.Revision == 0
		}
	}
	return k
}

func (w *workspace) dialogs(c *ui.Context) {
	ui.DynamicOn(func() *projectPicker {
		w.watch()
		w.app.Observe()
		if p := w.current; p != nil {
			return p.picker
		}
		return nil
	}, func(q *projectPicker) {
		if q != nil {
			w.current.renderProjectPicker(c)
		}
	})
	ui.DynamicOn(func() *form {
		w.watch()
		w.app.Observe()
		if p := w.current; p != nil {
			return p.dialog
		}
		return nil
	}, func(f *form) {
		if f != nil {
			w.current.renderForm(c)
		}
	})
}
