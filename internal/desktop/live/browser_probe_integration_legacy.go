//go:build integration && !mygo1

package live

import "github.com/egoist/mygo"

func (r *Runtime) bindProbeWindow(w *mygo.Window) {
	r.SetInvalidate(w.Invalidate)
	r.SetUpdate(w.Update)
}
