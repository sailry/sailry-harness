//go:build integration && mygo1

package live

import "github.com/egoist/mygo"

// The mounted context already owns delivery through its Post callback.
func (r *Runtime) bindProbeWindow(*mygo.Window) {}
