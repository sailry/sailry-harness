//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

// Each visible placement owns a paused native player. A virtualized row can
// disappear or be reused while its revision-checked transfer is in flight.
func (r *Runtime) resolveConversationVideo(stage ui.Element, session string, file conversation.File) (*ui.VideoPlayer, bool) {
	v := ui.Local(stage, "video", func() inlineVideo { return inlineVideo{} })
	stage.OnUnmount(v.close)
	if !stage.InView() {
		v.close()
		return nil, false
	}
	if v.cancel != nil {
		return v.player, v.failed
	}
	return r.startInlineVideo(v, session, file, nil)
}
