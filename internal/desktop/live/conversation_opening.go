package live

import (
	"context"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func openingPending(state client.ConversationState) bool {
	return state.Loading && !state.Connected && !state.Removed && state.Err == nil
}

// An opening read may race the real snapshot. Never queue it on the transcript
// lane: a stalled transport must not delay the live publication or other tabs.
func (r *Runtime) readOpeningPreview(ctx context.Context, id protocol.SessionID) <-chan protocol.ConversationPage {
	result := make(chan protocol.ConversationPage, 1)
	r.observe(func() {
		read, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		page, err := r.controller.ReadOpeningPreview(read, id)
		if err == nil && read.Err() == nil {
			result <- page
		}
	})
	return result
}

func openingPresentation(id protocol.SessionID, state client.ConversationState, page protocol.ConversationPage, language string) *preparedConversation {
	// Only the rows are provisional. Keep the underlying controller and action
	// state empty and unsynchronized until the real snapshot is delivered.
	p := &preparedConversation{state: state, language: language, preview: true, view: viewmodel.Conversation{ID: id.String()}}
	state.Snapshot.Page = page
	state.Loading = false
	p.view.Turns, p.view.Session, _, _, _ = projectTranscript(state, language)
	return p
}

// Offline rows may outlive their connection but not their published page
// and attachment bindings. The Node snapshot owns the paths of older runs.
type offlineTranscript struct {
	catalog, page, resources, inventory uint64
	readonly                            bool
}

type transcriptPreview struct {
	offline    offlineTranscript
	generation uint64
	language   string
	worktree   protocol.WorktreeID
	root       string
	revision   uint64
}

// TranscriptPreviewRevision identifies a provisional display on this action
// owner. Neither an opening preview nor a disconnected page is a live feed.
func (x *conversationActions) TranscriptPreviewRevision() uint64 {
	if x.mounted != nil {
		return 0
	}
	return x.previewRevision()
}

func (x *conversationActions) previewRevision() uint64 {
	p := x.r.conversationPresentations[x.cv]
	if p.generation == 0 || x.mountedDraft != nil {
		return 0
	}
	if p.offline {
		// Ordinary sessions keep their delegation setting offline. Their
		// operation controls follow the connection independently.
		if p.preview || !x.cv.Offline || x.r.controller.Connected() || !x.owned() || x.draft != nil || x.resourceSource != nil {
			return 0
		}
	} else if !p.preview || !x.cv.Session.ReadOnly || !x.r.controller.Connected() {
		return 0
	}
	session, ok := x.r.session(x.cv.ID)
	if !ok {
		return 0
	}
	snapshot, catalog := x.r.snapshotAt()
	var offline offlineTranscript
	if p.offline {
		feed, copied := x.r.conversationFeeds[session.ID], x.r.conversationCache[session.ID]
		if feed == nil || feed.bound == nil || feed.bound != copied.controls || feed.boundPage.Session != session.ID ||
			feed.pageRevision == 0 || feed.resourceRevision == 0 || !copied.ok || copied.generation != p.generation ||
			copied.state.Removed || copied.state.Loading ||
			!canRetainOfflineTranscript(x.r.controller.Err()) || !canRetainOfflineTranscript(copied.state.Err) {
			return 0
		}
		offline = offlineTranscript{
			catalog: catalog, page: feed.pageRevision, resources: feed.resourceRevision,
			inventory: copied.state.InventoryVersion, readonly: x.cv.Session.ReadOnly,
		}
	}
	var root string
	for _, tree := range snapshot.Worktrees {
		if tree.ID == session.Worktree {
			root = tree.Path
			break
		}
	}
	if x.preview == nil {
		x.preview = &transcriptPreview{}
	}
	v := x.preview
	if v.offline != offline || v.generation != p.generation || v.language != p.language || v.worktree != session.Worktree || v.root != root {
		v.offline = offline
		v.generation, v.language = p.generation, p.language
		v.worktree, v.root = session.Worktree, root
		v.revision++
	}
	return v.revision
}

// A denial, removal or other permanent fault cannot vouch for old resources.
func canRetainOfflineTranscript(err error) bool {
	return err == nil || faultCode(err) == protocol.ErrorCodeUnavailable
}
