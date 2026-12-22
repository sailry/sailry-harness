package live

import (
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Only small, decoded posters from verified attachment downloads may
// outlive a tab switch. The window budget still includes their mip levels.
// Never keep the session, file registrations, player or original viewer.
const recentThumbnailLimit = 8

type recentThumbnail struct {
	key    string
	source attachmentDescriptor
	poster *attachmentThumbnail
}

func (r *Runtime) thumbnailTabOpen(id protocol.SessionID) bool {
	app := r.App
	if id == (protocol.SessionID{}) || app == nil || app.Data == nil || app.DemoOn() || r.controller == nil || !r.controller.Connected() {
		return false
	}
	key := id.String()
	cv := app.Data.FindOn(r.controller.Target().String(), key)
	return cv != nil && !cv.Offline && !r.sessionHidden(id) && app.HasConversationTab(key)
}

func (r *Runtime) thumbnailPageReady(id protocol.SessionID) bool {
	cached := r.conversationCache[id]
	s := cached.state
	return cached.ok && !cached.stale && s.Connected && !s.Loading && !s.Removed && s.Err == nil &&
		s.Snapshot.Page.Session == id && s.Snapshot.Node == r.controller.Target()
}

func (s *attachmentState) dropRecentThumbnail(index int) {
	s.releaseThumbnail(s.recent[index].poster)
	s.recent = slices.Delete(s.recent, index, index+1)
}

func (s *attachmentState) clearRecentThumbnails() {
	for i := len(s.recent) - 1; i >= 0; i-- {
		s.dropRecentThumbnail(i)
	}
}

func (r *Runtime) pruneRecentThumbnails() {
	s := r.attachments
	if len(s.recent) == 0 {
		return
	}
	if len(r.conversationSeen) == 0 || !r.controller.Connected() || r.App.DemoOn() {
		s.clearRecentThumbnails()
		return
	}
	// A gallery can leave several posters behind. Check each tab only
	// once and use the indexed snapshot instead of scanning the sidebar.
	checked := map[protocol.SessionID]bool{}
	for i := len(s.recent) - 1; i >= 0; i-- {
		id := s.recent[i].source.session
		keep, ok := checked[id]
		if !ok {
			_, listed := r.snapshotSession(id)
			keep = listed && !r.sessionHidden(id) && !r.conversationCache[id].state.Removed && r.App.HasConversationTab(id.String())
			checked[id] = keep
		}
		if !keep {
			s.dropRecentThumbnail(i)
		}
	}
}

func (r *Runtime) keepTabThumbnails(id protocol.SessionID, cache *attachmentImageState) {
	feed := r.conversationFeeds[id]
	if feed == nil || len(cache.images) == 0 || len(r.conversationSeen) == 0 || !r.thumbnailTabOpen(id) || !r.thumbnailPageReady(id) {
		return
	}
	s := r.attachments
	for key, poster := range cache.images {
		source := cache.sources[key]
		if source.session != id || source.attachment == nil || !source.sameImageSource(feed.sources[key]) ||
			source.remoteURL != "" || source.artifact != nil ||
			poster == nil || poster.bitmap == nil || poster.pixels <= 0 || poster.player != nil || poster.releaseGIF != nil || source.gifSource() ||
			poster.originalRevision == "" || poster.originalRevision != source.attachment.Spec.Revision {
			continue
		}
		if len(s.recent) == recentThumbnailLimit {
			s.dropRecentThumbnail(0)
		}
		delete(cache.images, key)
		s.recent = append(s.recent, recentThumbnail{key, source, poster})
	}
}

// A fresh page has to register the same complete source, including the
// tool entry, worktree and revision. Layout may use the dimensions early,
// but only an in-view tile takes ownership of the bitmap.
func (r *Runtime) restoreTabThumbnail(cache *attachmentImageState, key string, source attachmentDescriptor, request thumbnailRequest) *attachmentThumbnail {
	s := r.attachments
	for i, item := range s.recent {
		if item.key != key {
			continue
		}
		id := source.session
		feed := r.conversationFeeds[id]
		if feed == nil || !source.sameImageSource(feed.sources[key]) || !source.sameImageSource(item.source) ||
			!r.thumbnailTabOpen(id) || !r.thumbnailPageReady(id) {
			s.dropRecentThumbnail(i)
			return nil
		}
		w, h := item.poster.size()
		cache.sources[key] = source
		cache.facts[key] = attachmentImageFacts{w, h, item.poster.originalRevision}
		if request == thumbnailFacts {
			return nil
		}
		s.recent = slices.Delete(s.recent, i, i+1)
		cache.images[key] = item.poster
		return item.poster
	}
	return nil
}

// Reservations for visible tiles take precedence over all idle tabs,
// including tabs on a different Node sharing this window's pixel budget.
func (r *Runtime) reserveVisibleThumbnailSpace(pixels int) bool {
	over := r.retainedThumbnailPixels() + pixels - attachmentThumbnailBudget
	if over <= 0 {
		return true
	}
	evict := func(s *attachmentState) {
		for s != nil && len(s.recent) > 0 && over > 0 {
			over -= s.recent[0].poster.pixels
			s.dropRecentThumbnail(0)
		}
	}
	root := r.localRuntime()
	evict(root.attachments)
	for _, bound := range root.bindings {
		evict(bound.attachments)
	}
	return over <= 0
}
