package conversation

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TranscriptPosition accepts explicit jumps before the slot is mounted. Once
// mounted, the native list owns the viewport and all scrolling state.
type TranscriptPosition struct {
	list    *ui.ListElement[string, string]
	Key     func(int) any
	pending bool
	row     int
	align   st.Alignment
}

func (p *TranscriptPosition) Visible() (int, int) {
	if p.list == nil {
		return 0, -1
	}
	first, end := p.list.Visible()
	return first, end - 1
}
func (p *TranscriptPosition) AtEnd() bool { return p.list != nil && p.list.AtEnd() }
func (p *TranscriptPosition) ScrollTo(i int, align st.Alignment) {
	if p.list == nil {
		p.pending, p.row, p.align = true, i, align
		return
	}
	p.list.ScrollTo(i, align)
}
func (p *TranscriptPosition) ScrollToEnd() {
	p.pending = false
	if p.list != nil {
		p.list.ScrollToEnd()
	}
}

type sessionMount struct {
	stream       *mountedStream
	invalidation uint64
	transcriptFrame
	slot           string
	revision       *ui.Signal[uint64]
	searchRevision *ui.Signal[uint64]
	rail           *ui.Signal[*transcriptList]
	disclosures    map[string]*rowDisclosure
}

// A mounted streaming cell is independent of the row owner. In particular,
// replacing an immutable projection or mutating the source block in place
// must not discard selection, open tools or the Markdown parser on append.
type mountedStream struct {
	bound        bool
	page         streamPage
	position     rowPosition
	shape        streamShape
	text         *ui.Signal[string]
	elapsed      *ui.Signal[string]
	phaseElapsed *ui.Signal[time.Duration]
	input        projectedAttachments
	prefix       []Block
	tools        *liveToolRun
	guidance     guidanceSnapshot
	citations    []Citation
}

// The list and older marker follow page changes independently of the
// Markdown, tools and attachments in a mounted stream.
type streamPage struct {
	first           string
	row, older      int
	loading, failed bool
}

func (m *sessionMount) streamPage() streamPage {
	p := streamPage{row: len(m.turns) - 1, first: m.turns[0].ID}
	if s := m.session; s != nil {
		p.older, p.loading, p.failed = s.Older, s.LoadingOlder, s.OlderFailed
	}
	return p
}

// Keep the shape by value: the host may reuse the very same pointers and
// backing arrays for a new projection. A simultaneous status, timer or
// paging change must not disappear behind a text-only update.
type streamShape struct {
	hideMenus, hideChanges, workClosed bool
	id, user, source, speaker, role    string
	blocks, waiting                    int
	phase                              Phase
	status                             RunStatus
	sent                               time.Time
	resource, generation               uint64
	catalog, invalidation              uint64
	docked                             dockedIdentity
	speakers                           SpeakerMode
	compact, notice                    bool
	anchor                             string
	controls                           Controls
	connection                         Connection
	loading, readonly, login           bool
}

func (m *sessionMount) streamTail() (streamShape, string) {
	if len(m.turns) == 0 {
		return streamShape{}, ""
	}
	t := &m.turns[len(m.turns)-1]
	r := &t.Reply
	if !r.Status.Active() || len(r.Citations) > maxProjectedItems || len(t.Segments) > maxProjectedItems || t.Editing != nil || t.InputOnly || t.Arriving || t.Marker != nil || t.Compaction != nil || t.ExternalSender != nil || t.Origin != nil || t.Delivery != NoDelivery {
		return streamShape{}, ""
	}
	var b Block
	prefix := r.Blocks
	if n := len(prefix); n != 0 && prefix[n-1].Kind == TextBlock && prefix[n-1].Text != "" {
		b, prefix = cited(prefix, r.Citations)[n-1], prefix[:n-1]
	}
	open, chosen := m.state.work["work-"+t.ID]
	shape := streamShape{id: t.ID, user: t.User, sent: t.Sent, controls: t.Controls,
		source: b.SourceTurn, speaker: b.Label, role: b.SpeakerRole, blocks: len(r.Blocks), waiting: r.Waiting,
		phase: r.Phase, status: r.Status,
		login: r.LoginRecovery, notice: r.Notice, workClosed: chosen && !open,
		compact: m.state.CompactDisplay, anchor: m.state.anchorsMD[m.id]}
	s := m.session
	if len(t.Images)+len(t.Files) > maxProjectedItems || len(m.state.turnReferences(m.id, s, t.ID)) != 0 {
		return streamShape{}, ""
	}
	if _, ok := m.actions.(dockedFeed); ok && m.slot != m.id {
		p := m.dockedProjection(t)
		if p.generation == 0 || p.resource == 0 && (b.Text == "" || !m.dockedInlineText(b.Text)) ||
			p.resource != 0 && m.dockedFence(b.Text, prefix) {
			return streamShape{}, ""
		}
		shape.generation, shape.catalog, shape.resource = p.generation, p.catalog, p.resource
		shape.docked = p.identity
		shape.speakers, shape.invalidation = s.speakerMode(), m.invalidation
	} else {
		if host, ok := m.actions.(transcriptResources); ok && (len(prefix)+len(t.Images)+len(t.Files) != 0 || strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://")) {
			shape.resource = host.TranscriptResourceRevision()
		}
		if feed, ok := m.actions.(interface{ TranscriptGeneration() uint64 }); ok {
			shape.generation = feed.TranscriptGeneration()
		}
		// Without a feed, only retain a bound text stream across appends.
		if b.Text == "" && shape.generation == 0 {
			return streamShape{}, ""
		}
		if s != nil && (s.Diagnostic != nil && shape.generation == 0 || s.RenderTurnResult != nil && shape.generation != 0 || s.ReplyFooter != nil || s.DefaultSpeakerAvatar != nil || s.DefaultSpeaker != "" || s.Speakers != SpeakersOff) {
			return streamShape{}, ""
		}
	}
	if s != nil {
		shape.hideMenus, shape.hideChanges = s.HideTurnMenus, s.HideTurnChanges
		shape.loading = s.Loading
		// Legacy text-only appends bypass the session revision entirely.
		if shape.generation == 0 {
			shape.connection, shape.readonly = s.Connection, s.ReadOnly
		}
	}
	return shape, b.Text
}

func (m *sessionMount) appendText() bool {
	v := m.stream
	last := len(m.turns) - 1
	if v == nil || last < 0 || m.turns[last].ID != v.shape.id {
		return false
	}
	shape, next := m.streamTail()
	previous := v.text.Peek()
	if shape.id == "" || !strings.HasPrefix(next, previous) || !v.input.matches(m.turns[last].Images, m.turns[last].Files) {
		return false
	}
	appendOnly := len(next) > len(previous) && previous != "" && v.bound
	if !appendOnly && (shape.generation == 0 || next != previous || !v.bound && next != "") {
		return false
	}
	if (shape.generation == 0) != (v.shape.generation == 0) {
		return false
	}
	prior := v.shape
	prior.generation = shape.generation
	// The first inline link can appear mid-append. The existing text has
	// no resource bindings to invalidate; Markdown resolves the new suffix.
	if prior.resource == 0 && appendOnly && v.shape.blocks == 1 && len(v.input.images)+len(v.input.files) == 0 && !strings.ContainsAny(previous, "[<") && !strings.Contains(previous, "://") {
		prior.resource = shape.resource
	}
	turn := &m.turns[last]
	if !slices.Equal(v.citations, turn.Reply.Citations) || !v.guidance.matches(m, turn) {
		return false
	}
	if v.tools != nil {
		if !v.refreshTools(prior, shape, turn.Reply.Blocks) {
			return false
		}
	} else if prior != shape || !v.matchesPrefix(turn.Reply.Blocks) {
		return false
	}
	v.shape = shape
	r := &turn.Reply
	v.elapsed.Set(displayElapsed(r.Elapsed))
	v.phaseElapsed.Set(r.PhaseElapsed.Truncate(time.Second))
	v.text.Set(next)
	return true
}

func (m *sessionMount) notify() {
	if l := m.state.lists[m.slot]; l != nil && l.mount == m {
		l.holdSelection()
	}
	if !m.appendText() {
		m.stream = nil
	} else {
		page := m.streamPage()
		if m.stream.shape.generation == 0 && m.stream.page == page {
			// Only a text-only append may bypass list reconciliation.
			return
		}
		m.stream.page = page
	}
	// A feed delivery may also update an earlier message. Only the matching
	// tail keeps its row key; other visible rows compare their own snapshots.
	m.revision.Set(m.revision.Peek() + 1)
}

// NotifySession re-reads an in-place update on the UI thread. Only slots
// displaying this canonical session receive the notification.
func (s *State) NotifySession(id string) {
	for m := range s.mounts {
		if m.id == id {
			m.invalidation++
			m.notify()
		}
	}
}

// UpdateSession replaces only the ordinary View or Docked projection.
func (s *State) UpdateSession(id string, turns []Turn, sess *Session, actions Actions) {
	s.UpdateSlot(id, id, turns, sess, actions)
}

// UpdateSlot replaces the projection of one DockedSlot on the UI thread.
// As in DockedSlot, an empty slot means id. Ignore late updates after the
// slot closed or switched to another session, including while loading.
func (s *State) UpdateSlot(slot, id string, turns []Turn, sess *Session, actions Actions) {
	if slot == "" {
		slot = id
	}
	for m := range s.mounts {
		if m.slot != slot || m.id != id {
			continue
		}
		// A text-only append cannot rebind previously mounted callbacks.
		retargeted := !reflect.ValueOf(actions).Comparable() || m.actions != actions
		if retargeted || m.session != sess && (m.stream == nil || m.stream.shape.generation == 0) {
			m.stream = nil
		}
		if retargeted {
			m.invalidation++
		}
		m.turns, m.session, m.actions = turns, sess, actions
		if l := s.lists[slot]; l != nil && l.mount == m {
			l.frame = m.transcriptFrame
		}
		m.notify()
	}
}

type transcriptList struct {
	slotKey                                                    string
	layout                                                     TranscriptPosition
	scroll                                                     *ui.ScrollState
	scrollY                                                    *ui.Memo[float32]
	selection                                                  *selectionAt
	olderMarker                                                ui.Element
	olderTurn                                                  string
	olderVisible, olderRetry, filling, openingRead, wasLoading bool
	nav                                                        *navigation
	frame                                                      transcriptFrame
	mount                                                      *sessionMount
	painted                                                    transcriptAnchor
	restoreRow                                                 int
	restoreInset                                               float32
	latest                                                     context.CancelFunc
	jumping                                                    bool
}

type transcriptAnchor struct {
	turn  string
	row   int // hint only; the turn ID survives changes to the loaded range
	inset float32
	order uint64
}

const transcriptBookmarks = 64

type transcriptFrame struct {
	state   *State
	c       *ui.Context
	id      string
	turns   []Turn
	session *Session
	actions Actions

	aside float32
}

// List returns a mounted layout, or prepares one for an explicit scroll
// request before the conversation is shown.
func (s *State) List(id string) *TranscriptPosition {
	l := s.listOf(id)
	l.cancelLatest()
	delete(s.anchors, id)
	l.restoreInset = 0
	return &l.layout
}

// HasTranscriptAnchor reports whether conversation id has a reading position
// saved when its transcript was last unmounted away from its end, which its
// next mount restores.
func (s *State) HasTranscriptAnchor(id string) bool {
	_, ok := s.anchors[id]
	return ok
}

func (s *State) listOf(slot string) *transcriptList {
	if l := s.lists[slot]; l != nil {
		return l
	}
	l := &transcriptList{slotKey: slot, scroll: ui.NewScrollState()}
	l.layout.Key = l.key
	s.lists[slot] = l
	return l
}

// FinishFrame clears an unconsumed navigation target. List lifetime is
// governed by the native owner, not by the number of window frames.
func (s *State) FinishFrame() { s.navigated = nil }

func (s *State) bindTranscript(m *sessionMount) *transcriptList {
	// A replacement branch may mount before its predecessor is disposed.
	if prior := s.lists[m.slot]; prior != nil && prior.mount != nil {
		s.releaseTranscript(prior, true)
	}
	l := s.listOf(m.slot)
	l.frame, l.mount = m.transcriptFrame, m
	if m.slot == m.id {
		s.restoreTranscript(l)
	}
	ui.OnCleanup(func() {
		stillMounted := false
		for _, other := range s.lists {
			if other != l && other.frame.id == m.id {
				stillMounted = true
				break
			}
		}
		if s.lists[m.slot] == l {
			s.releaseTranscript(l, stillMounted)
		}
		l.layout, l.frame, l.mount, l.olderMarker, l.scroll = TranscriptPosition{}, transcriptFrame{}, nil, ui.Element{}, nil
		if l.nav != nil {
			l.nav.c, l.nav.transcript = nil, nil
		}
		if m.rail.Peek() == l {
			m.rail.Set(nil)
		}
	})
	return l
}

func (s *State) releaseTranscript(l *transcriptList, sessionStillMounted bool) {
	l.cancelLatest()
	id := l.frame.id
	slot := l.slotKey
	if slot == "" {
		slot = id
	}
	if slot == id {
		first, last := l.layout.Visible()
		// Save a one-time bookmark; the replacement list must not follow the
		// scroll position of the list being released.
		if !ui.Untrack(l.layout.AtEnd) && first >= 0 && first <= last && first < len(l.frame.turns) {
			delete(s.anchors, id)
			turn := l.frame.turns[first].ID
			place := transcriptAnchor{turn: turn, row: first}
			if l.painted.turn == turn {
				place.inset = l.painted.inset
			}
			s.rememberTranscript(id, place)
		} else if sess := l.frame.session; sess == nil || sess.OlderFailed || sess.Older == 0 && !sess.Loading && !sess.LoadingOlder {
			// If the loaded range can still grow to reach a pending bookmark,
			// keep it when leaving the transcript during history recovery.
			delete(s.anchors, id)
		}
	}
	delete(s.lists, slot)

	delete(s.area, slot)
	delete(s.built, slot)
	delete(s.views, slot)
	if sessionStillMounted {
		return
	}
	delete(s.anchorsMD, id)
	delete(s.toolCards, id)
	s.CloseSearchIn(id)
	delete(s.finds, id)
	if s.resultOf == id {
		s.result, s.resultOf, s.resultMD = nil, "", nil
	}
}

func (l *transcriptList) cancelLatest() {
	if l.latest != nil {
		l.latest()
		l.latest = nil
	}
	l.jumping = false
}

func (l *transcriptList) jumpToLatest() {
	s, id := l.frame.state, l.frame.id
	if s == nil {
		return
	}
	l.cancelLatest()
	if l.slotKey == "" || l.slotKey == id {
		delete(s.anchors, id)
		l.restoreInset = 0
	}
	l.layout.ScrollToEnd()
	l.jumping = true
	if f := s.finds[id]; f != nil && f.reveal != nil {
		f.reveal()
		f.reveal = nil
		if f.selected >= 0 && f.selected < len(f.matches) {
			f.matches[f.selected].Turn = -1
		}
	}
}

func (l *transcriptList) handleInput(ev ui.ScrollEvent) bool {
	if ev.DY < 0 && !ev.Momentum && ev.Mods&(ui.Ctrl|ui.Shift) == 0 {
		l.cancelLatest()
		if sess := l.frame.session; l.olderVisible && sess != nil && sess.OlderFailed && !sess.LoadingOlder {
			l.olderRetry = true
			l.wasLoading = false
			l.checkOlder()
		}
	}
	return false
}

func (s *State) rememberTranscript(id string, place transcriptAnchor) {
	if s.anchors == nil {
		s.anchors = make(map[string]transcriptAnchor)
	}
	if len(s.anchors) >= transcriptBookmarks {
		var oldest string
		var order uint64
		for session, anchor := range s.anchors {
			if order == 0 || anchor.order < order {
				oldest, order = session, anchor.order
			}
		}
		delete(s.anchors, oldest)
	}
	s.anchorOrder++
	place.order = s.anchorOrder
	s.anchors[id] = place
}

func (s *State) restoreTranscript(l *transcriptList) {
	f := &l.frame
	place, ok := s.anchors[f.id]
	if !ok {
		return
	}
	// A new reading position or a failed history load ends a restore attempt.
	if s.built[f.id] && !l.layout.AtEnd() || f.session != nil && f.session.OlderFailed {
		delete(s.anchors, f.id)
		return
	}
	if len(f.turns) == 0 {
		return
	}
	row := place.row
	if row < 0 || row >= len(f.turns) || f.turns[row].ID != place.turn {
		// A different page may be loaded when the session reopens.
		row = 0
		for row < len(f.turns) && f.turns[row].ID != place.turn {
			row++
		}
	}
	if row < len(f.turns) {
		l.layout.ScrollTo(row, st.Start)
		l.restoreRow, l.restoreInset = row, place.inset
		delete(s.anchors, f.id)
		return
	}
	// A reopening can render its newest page while Client restores older turns.
	if f.session == nil || f.session.Older == 0 {
		delete(s.anchors, f.id)
	}
}

func (l *transcriptList) paintRow(turn string, rect ui.Rect) {
	if l.layout.list == nil {
		return
	}
	inset := l.layout.list.Bounds().Y - rect.Y
	if inset >= -0.5 && inset < rect.H {
		l.painted = transcriptAnchor{turn: turn, inset: max(0, inset)}
	}
}

func (l *transcriptList) key(i int) any {
	if i >= 0 && i < len(l.frame.turns) {
		return l.frame.turns[i].ID
	}
	return i
}

// Keep parsing, streaming and open detail state only for the lifetime of
// this slot's keyed virtual row.
type turnCache struct {
	index        func() int
	local        *ui.Signal[uint64]
	marks        func() searchMarks
	query        func() string
	delivery     func() Delivery
	id           string
	last         func() bool
	controls     func() Controls
	changes      func() *Changes
	mount        *sessionMount
	binding      *replyBinding
	pagedAnswer  func() int
	boundWork    bool
	published    *ui.Memo[bool]
	embedVersion *ui.Memo[uint64]
	directImages bool
	details      map[string]*toolRead
	stream       *mountedStream
	elapsed      func() string
	phaseElapsed func() time.Duration
	children     childPositions
	parts        map[string]*replyPartitionCache
	previews     map[string]*streamPreview
	entered      map[string]BlockKind
	arrived      bool
}

// Preserve the distinction between a hidden clock and a visible 0s.
func displayElapsed(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return Elapsed(d)
}

// The keyed virtual row, not a run of Dynamic, owns entry animations.
func (c *turnCache) enterBlock(key string, kind BlockKind) bool {
	if c.entered == nil {
		c.entered = make(map[string]BlockKind)
	}
	previous, shown := c.entered[key]
	c.entered[key] = kind
	return !shown || previous != kind
}

// A disclosure can belong to a guidance segment rather than the turn ID.
// Register its exact key for the lifetime of the control in each slot.
type rowDisclosure struct {
	revision *ui.Signal[uint64]
}

func (cache *turnCache) bindDisclosure(key string) {
	if cache == nil || cache.mount == nil || cache.local == nil {
		return
	}
	cache.registerDisclosure(key, cache.local)
}

// A bound work section owns its disclosure. A click must not invalidate
// the surrounding input, Markdown answer or selection.
func (cache *turnCache) workOpen(key string, defaultOpen bool) func() bool {
	revision := ui.NewSignal(uint64(0))
	cache.registerDisclosure(key, revision)
	return ui.NewMemo(func() bool {
		revision.Get()
		if open, chosen := cache.mount.state.work[key]; chosen {
			return open
		}
		return defaultOpen
	}).Get
}

func (cache *turnCache) registerDisclosure(key string, revision *ui.Signal[uint64]) {
	m := cache.mount
	if m.disclosures == nil {
		m.disclosures = make(map[string]*rowDisclosure)
	}
	d := &rowDisclosure{revision}
	m.disclosures[key] = d
	ui.OnCleanup(func() {
		if m.disclosures[key] == d {
			delete(m.disclosures, key)
		}
	})
}

func (s *State) notifyDisclosure(session, key string) {
	for m := range s.mounts {
		if d := m.disclosures[key]; m.id == session && d != nil {
			d.revision.Set(d.revision.Peek() + 1)
		}
	}
}

type rowPosition struct {
	local    uint64
	revision uint64
	index    int
	text     *textProjection
	bound    bool
}

type rowSnapshot struct {
	text      *textProjection
	published *publishedRow
}

func (r *rowSnapshot) position(m *sessionMount, id string, i int, revision uint64) rowPosition {
	var next *publishedRow
	// A history row can contain a custom fence or expanded work. Its full
	// snapshot already describes the visible payload. Check it before
	// asking the Markdown parser whether the simpler text path applies.
	if r.published != nil && r.published.history {
		next = m.publishedSnapshot(i, revision, r.published)
		if next == r.published {
			return rowPosition{revision: next.revision}
		}
	}
	r.text = m.completedText(i, r.text)
	if r.text != nil {
		r.published = nil
		return rowPosition{text: r.text}
	}
	if v := m.stream; v != nil && v.page.row == i && v.shape.id == id {
		r.published = nil
		return v.position
	}
	if next == nil {
		next = m.publishedSnapshot(i, revision, r.published)
	}
	r.published = next
	if next != nil {
		revision = next.revision
		// The block, clock, delivery and position bindings follow the
		// keyed row's live index. Paging must not replace input tiles
		// or a compaction disclosure solely because their index moved.
		if next.history || next.bound || next.outgoing || next.staticInput || next.directInput || next.compaction != nil {
			return rowPosition{revision: revision, bound: next.bound}
		}
	}
	return rowPosition{revision: revision, index: i}
}

func (l *transcriptList) view() ui.Element {
	m := l.mount
	// Draft deltas leave the page order intact. Keep the list independent
	// of row updates, including edits to other visible turns in the same frame.
	type order struct {
		page, fallback uint64
		count          int
		actions        Actions
	}
	orderKey := ui.NewMemo(func() order {
		rev := m.revision.Get()
		if host, ok := m.actions.(interface{ TranscriptPageRevision() uint64 }); ok && reflect.ValueOf(host).Comparable() {
			if page := host.TranscriptPageRevision(); page != 0 {
				return order{page: page, count: len(m.turns), actions: m.actions}
			}
		}
		return order{fallback: rev}
	})
	// A host without page revisions may notify on each clock tick too.
	// Compare the IDs before waking the list: even a keyed reconciliation
	// invalidates the list layer while a selection or menu is active.
	keys := ui.NewMemoFunc(func() []string {
		orderKey.Get()
		l.frame = m.transcriptFrame
		ids := make([]string, len(m.turns))
		for i := range m.turns {
			ids[i] = m.turns[i].ID
		}
		return ids
	}, slices.Equal)
	list := ui.List(keys.Get, func(id string) string { return id }, func(id string, row ui.ListRow) {
		cache := turnCache{mount: m, local: ui.NewSignal(uint64(0)), parts: make(map[string]*replyPartitionCache), previews: make(map[string]*streamPreview)}
		var snapshot rowSnapshot
		index := ui.NewMemo(func() int {
			m.revision.Get()
			i := row.Index()
			// The projection can be newer than ListRow.Index while a page
			// is prepended. Avoid mounting a transient empty row and tearing
			// down open details before the list publishes the new index.
			if i < 0 || i >= len(m.turns) || m.turns[i].ID != id {
				i = -1
				for j := range m.turns {
					if m.turns[j].ID == id {
						i = j
						break
					}
				}
			}
			return i
		})
		// Appending a run changes the previous row's bottom inset and
		// action availability, not its message body.
		cache.id, cache.index = id, index.Get
		cache.last = ui.NewMemo(func() bool {
			m.revision.Get()
			return len(m.turns) != 0 && m.turns[len(m.turns)-1].ID == id
		}).Get
		cache.delivery = func() Delivery {
			m.revision.Get()
			if i := index.Get(); i >= 0 {
				return m.turns[i].Delivery
			}
			return NoDelivery
		}
		cache.controls = ui.NewMemo(func() Controls {
			m.revision.Get()
			if i := index.Get(); i >= 0 {
				return m.turns[i].Controls
			}
			return Controls{ReadOnly: true, NoExport: true}
		}).Get
		// A checkpoint can change independently of the transcript generation.
		cache.changes = func() *Changes {
			m.revision.Get()
			if i := index.Get(); i >= 0 {
				return m.turns[i].Reply.Changes
			}
			return nil
		}
		position := ui.NewMemo(func() rowPosition {
			pos := snapshot.position(m, id, index.Get(), m.revision.Get())
			pos.local = cache.local.Get()
			return pos
		})
		search := ui.NewMemo(func() searchMarks {
			m.revision.Get()
			m.searchRevision.Get()
			return m.state.highlight(m.id, index.Get())
		})
		cache.marks = search.Get
		cache.query = ui.NewMemo(func() string { return search.Get().query }).Get
		// Follow row-local presentation (palette, language and message size)
		// without remounting the list or subscribing it to streaming text.
		ui.Dynamic(func() {
			pos := position.Get()
			i := index.Peek()
			if i < 0 {
				return
			}
			s := m.state
			previous := s.cache
			s.cache = &cache
			defer func() { s.cache = previous }()
			m.withSession(func() {
				t := m.turns[i]
				cache.pagedAnswer = nil
				if pos.text != nil && pos.text.paged {
					cache.pagedAnswer = ui.NewMemo(func() int {
						m.revision.Get()
						if current := position.Get().text; current == pos.text {
							return len(current.blocks)
						}
						return 0
					}).Get
				}
				if pos.text != nil {
					pos.text.bind(&t)
				}
				cache.stream, cache.binding = nil, nil
				cache.boundWork = pos.text != nil && pos.text.boundWork || snapshot.published != nil && snapshot.published.boundWork
				cache.published = nil
				cache.embedVersion = nil
				if pos.text != nil && pos.text.boundEmbeds {
					host := m.actions.(publishedTranscript)
					cache.embedVersion = ui.NewMemo(func() uint64 {
						m.revision.Get()
						return host.TranscriptResourceRevision()
					})
				}
				cache.directImages = pos.text != nil && pos.text.directImages
				if p := snapshot.published; p != nil && p.history && p.key.resources == 0 {
					// A later notification can recycle the host's file or tool
					// slices. Lazy details must read the retained descriptors.
					t.Reply.Blocks, t.Reply.Citations = p.blocks, p.citations
				}
				if snapshot.published != nil && snapshot.published.directInput {
					cache.directImages = true
					t.Images = snapshot.published.input.images
				}
				if snapshot.published != nil && snapshot.published.key.preview {
					host := m.actions
					cache.published = ui.NewMemo(func() bool {
						m.revision.Get()
						if m.slot != m.id {
							generation, _ := host.(dockedFeed).DockedTextGeneration()
							return generation != 0
						}
						return host.(publishedTranscript).TranscriptGeneration() != 0
					})
				}
				if pos.bound {
					cache.binding = &replyBinding{mount: m, status: t.Reply.Status, id: id, cache: &cache}
					if snapshot.published.key.preview {
						cache.binding.previewResource = snapshot.published.key.resources
					}
				} else if i == len(m.turns)-1 {
					if shape, src := m.streamTail(); shape.id != "" {
						v := &mountedStream{page: m.streamPage(), position: pos, shape: shape, text: ui.NewSignal(src),
							elapsed: ui.NewSignal(displayElapsed(t.Reply.Elapsed)), phaseElapsed: ui.NewSignal(t.Reply.PhaseElapsed.Truncate(time.Second))}
						if v.input.capture(t.Images, t.Files) && v.guidance.capture(m, &t) && v.capturePrefix(t.Reply.Blocks) {
							v.citations = slices.Clone(t.Reply.Citations)
							cache.stream = v
						}
						ui.OnCleanup(func() {
							if m.stream == v {
								m.stream = nil
							}
						})
					}
				}
				cache.elapsed, cache.phaseElapsed = nil, nil
				if t.Reply.Status.Active() {
					m.bindClock(&cache)
				}
				if m.slot != m.id && s.defaultSpeakerAvatar != nil && (pos.text != nil || cache.stream != nil || snapshot.published != nil && snapshot.published.history) {
					s.defaultSpeakerAvatar = m.dockedAvatar
				}
				turn := s.turn(m.c, m.id, i, &t, len(m.turns), m.session, m.actions)
				ui.AfterFrame(func() {
					if turn.Valid() {
						l.paintRow(id, turn.Bounds())
					}
				})
				if cache.stream != nil && (cache.stream.bound || cache.stream.text.Peek() == "") {
					m.stream = cache.stream
				}
			})
		})
	}).EstimatedRowHeight(384).RowStyle(st.Of(st.Padding(0), st.Gap(0), st.Align(st.Start))).FollowEnd().Role(ui.RoleLog)
	l.layout.list = list
	list.TrackScroll(l.scroll)
	if l.layout.pending {
		l.layout.pending = false
		list.ScrollTo(l.layout.row, l.layout.align)
	}
	return list.Element
}

func (l *transcriptList) checkOlder() {
	f := &l.frame
	sess := f.session
	if sess == nil || sess.Older == 0 || len(f.turns) == 0 || l.layout.list == nil {
		return
	}
	if sess.LoadingOlder || l.olderTurn != f.turns[0].ID {
		l.openingRead = false
	}
	if l.olderTurn != f.turns[0].ID {
		return
	}
	first, last := l.layout.Visible()
	area := f.state.area[l.slotKey]
	marker := l.olderMarker.Bounds()
	if last < first || area.H <= 0 || first == 0 && marker.H <= 0 {
		return
	}
	was := l.olderVisible
	l.olderVisible = first == 0 && marker.Y < area.Y+area.H && marker.Y+marker.H > area.Y
	if !l.olderVisible {
		l.wasLoading = false
	}
	if l.filling && sess.OlderFailed {
		l.filling = false
		return
	}
	if l.filling && (sess.Connection != Connected || !l.olderVisible && !sess.LoadingOlder) {
		l.filling = false
	}
	request := !sess.OlderFailed || !was || l.olderRetry
	if l.filling {
		request = !l.openingRead && !sess.OlderFailed
	}
	l.olderRetry = false
	if l.olderVisible && !sess.LoadingOlder && request && !l.wasLoading {
		l.openingRead = l.filling
		l.wasLoading = true
		f.actions.LoadOlder()
	}
}
