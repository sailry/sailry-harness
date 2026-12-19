//go:build !mygo1

package conversation

import (
	"context"

	"github.com/egoist/mygo/ui"
)

// MyGo retains its last row frame in ListState. Keep it only while mounted.
type transcriptList struct {
	slotKey      string
	layout       ui.ListState
	listTheme    ui.Theme
	scroll       ui.ScrollState
	olderMarker  ui.Handle
	olderTurn    string
	olderVisible bool
	olderRetry   bool
	filling      bool
	openingRead  bool
	wasLoading   bool
	row          func(int)
	paint        func(*ui.Painter, ui.Rect)
	jump         func()
	input        func(ui.InputEvent) bool
	nav          *navigation
	frame        transcriptFrame
	paintTop     float32
	painted      transcriptAnchor
	restoreRow   int
	restoreInset float32
	latest       context.CancelFunc
	jumping      bool
	mounted      bool
}

// MyGo keeps handle bindings until the window closes. Reuse only those
// identities within this window, never the list, scroll offsets or callbacks.
// A set becomes available after a full pass without its old transcript.
type transcriptBindings struct {
	layout, scroll, older ui.Handle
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
	theme   *ui.Theme
	aside   float32
}

// List returns a mounted layout, or prepares one for an explicit scroll
// request before the conversation is shown.
func (s *State) List(id string) *ui.ListState {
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
	l := &transcriptList{slotKey: slot}
	if n := len(s.spareBindings); n > 0 {
		b := s.spareBindings[n-1]
		s.spareBindings[n-1] = transcriptBindings{}
		s.spareBindings = s.spareBindings[:n-1]
		l.layout.Handle, l.scroll.Handle, l.olderMarker = b.layout, b.scroll, b.older
	}
	l.layout.FollowEnd, l.layout.Key = true, l.key
	l.row, l.paint = l.buildRow, l.beginPaint
	l.jump, l.input = l.jumpToLatest, l.handleInput
	s.lists[slot] = l
	return l
}

func (s *State) bindTranscript(c *ui.Context, slot, id string, turns []Turn, sess *Session, actions Actions) *transcriptList {
	l := s.listOf(slot)
	l.slotKey = slot
	if l.frame.state == nil {
		s.boundLists = append(s.boundLists, l)
	}
	l.frame = transcriptFrame{state: s, c: c, id: id, turns: turns, session: sess, actions: actions, aside: s.Aside}
	l.mounted = true
	if slot == id {
		s.restoreTranscript(l)
	}
	return l
}

// FinishFrame releases lists and rails left out of this pass. Call it after
// building every pane and overlay. Mounted lists can build more rows in layout.
func (s *State) FinishFrame() {
	s.navigated = nil
	bound := s.boundLists[:0]
	mountedSessions := make(map[string]bool)
	for _, l := range s.boundLists {
		if l.mounted && l.frame.id != "" {
			mountedSessions[l.frame.id] = true
		}
	}
	for _, l := range s.boundLists {
		if u := l.nav; u != nil {
			if !u.mounted {
				u.c, u.transcript = nil, nil
			}
			u.mounted = false
		}
		if l.mounted {
			l.mounted = false
			bound = append(bound, l)
		} else {
			s.releaseTranscript(l, mountedSessions[l.frame.id])
			l.frame = transcriptFrame{}
			b := transcriptBindings{l.layout.Handle, l.scroll.Handle, l.olderMarker}
			if b != (transcriptBindings{}) {
				b.layout.CancelFocus()
				b.scroll.CancelFocus()
				b.older.CancelFocus()
				s.spareBindings = append(s.spareBindings, b)
			}
			l.olderMarker, l.olderTurn = ui.Handle{}, ""
			l.olderVisible, l.olderRetry = false, false
			l.layout, l.scroll = ui.ListState{}, ui.ScrollState{}
		}
	}
	clear(s.boundLists[len(bound):])
	s.boundLists = bound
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
		if !l.layout.AtEnd() && first >= 0 && first <= last && first < len(l.frame.turns) {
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
	delete(s.docks, slot)
	delete(s.presses, slot)
	delete(s.area, slot)
	delete(s.built, slot)
	if sessionStillMounted {
		return
	}
	delete(s.views, id)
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

func (l *transcriptList) handleInput(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputScroll && ev.DY < 0 && !ev.Momentum && ev.Mods&(ui.Ctrl|ui.Shift) == 0 {
		l.cancelLatest()
		if sess := l.frame.session; l.olderVisible && sess != nil && sess.OlderFailed && !sess.LoadingOlder {
			l.olderRetry = true
			l.frame.c.Invalidate()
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
		l.layout.ScrollTo(row, ui.Start)
		l.restoreRow, l.restoreInset = row, place.inset
		delete(s.anchors, f.id)
		return
	}
	// A reopening can render its newest page while Client restores older turns.
	if f.session == nil || f.session.Older == 0 {
		delete(s.anchors, f.id)
	}
}

func (l *transcriptList) beginPaint(_ *ui.Painter, rect ui.Rect) {
	l.paintTop = rect.Y
	// Transfer the temporary content shift to the list's pixel offset for
	// the next layout. The row and its neighbours stay in the same place.
	if l.restoreInset > 0 {
		if first, _ := l.layout.Visible(); first > l.restoreRow {
			// Reflow or a collapsed reply can make the old offset fall
			// outside the row. Keep the saved turn in view in that case.
			l.layout.ScrollTo(l.restoreRow, ui.Start)
		} else {
			l.scroll.Y = min(l.scroll.Y+l.restoreInset, l.scroll.MaxY)
		}
		l.restoreInset = 0
		l.frame.c.Invalidate()
	}
}

func (l *transcriptList) paintRow(turn string, rect ui.Rect) {
	// MyGo exposes scrolling in pixels and scrolling to a row separately.
	// Measure the row's inset here, after the virtual list has laid it out.
	inset := l.paintTop - rect.Y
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

// MyGo seeds unknown list rows with theme.Space(8), normally just 32 DIP.
// A transcript row contains an entire exchange. Scope a larger estimate to
// the list shell only. Actual row heights are still measured, and MyGo builds
// any missing rows during layout, including on the first paint after a jump.
func (l *transcriptList) view(c *ui.Context, n int) ui.Element {
	l.frame.theme = c.Theme()
	l.listTheme = *l.frame.theme
	const estimatedTurnHeight = 384
	l.listTheme.Spacing = estimatedTurnHeight / 8
	var list ui.Element
	ui.Themed(c, &l.listTheme).Background(ui.Transparent).Fill().Children(func() {
		list = ui.List(c, &l.layout, n, l.row)
	})
	return list
}

func (l *transcriptList) buildRow(i int) {
	// Restore the original metrics for both planned and late-built rows.
	ui.Themed(l.frame.c, l.frame.theme).Background(ui.Transparent).FillWidth().Children(func() {
		l.buildTurn(i)
	})
}

func (l *transcriptList) buildTurn(i int) {
	f := &l.frame
	if i < 0 || i >= len(f.turns) {
		return
	}
	s := f.state
	resolveImage, resolveVideo := s.resolveImage, s.resolveVideo
	s.resolveImage, s.resolveVideo = nil, nil
	if f.session != nil {
		s.resolveImage, s.resolveVideo = f.session.ResolveImage, f.session.ResolveVideo
	}
	slot, session := s.renderSlot, s.renderSession
	s.renderSlot = l.slotKey
	if s.renderSlot == "" {
		s.renderSlot = f.id
	}
	s.renderSession = f.id
	defer func() {
		s.renderSlot, s.renderSession, s.resolveImage, s.resolveVideo = slot, session, resolveImage, resolveVideo
	}()
	// Row actions can keep a turn, but must not keep the whole slice alive
	// through a pointer into its backing array.
	t := f.turns[i]
	turn, n := t.ID, len(f.turns)
	s.turn(f.c, f.id, i, &t, n, f.session, f.actions).DrawOver(func(_ *ui.Painter, rect ui.Rect) {
		l.paintRow(turn, rect)
	})
}
