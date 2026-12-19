//go:build mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

func thumbnailTranscript(c *ui.Context, r *Runtime, view *conversation.State, id string, turns []conversation.Turn, sess *conversation.Session) {
	r.App.OnSession(id, func() {
		drainRuntimeQueue(r, c)
		view.UpdateSession(id, turns, sess, referenceViewActions{})
	})
	windowColumn(c, func() { conversation.View(c, view, id, turns, sess, referenceViewActions{}) })
	ui.AfterFrame(func() { view.FinishFrame(); r.pruneAttachmentImages() })
}
