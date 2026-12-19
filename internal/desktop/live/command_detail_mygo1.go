//go:build mygo1

package live

import "github.com/egoist/mygo/ui"

type commandDetailMount struct {
	consumers int
	ready     *ui.Signal[bool]
}

func (m *commandDetailMount) publish() {
	if m.ready != nil {
		m.ready.Set(true)
	}
}

func (m *commandDetailMount) visible() bool { return m.consumers > 0 }

// A disclosure can appear in several slots. Releasing the last one is
// deferred until its replacement has had a chance to bind the same read.
func (r *Runtime) observeCommandDetail(key commandDetailKey, read *commandDetailRead) {
	if read.ready == nil {
		read.ready = ui.NewSignal(false)
	}
	read.ready.Get()
	read.consumers++
	c := ui.Current()
	ui.OnCleanup(func() {
		read.consumers--
		if read.consumers == 0 {
			c.Post(func() {
				if read.consumers == 0 && r.commands.details[key] == read {
					read.cancel()
					delete(r.commands.details, key)
				}
			})
		}
	})
}
