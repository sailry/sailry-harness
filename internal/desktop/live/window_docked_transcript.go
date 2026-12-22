package live

import (
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Contact avatars and footer metadata follow host updates, not message
// deltas. Inline results already have their own per-card bindings.
func (x *conversationActions) ObserveDockedDetails()  { x.r.App.Observe() }
func (a *dockedHistoryActions) ObserveDockedDetails() { a.live.ObserveDockedDetails() }

// DockedResourceRevision identifies the resources retained by this mounted
// feed. The same session may also be mounted in another panel with its own
// file actions. A missing or provisional binding cannot authorize reuse.
func (x *conversationActions) DockedResourceRevision() (uint64, string) {
	id, err := protocol.ParseSessionID(x.cv.ID)
	if err != nil {
		return 0, ""
	}
	feed := x.r.conversationFeeds[id]
	if feed == nil || feed.bound == nil {
		return 0, ""
	}
	var scope string
	if source := x.resourceSource; source != nil {
		if source.retired || source.owner != x.r || source.session != x.cv.ID {
			return 0, ""
		}
		scope = source.id
		if scope == "" {
			// A fresh unadmitted panel differs from an unscoped view. It
			// cannot retain authorized actions from a previous source.
			scope = "unadmitted"
		}
	}
	return feed.resourceRevision, scope
}

// History owns a separate read-only projection. Forward only the transcript
// identities and clocks, never a writable action interface.
func (a *dockedHistoryActions) DockedTextGeneration() (uint64, uint64) {
	x := a.live
	p := x.r.conversationPresentations[x.cv]
	if p.preview || p.offline || p.overlay != nil {
		return 0, 0
	}
	return p.generation, x.r.controller.Revision()
}

func (a *dockedHistoryActions) DockedResourceRevision() (uint64, string) {
	return a.live.DockedResourceRevision()
}

func (a *dockedHistoryActions) TranscriptClock(row int) (time.Time, time.Time) {
	return a.live.TranscriptClock(row)
}
