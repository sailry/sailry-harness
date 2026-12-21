package conversation

import (
	"context"
	"reflect"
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
	slot     string
	revision *ui.Signal[uint64]
	rail     *ui.Signal[*transcriptList]
}

// A mounted streaming cell is independent of the row owner. In particular,
// replacing an immutable projection or mutating the source block in place
// must not discard selection, open tools or the Markdown parser on append.
type mountedStream struct {
	bound bool
	row   int
	shape streamShape
	text  *ui.Signal[string]
}

// Keep the shape by value: the host may reuse the very same pointers and
// backing arrays for a new projection. A simultaneous status, timer or
// paging change must not disappear behind a text-only update.
type streamShape struct {
	prefix                                         uint64
	id, user, source, speaker, role                string
	blocks, waiting, older                         int
	phase                                          Phase
	status                                         RunStatus
	elapsed, phaseElapsed                          time.Duration
	controls                                       Controls
	changes                                        *Changes
	connection                                     Connection
	loading, loadingOlder, failed, readonly, login bool
}

func (m *sessionMount) streamTail() (streamShape, string) {
	if len(m.turns) == 0 || m.state.SearchOpenIn(m.id) {
		return streamShape{}, ""
	}
	t := &m.turns[len(m.turns)-1]
	r := &t.Reply
	if !r.Status.Active() || len(r.Blocks) == 0 || len(r.Citations) > 0 || len(t.Segments) > 0 || t.Editing != nil || t.InputOnly {
		return streamShape{}, ""
	}
	b := &r.Blocks[len(r.Blocks)-1]
	if b.Kind != TextBlock || b.Text == "" {
		return streamShape{}, ""
	}
	shape := streamShape{prefix: blocksSignature(r.Blocks[:len(r.Blocks)-1]), id: t.ID, user: t.User, controls: t.Controls, source: b.SourceTurn, speaker: b.Label, role: b.SpeakerRole, blocks: len(r.Blocks), waiting: r.Waiting, phase: r.Phase, status: r.Status, elapsed: r.Elapsed, phaseElapsed: r.PhaseElapsed, changes: r.Changes, login: r.LoginRecovery}
	if s := m.session; s != nil {
		shape.older, shape.connection = s.Older, s.Connection
		shape.loading, shape.loadingOlder, shape.failed, shape.readonly = s.Loading, s.LoadingOlder, s.OlderFailed, s.ReadOnly
	}
	return shape, b.Text
}

func (m *sessionMount) appendText() bool {
	v := m.stream
	if v == nil || v.row != len(m.turns)-1 {
		return false
	}
	shape, next := m.streamTail()
	previous := v.text.Peek()
	if shape != v.shape || len(next) <= len(previous) || !strings.HasPrefix(next, previous) {
		return false
	}
	v.text.Set(next)
	return true
}

func (m *sessionMount) notify() {
	if !m.appendText() {
		m.revision.Set(m.revision.Peek() + 1)
	}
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
		if m.session != sess || retargeted {
			m.stream = nil
			// Eligible completed rows compare session presentation by value.
			// Their action callbacks, in contrast, capture the concrete target.
			if retargeted {
				m.invalidation++
			}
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
	details  map[string]*toolRead
	stream   *mountedStream
	parts    map[string]*replyPartitionCache
	previews map[string]*streamPreview
}

func (l *transcriptList) view() ui.Element {
	m := l.mount
	keys := func() []string {
		m.revision.Get()
		l.frame = m.transcriptFrame
		ids := make([]string, len(m.turns))
		for i := range m.turns {
			ids[i] = m.turns[i].ID
		}
		return ids
	}
	list := ui.List(keys, func(id string) string { return id }, func(id string, row ui.ListRow) {
		cache := turnCache{parts: make(map[string]*replyPartitionCache), previews: make(map[string]*streamPreview)}
		type projection struct {
			revision uint64
			index    int
			text     *textProjection
		}
		var previousText *textProjection
		position := ui.NewMemo(func() projection {
			revision, i := m.revision.Get(), row.Index()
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
			previousText = m.completedText(i, previousText)
			if previousText != nil {
				return projection{index: i, text: previousText}
			}
			return projection{revision: revision, index: i}
		})
		// Follow row-local presentation (palette, language and message size)
		// without remounting the list or subscribing it to streaming text.
		ui.Dynamic(func() {
			pos := position.Get()
			i := pos.index
			if i < 0 {
				return
			}
			s := m.state
			previous := s.cache
			s.cache = &cache
			defer func() { s.cache = previous }()
			m.withSession(func() {
				t := m.turns[i]
				if pos.text != nil {
					t.Reply.Changes = pos.text.changes
				}
				cache.stream = nil
				if i == len(m.turns)-1 {
					if shape, src := m.streamTail(); src != "" {
						v := &mountedStream{row: i, shape: shape, text: ui.NewSignal(src)}
						cache.stream = v
						ui.OnCleanup(func() {
							if m.stream == v {
								m.stream = nil
							}
						})
					}
				}
				turn := s.turn(m.c, m.id, i, &t, len(m.turns), m.session, m.actions)
				ui.AfterFrame(func() {
					if turn.Valid() {
						l.paintRow(id, turn.Bounds())
					}
				})
				if cache.stream != nil && cache.stream.bound {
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
