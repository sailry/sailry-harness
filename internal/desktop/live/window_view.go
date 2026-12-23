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
	ui.OnCleanup(func() {
		for _, state := range r.hosts {
			if state.metricsUI == c {
				state.stopMetrics()
			}
		}
	})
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

// TranscriptClock supplies stable origins to the mounted row. Ticking a
// label does not need a new session snapshot or a composer publication.
func (x *conversationActions) TranscriptClock(row int) (time.Time, time.Time) {
	p := x.r.conversationPresentations[x.cv]
	if p.offline || p.preview {
		return time.Time{}, time.Time{}
	}
	clock := p.clocks[row]
	return clock.started, clock.compacting
}

// TranscriptGeneration identifies immutable feed content in the ordinary
// conversation. A pending handoff can temporarily supply the new run's
// input. The row compares that input separately, so older rows still use
// the feed's generation and resource bindings during admission.
func (x *conversationActions) TranscriptGeneration() uint64 {
	p := x.r.conversationPresentations[x.cv]
	if x.mounted != nil || x.mountedDraft != nil || p.preview || p.offline {
		return 0
	}
	return p.generation
}

// The feed's page outlives individual draft publications. Only page changes
// can reorder the turns; image layout and link bindings may change separately.
func (x *conversationActions) transcriptFeed() *conversationFeed {
	if x.TranscriptGeneration() == 0 {
		return nil
	}
	id, err := protocol.ParseSessionID(x.cv.ID)
	if err != nil {
		return nil
	}
	return x.r.conversationFeeds[id]
}

func (x *conversationActions) TranscriptPageRevision() uint64 {
	if feed := x.transcriptFeed(); feed != nil {
		return feed.pageRevision
	}
	return 0
}

func (x *conversationActions) TranscriptResourceRevision() uint64 {
	feed := x.transcriptFeed()
	if feed == nil || feed.bound == nil {
		return 0
	}
	return x.feedResources(feed)
}

func (x *conversationActions) feedResources(feed *conversationFeed) uint64 {
	// A Node revision can be a read marker in another session. Only the
	// session worktree and paths used by these runs affect file embeds.
	catalog := x.r.controller.Revision()
	if feed.catalog != catalog || feed.roots == nil {
		current, ok := x.r.session(x.cv.ID)
		if feed.roots == nil {
			feed.roots = make(map[protocol.WorktreeID]string)
			for _, run := range feed.boundPage.Runs {
				feed.roots[run.Worktree] = ""
			}
		}
		changed := current.Worktree != feed.worktree || ok != feed.hasSession
		paths := make(map[protocol.WorktreeID]string, len(feed.roots))
		for _, tree := range x.r.snapshot().Worktrees {
			if _, used := feed.roots[tree.ID]; used {
				paths[tree.ID] = tree.Path
			}
		}
		for id, old := range feed.roots {
			changed = changed || old != paths[id]
			feed.roots[id] = paths[id]
		}
		feed.catalog, feed.worktree, feed.hasSession = catalog, current.Worktree, ok
		if changed {
			feed.resourceRevision++
		}
	}
	return feed.resourceRevision
}

// DockedTextGeneration also tracks the host catalog used for speaker avatars
// and inline links. Drafts and provisional projections have no stable feed.
func (x *conversationActions) DockedTextGeneration() (uint64, uint64) {
	p := x.r.conversationPresentations[x.cv]
	// A locally supplied input changes that row only. The feed still
	// owns the previous turns and their attachment and tool bindings.
	if x.mountedDraft != nil || p.preview || p.offline {
		return 0, 0
	}
	// A plugin panel renders the ordinary session in a separate transcript
	// slot without a windowDockedConversation. Retain rows only while that
	// panel still owns a published feed for the displayed session.
	if x.mounted == nil {
		if x.transcriptSlot == "" || x.transcriptSlot == x.cv.ID || x.draft != nil || !x.owned() {
			return 0, 0
		}
		if feed := x.transcriptFeed(); feed == nil || feed.bound == nil || feed.pageRevision == 0 {
			return 0, 0
		}
	}
	return p.generation, x.r.dockedCatalogRevision()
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
