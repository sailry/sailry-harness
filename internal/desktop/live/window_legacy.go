//go:build !mygo1

package live

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func (*Runtime) trackSession(string, *viewmodel.Conversation)                    {}
func (*Runtime) collectMountedSessions()                                         {}
func (r *Runtime) mountWindow(*ui.Context)                                       {}
func (r *Runtime) wakeSessionAfter(c *ui.Context, _ string, delay time.Duration) { c.After(delay) }
func (r *Runtime) wakeAfter(c *ui.Context, delay time.Duration)                  { c.After(delay) }
func (r *Runtime) requestUpdate(c *ui.Context)                                   { c.Invalidate() }
