package live

import "github.com/sailry/sailry-harness/internal/protocol"

// Keep at most one idle, still-authorized tab per Node. Retaining the live
// subscription rather than replaying a detached snapshot means a reconnect,
// deletion or changed transcript still goes through the normal reducer.
func (r *Runtime) selectWarmConversation() {
	previous := r.warmConversation
	r.warmConversation = protocol.SessionID{}
	if r.App == nil || r.App.Data == nil || r.App.DemoOn() || r.controller == nil || len(r.conversationSeen) == 0 {
		return
	}
	for id, feed := range r.conversationFeeds {
		if r.conversationSeen[id] || feed.reveal != nil || id == previous && r.warmConversation != (protocol.SessionID{}) {
			continue
		}
		cached := r.conversationCache[id]
		s := cached.state
		if !cached.ok || cached.generation == 0 || cached.stale || !s.Connected || s.Loading || s.LoadingOlder || s.Removed || s.Err != nil || s.OlderErr != nil || len(s.Snapshot.Missing) > 0 || len(s.Snapshot.Drafts) > 0 {
			continue
		}
		page := s.Snapshot.Page
		if page.Session != id || len(page.Runs) > 5 || len(page.Entries) > 32 || len(page.Queue.Items) > 0 || !idleOpeningPage(page) {
			continue
		}
		key := id.String()
		if !r.App.HasConversationTab(key) || r.App.Messages.HasTranscriptAnchor(key) {
			continue
		}
		cv := r.App.Data.Find(key)
		if cv == nil || cv.Offline || cv.Node != r.controller.Target().String() || r.composerOutgoing[key] != nil || r.composerTrayOutgoing[key] != nil {
			continue
		}
		view := r.conversationPresentations[cv]
		if view.generation != cached.generation || view.overlay != nil || view.offline || !r.controller.Connected() {
			continue
		}
		r.warmConversation = id
		if id != previous {
			return
		}
	}
}

// Expanded history, attachments and live tools must be released on unmount.
// Bound the extra resident text even when a single entry exceeded the wire
// page budget. Check once on departure, not on every streaming frame.
func idleOpeningPage(p protocol.ConversationPage) bool {
	remaining := 512 << 10
	for _, run := range p.Runs {
		if !checkpointRunFinished(run.Status) {
			return false
		}
	}
	for _, e := range p.Entries {
		for _, part := range e.Parts {
			switch v := part.Data.(type) {
			case string:
				remaining -= len(v)
			default:
				return false
			}
			if remaining < 0 {
				return false
			}
		}
	}
	return true
}
