package live

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A mount owns one latest publication, not a queue of snapshots. The worker
// never touches mounted rows; taking a prepared transcript transfers them to
// one presentation on the UI thread.
type conversationFeed struct {
	changed       chan struct{}
	taken         chan struct{}
	language      atomic.Pointer[string]
	latest        atomic.Pointer[preparedConversation]
	request       atomic.Uint64
	reveal        *conversationReveal // UI thread only
	sources       map[string]attachmentDescriptor
	waitingImages map[string]*pendingToolImage
	// The worker shares immutable page facts across draft deltas. The UI
	// owns all source registrations, including lazily resolved Markdown.
	bound                                   *conversationControlFacts
	boundPage                               protocol.ConversationPage
	pageRevision, resourceRevision, catalog uint64
	worktree                                protocol.WorktreeID
	roots                                   map[protocol.WorktreeID]string
	hasSession                              bool
}

type preparedConversation struct {
	state       client.ConversationState
	language    string
	view        viewmodel.Conversation
	clocks      transcriptClocks
	references  map[string][]conversation.Reference
	attachments []attachmentPart
	details     map[string]toolDetailSource
	controls    *conversationControlFacts
	blank       bool
	preview     bool
	request     uint64
}

func (r *Runtime) prepareConversation(id protocol.SessionID, state client.ConversationState, language string) *preparedConversation {
	return r.prepareConversationWith(id, state, language, nil)
}

func samePageMetadata(a, b protocol.ConversationPage) bool {
	if a.Revision != b.Revision || len(a.Queue.Items) != len(b.Queue.Items) || a.Queue.Revision != b.Queue.Revision || a.Queue.Paused != b.Queue.Paused {
		return false
	}
	if !sameTranscriptSources(a, b) {
		return false
	}
	// ConversationView detaches runs and queue items even for a draft delta.
	for i, item := range a.Queue.Items {
		if item.Turn != b.Queue.Items[i].Turn || !slices.Equal(item.Attachments, b.Queue.Items[i].Attachments) {
			return false
		}
	}
	for i := range a.Runs {
		run, next := &a.Runs[i], &b.Runs[i]
		if run.Status != next.Status || run.Sequence != next.Sequence || run.Notice != next.Notice || run.Kind != next.Kind || !sameAttachmentFact(run.Origin, next.Origin) ||
			run.Input != nil && ((run.Input.Message.Text == "") != (next.Input.Message.Text == "") || len(run.Input.Message.Attachments) != len(next.Input.Message.Attachments) || !reflect.DeepEqual(run.Input.Message.References, next.Input.Message.References)) {
			return false
		}
	}
	return true
}

func (r *Runtime) prepareConversationWith(id protocol.SessionID, state client.ConversationState, language string, cached *preparedConversation) *preparedConversation {
	p := &preparedConversation{state: state, language: language, view: viewmodel.Conversation{ID: id.String()}, blank: state.HasBlankHistoryTurn()}
	v := &p.view
	v.Turns, v.Session, v.Waiting, v.Queue, p.clocks = projectTranscript(state, language)
	// Pure streaming draft deltas leave Page.Entries and Page.Runs untouched;
	// reuse the previously scanned references, attachments, details and controls.
	if cached != nil && cached.language == language && samePageMetadata(state.Snapshot.Page, cached.state.Snapshot.Page) {
		p.references = cached.references
		p.attachments = cached.attachments
		p.details = cached.details
		p.controls = cached.controls
	} else {
		p.references = r.conversationReferences(v.ID, state.Snapshot.Page)
		p.attachments = attachmentParts(state.Snapshot.Page)
		p.details = toolDetailSources(state.Snapshot.Page)
		p.controls = controlFacts(state.Snapshot.Page)
	}
	r.enrichDetails(v, p.details, state.Connected, language)
	r.enrichQueue(v, state.Snapshot.Page.Queue)
	for i := range v.Turns {
		for j := range v.Turns[i].Reply.Blocks {
			b := &v.Turns[i].Reply.Blocks[j]
			if b.Kind == conversation.ErrorBlock {
				b.Label = i18n.In(language, b.Label)
			}
		}
	}
	return p
}

func (feed *conversationFeed) refresh() {
	select {
	case feed.changed <- struct{}{}:
	default:
	}
}

func (feed *conversationFeed) setLanguage(language string) {
	if current := feed.language.Load(); current == nil || *current != language {
		feed.language.Store(&language)
		feed.refresh()
	}
}

func (r *Runtime) startConversationFeed(id protocol.SessionID, language string) {
	if r.conversationFeeds == nil {
		r.conversationFeeds = map[protocol.SessionID]*conversationFeed{}
	}
	if r.conversationCache == nil {
		r.conversationCache = map[protocol.SessionID]conversationCopy{}
	}
	root := r.localRuntime()
	if root.conversationLane == nil {
		// A busy transcript must not monopolize projection while a second
		// pane opens. Keep concurrency bounded across the whole window.
		root.conversationLane = make(chan struct{}, 2)
	}
	lane := root.conversationLane
	watch := r.controller.WatchRecentConversation
	restore := r.App.Messages.HasTranscriptAnchor(id.String())
	if restore {
		watch = r.controller.WatchConversation
	}
	ctx, cancel := context.WithCancel(r.ctx)
	feed := &conversationFeed{changed: make(chan struct{}, 1), taken: make(chan struct{}, 1)}
	if language != "" {
		feed.setLanguage(language)
	}
	feed.refresh()
	r.conversationFeeds[id] = feed
	r.conversationCache[id] = conversationCopy{ok: true, state: client.ConversationState{Loading: true}}
	r.conversationWatches[id] = func() {
		cancel()
		if feed.reveal != nil {
			feed.reveal.finish(nil, client.ConversationState{})
		}
		r.App.Messages.SetReferences(id.String(), nil)
		r.dismissPublicationRetry(id)
		r.replaceTranscriptAttachmentSources(id)
		r.pruneAttachmentPublications(id, nil)
		r.pruneConversationCards(id, nil)
		delete(r.conversationFeeds, id)
		delete(r.conversationCache, id)
	}
	started := time.Now()
	r.observe(func() {
		// Watch and release can contend with the Client reducer during paging;
		// neither belongs on the frame that selects or leaves a conversation.
		if ctx.Err() != nil {
			return
		}
		release, err := watch(ctx, id, feed.refresh)
		if err != nil {
			if ctx.Err() == nil {
				feed.latest.Store(r.prepareConversation(id, client.ConversationState{Err: err}, language))
				root.wakeFeed(id)
			}
			return
		}
		defer release()
		var timer *time.Timer
		var delayed <-chan time.Time
		var preview <-chan protocol.ConversationPage
		previewCtx, stopPreview := context.WithCancel(ctx)
		defer stopPreview()
		if !restore {
			// Fast subscriptions need no extra read. On a slow one request text
			// as the transcript's switch grace expires, not after another pause.
			timer = time.NewTimer(100 * time.Millisecond)
			defer timer.Stop()
			delayed = timer.C
		}
		var previewReady time.Duration
		var previous client.ConversationState
		var previousLocale *string
		var previousRequest uint64
		var previousPrepared *preparedConversation
		initial := !restore
		for ctx.Err() == nil {
			var page protocol.ConversationPage
			select {
			case <-ctx.Done():
				return
			case <-delayed:
				delayed = nil
				if current, ok := r.controller.ConversationView(id, previous); ok && openingPending(current) && r.controller.Connected() && previewCtx.Err() == nil {
					preview = r.readOpeningPreview(previewCtx, id)
				}
				continue
			case page = <-preview:
				preview = nil
			case <-feed.changed:
			}
			select {
			case <-ctx.Done():
				return
			case lane <- struct{}{}:
			}
			if ctx.Err() != nil {
				<-lane
				return
			}
			request, locale := feed.request.Load(), feed.language.Load()
			state, ok := r.controller.ConversationView(id, previous)
			if !ok || ctx.Err() != nil {
				<-lane
				return
			}
			// The mounted cache already represents the initial loading state.
			// Publishing it again would gate the first real page on another UI frame.
			if previousPrepared == nil && openingPending(state) {
				if page.Session == id && len(page.Entries) > 0 && locale != nil && r.controller.Connected() {
					p := openingPresentation(id, state, page, *locale)
					if len(p.view.Turns) > 0 && ctx.Err() == nil {
						previewReady = time.Since(started)
						p.request = request
						feed.latest.Store(p)
						root.wakeFeed(id)
					}
				}
				<-lane
				continue
			}
			if previewCtx.Err() == nil {
				stopPreview()
				delayed, preview = nil, nil
			}
			var received time.Duration
			prime := false
			if initial && locale != nil && state.Connected && !state.Loading {
				initial = false
				received = time.Since(started)
				prime = needsOpeningHistory(state)
			}
			same := sameTranscriptSource(state, previous) && locale == previousLocale && request == previousRequest
			p := &preparedConversation{state: state}
			if !same && locale != nil {
				p = r.prepareConversationWith(id, state, *locale, previousPrepared)
				previousPrepared = p
			}
			p.request = request
			<-lane
			if ctx.Err() != nil {
				return
			}
			previous, previousLocale, previousRequest = state, locale, request
			// Reserve the marker read in the first publication, even if the UI
			// draws twice before the Client reports the pending request.
			if prime {
				p.state.LoadingOlder = true
			}
			feed.latest.Store(p)
			root.wakeFeed(id)
			if received > 0 {
				if elapsed := time.Since(started); elapsed >= time.Second {
					logging.Emit(slog.LevelInfo, slog.String("area", "desktop"), slog.String("operation", "conversation_open"),
						slog.Int64("duration_us", elapsed.Microseconds()), slog.String("detail", fmt.Sprintf("ready_ms=%d prepare_ms=%d preview_ms=%d",
							received.Milliseconds(), (elapsed-received).Milliseconds(), previewReady.Milliseconds())))
				}
			}
			if prime {
				r.async(func() {
					_ = r.controller.PrimeConversationTurn(ctx, state)
					feed.refresh() // Also clear the reservation if the cursor was stale.
				})
			}
			// While the UI has not taken this result, a burst of Client frames
			// costs one dirty bit, not another full projection per notification.
			select {
			case <-ctx.Done():
				return
			case <-feed.taken:
			}
		}
	})
}

// Only prefetch when the newest page consists of one incomplete logical
// turn. A normal page, a saved reading position and subsequent updates keep
// their existing paging policy. Joined guidance does not add a visible row.
func needsOpeningHistory(state client.ConversationState) bool {
	if state.LoadingOlder || state.OlderErr != nil || len(state.Snapshot.Missing) == 0 {
		return false
	}
	var owner protocol.TurnID
	for _, run := range state.Snapshot.Page.Runs {
		if run.Joined != nil {
			continue
		}
		if owner != (protocol.TurnID{}) {
			return false
		}
		owner = run.Turn
	}
	if owner == (protocol.TurnID{}) {
		return false
	}
	for _, run := range state.Snapshot.Page.Runs {
		if run.Joined != nil && *run.Joined != owner {
			return false
		}
	}
	return true
}

func sameTranscriptSource(a, b client.ConversationState) bool {
	return a.SameViewTranscript(b) && a.Connected == b.Connected && a.Loading == b.Loading && a.Removed == b.Removed && a.Err == nil && b.Err == nil
}

func (r *Runtime) takeConversationFeed(id protocol.SessionID, feed *conversationFeed) {
	p := feed.latest.Swap(nil)
	if p == nil {
		return
	}
	if p.preview && !r.controller.Connected() {
		return
	}
	if !p.preview {
		select {
		case feed.taken <- struct{}{}:
		default:
		}
	}
	copied := r.conversationCache[id]
	state, previous := p.state, copied.state
	if !state.SameViewSnapshot(previous) {
		copied.composer = nil
	}
	if p.preview || !sameTranscriptSource(state, previous) {
		r.conversationVersion++
		copied.generation = r.conversationVersion
		copied.prepared, copied.controls = nil, nil
	}
	copied.state, copied.ok = state, true
	if p.view.ID != "" {
		copied.prepared, copied.controls = p, p.controls
	}
	copied.request = p.request
	r.conversationCache[id] = copied
}
