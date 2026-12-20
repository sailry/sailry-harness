package live

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The mounted context, not the OS window, owns the worker handoff. In
// particular a locale remount can replace the context before a post lands.
func (r *Runtime) mountWindow(c *ui.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	ui.OnCleanup(r.delivery.bind(c.Post, func(feeds map[string]struct{}) {
		if feeds == nil {
			r.App.Notify()
			return
		}
		for key := range feeds {
			id, err := protocol.ParseSessionID(key)
			if err != nil {
				continue
			}
			r.takeSessionUpdate(id)
			for _, peer := range r.bindings {
				peer.takeSessionUpdate(id)
			}
		}
	}))
}

func (r *Runtime) takeSessionUpdate(id protocol.SessionID) {
	feed := r.conversationFeeds[id]
	ready := feed != nil && feed.latest.Load() != nil
	if ready {
		r.takeConversationFeed(id, feed)
	}
	r.mu.Lock()
	_, stale := r.conversationChanges[id]
	delete(r.conversationChanges, id)
	r.mu.Unlock()
	if cached, ok := r.conversationCache[id]; stale && ok {
		cached.stale = true
		r.conversationCache[id] = cached
	}
	if ready || stale {
		r.App.NotifySessionOn(r.controller.Target().String(), id.String())
	}
}

func (r *Runtime) trackSession(id string, cv *viewmodel.Conversation) {
	if r.App == nil || r.controller == nil {
		return
	}
	r.App.TrackSession(r.controller.Target().String(), id, cv)
}

// Reconcile after reactive branches settle: retiring a split or a dock must
// not drop a feed still held by another pane, or one on a different Node.
func (r *Runtime) collectMountedSessions() {
	if r.App == nil {
		return
	}
	reset := func(owner *Runtime) {
		clear(owner.conversationSeen)
		for cv, p := range owner.conversationPresentations {
			p.mounted = false
			owner.conversationPresentations[cv] = p
		}
	}
	if !r.App.WindowMounted() {
		return
	}
	reset(r)
	for _, peer := range r.bindings {
		reset(peer)
	}
	clear(r.draftsShown)
	r.App.VisitSessions(func(node, key string, cv *viewmodel.Conversation) {
		owner := r.runtimeFor(node)
		if owner == nil {
			return
		}
		if id, err := protocol.ParseSessionID(key); err == nil {
			owner.conversationSeen[id] = true
		} else if cv != nil && unsentDraft(cv) {
			r.draftsShown[key] = true
		}
		if cv == nil {
			return
		}
		if p, ok := owner.conversationPresentations[cv]; ok {
			p.mounted = true
			owner.conversationPresentations[cv] = p
		}
		if catalog := owner.composerCatalogs[key]; catalog != nil {
			catalog.seen = true
		}
	})
}

func (r *Runtime) wakeAfter(c *ui.Context, delay time.Duration) {
	if app := r.localRuntime().App; app != nil {
		app.WakeAfter(c, delay)
	}
}

func (r *Runtime) requestUpdate(c *ui.Context) { r.localRuntime().wake() }

func (r *Runtime) wakeSessionAfter(c *ui.Context, id string, delay time.Duration) {
	r.localRuntime().App.WakeSessionAfter(c, id, delay)
}

// TranscriptGeneration identifies immutable feed content in the ordinary
// conversation. Local controls and presentation still vary within a generation.
func (x *conversationActions) TranscriptGeneration() uint64 {
	p := x.r.conversationPresentations[x.cv]
	if x.mounted != nil || x.mountedDraft != nil || p.preview || p.offline || p.overlay != nil {
		return 0
	}
	return p.generation
}

// DockedTextGeneration also tracks the host catalog used for speaker avatars
// and inline links. Drafts and provisional projections have no stable feed.
func (x *conversationActions) DockedTextGeneration() (uint64, uint64) {
	p := x.r.conversationPresentations[x.cv]
	if x.mounted == nil || x.mountedDraft != nil || p.preview || p.offline || p.overlay != nil {
		return 0, 0
	}
	return p.generation, x.r.controller.Revision()
}

// RebindConversation updates the editor's action target after a Node snapshot.
// Never redirect a pending operation to a different conversation.
func (x *conversationActions) RebindConversation(value shell.ConversationActions) bool {
	next, ok := value.(*conversationActions)
	if !ok || next == x || x.cv.ID != next.cv.ID || next.comp != x.comp {
		return false
	}
	sameRuntime := x.r == next.r
	x.r, x.cv, x.c = next.r, next.cv, next.c
	x.resourceSource = next.resourceSource
	x.canSend, x.hideModeControls = next.canSend, next.hideModeControls
	return sameRuntime
}
