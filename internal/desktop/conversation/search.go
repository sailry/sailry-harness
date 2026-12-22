package conversation

import (
	"slices"
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Search in the conversation: ⌘F opens a bar over the transcript's top end;
// the query matches, ignoring case, the user messages and the answers; the
// matches are marked in the turns shown, the current one revealed, Enter and
// the arrows step through them, Escape closes the bar.

// searchLimit is the longest query (chat_search_limit).
const searchLimit = 200

// Match is an occurrence of the query: its turn, whether in the user
// message, and which occurrence of that text it is.
type Match struct {
	Turn                             int
	User                             bool
	N                                int
	Target, Entry                    string
	Sequence, TurnSequence, Revision uint64
}

type SearchPage struct {
	Matches    []Match
	NextBefore *uint64
}

// Find returns every occurrence of query in the turns, in order: each
// turn's user message, then its answer. An empty query finds none.
func Find(turns []Turn, query string) []Match {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []Match
	for i := range turns {
		for n := range strings.Count(strings.ToLower(turns[i].User), q) {
			out = append(out, Match{Turn: i, User: true, N: n})
		}
		answer := replyText(&turns[i])
		for n := range strings.Count(strings.ToLower(answer), q) {
			out = append(out, Match{Turn: i, N: n})
		}
	}
	return out
}

// Mark wraps each occurrence of query in Markdown src with <mark>, outside
// code spans, fenced code and link destinations, keeping the text's own
// case.
func Mark(src, query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return src
	}
	var b strings.Builder
	fenced := false
	for _, line := range strings.SplitAfter(src, "\n") {
		trim := strings.TrimLeft(line, " ")
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			fenced = !fenced
			b.WriteString(line)
			continue
		}
		if fenced {
			b.WriteString(line)
			continue
		}
		// Outside inline code, between backticks.
		parts := strings.Split(line, "`")
		for j, part := range parts {
			if j > 0 {
				b.WriteByte('`')
			}
			if j%2 == 1 && j < len(parts)-1 {
				b.WriteString(part)
				continue
			}
			markProse(&b, part, q)
		}
	}
	return b.String()
}

// markProse marks q in s but for the destinations of its links, "](" to the
// ")" closing it, which stay the addresses they are: a citation's, as Cite
// writes it, or the author's.
func markProse(b *strings.Builder, s, q string) {
	for {
		i := strings.Index(s, "](")
		if i < 0 {
			break
		}
		end := max(destinationEnd(s[i+2:]), 0) // not a link: text after all
		b.WriteString(markPlain(s[:i], q, "<mark>", "</mark>"))
		b.WriteString(s[i : i+2+end])
		s = s[i+2+end:]
	}
	b.WriteString(markPlain(s, q, "<mark>", "</mark>"))
}

// destinationEnd is the length of a link's destination and the ")" closing
// it at the start of s, -1 when the line ends before it closes: the pointed
// form ends at ">)", the plain one where its parentheses balance.
func destinationEnd(s string) int {
	if strings.HasPrefix(s, "<") {
		if i := strings.Index(s, ">)"); i >= 0 {
			return i + 2
		}
		return -1
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i + 1
			}
			depth--
		}
	}
	return -1
}

// markPlain wraps the occurrences of q in s, ignoring case.
func markPlain(s, q, open, close string) string {
	ls, lq := strings.ToLower(s), strings.ToLower(q)
	if len(ls) != len(s) || !strings.Contains(ls, lq) {
		// Case folding changed the length: leave it unmarked rather than cut
		// a rune.
		return s
	}
	var b strings.Builder
	at := 0
	for {
		i := strings.Index(ls[at:], lq)
		if i < 0 {
			break
		}
		b.WriteString(s[at : at+i])
		b.WriteString(open)
		b.WriteString(s[at+i : at+i+len(lq)])
		b.WriteString(close)
		at += i + len(lq)
	}
	b.WriteString(s[at:])
	return b.String()
}

// spans splits plain text at the occurrences of q, for the user bubble:
// the current one stands out.
func spans(text, q string, current int, p *theme.Palette) []ui.Span {
	ls, lq := strings.ToLower(text), strings.ToLower(strings.TrimSpace(q))
	if lq == "" || len(ls) != len(text) {
		return []ui.Span{{Text: text}}
	}
	var out []ui.Span
	at, n := 0, 0
	for {
		i := strings.Index(ls[at:], lq)
		if i < 0 {
			break
		}
		out = append(out, ui.Span{Text: text[at : at+i]})
		bg := p.Warning.Alpha(0.3)
		if n == current {
			bg = p.Warning.Alpha(0.6)
		}
		out = append(out, ui.Span{Text: text[at+i : at+i+len(lq)], Style: st.Of(st.Background(bg), st.Radius(2))})
		at += i + len(lq)
		n++
	}
	return append(out, ui.Span{Text: text[at:]})
}

// search is a conversation's search bar: the state is kept by conversation,
// closed or open, so its query is there when the bar opens again.
type search struct {
	open                bool
	query               string
	shown               string // the query the matches are of
	matches             []Match
	index               int
	before              *uint64
	loading, refreshing bool
	cancel, reveal      func()
	generation          uint64
	selected            int
	relocated           uint64 // the selected entry changed its ordinal in a refreshed page
	revision            uint64
}

// OpenSearch opens the search bar on conversation id, or focuses it. Each
// conversation has its own bar: the panes of a split search side by side,
// and opening one leaves the others as they are.
func (s *State) OpenSearch(id string) {
	f := s.finds[id]
	if f == nil {
		if s.finds == nil {
			s.finds = map[string]*search{}
		}
		f = &search{selected: -1}
		s.finds[id] = f
	}
	if !f.open {
		f.shown = ""
	}
	f.open = true
	s.notifySession(id, false)
}

func (f *search) stop() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.reveal != nil {
		f.reveal()
		f.reveal = nil
	}
}

// SearchOpen reports whether a conversation's search bar is open.
func (s *State) SearchOpen() bool { return len(s.SearchSessions()) > 0 }

// SearchOpenIn reports whether conversation id's search bar is open.
func (s *State) SearchOpenIn(id string) bool {
	f := s.finds[id]
	return f != nil && f.open
}

func (s *State) SyncSearch(id string, revision uint64) {
	f := s.finds[id]
	if f == nil || !f.open || f.revision == revision {
		return
	}
	f.revision = revision
	if f.shown == "" {
		return
	}
	if s.Search != nil {
		// Keep visible marks and let an in-flight query finish. A page
		// received after more revisions may already include all of them.
		if !f.loading {
			s.searchPage(id, true)
		}
		return
	}
	f.shown = ""
	s.notifySession(id, false)
}

// SearchSessions are the conversations whose search bar is open, in order.
func (s *State) SearchSessions() []string {
	var open []string
	for id, f := range s.finds {
		if f.open {
			open = append(open, id)
		}
	}
	slices.Sort(open)
	return open
}

// SearchSession is the first of the conversations whose search bar is open.
func (s *State) SearchSession() string {
	if open := s.SearchSessions(); len(open) > 0 {
		return open[0]
	}
	return ""
}

// CloseSearch closes every search bar.
func (s *State) CloseSearch() {
	for id := range s.finds {
		s.CloseSearchIn(id)
	}
}

// CloseSearchIn closes conversation id's search bar.
func (s *State) CloseSearchIn(id string) {
	if f := s.finds[id]; f != nil {
		was := f.open
		f.open = false
		f.generation++
		f.stop()
		if was {
			s.notifySession(id, false)
		}
	}
}

// current is the match revealed, if any.
func (f *search) current() (Match, bool) {
	if !f.open || len(f.matches) == 0 {
		return Match{}, false
	}
	return f.matches[f.index], true
}

// searchBar is MyGo's FindBar over the transcript's top end, on the
// floating color: its field, the count, previous, next and Done, with
// Enter, Shift+Enter, Cmd+G and Escape. The matches are this package's
// (Find); a new query reveals the first, and stepping the one chosen.
func (s *State) searchBar(c *ui.Context, m *sessionMount) {
	id := m.id
	ui.DynamicOn(func() *search {
		m.revision.Get()
		if f := s.finds[id]; f != nil && f.open {
			return f
		}
		return nil
	}, func(f *search) {
		if f == nil {
			return
		}
		open := ui.NewSignal(true)
		query := ui.NewSignal(f.query)
		index := ui.NewSignal(f.index)
		relocated := f.relocated
		size := c.Size()
		bar := kit.Floating(c, ui.Box().Key("search-bar")).Style(st.Position(st.Absolute), st.Top(8), st.Right(16+m.aside), st.Width(func() float32 { return min(420, size.Get().Width-32) }))
		bar.Children(func() { ui.FindBar(open, query, func() int { m.revision.Get(); return len(f.matches) }, index) })
		bar.OverlayShortcut(0, ui.KeyEscape, func() { open.Set(false) })
		ui.Watch(open.Get, func(now, _ bool) {
			if !now {
				s.CloseSearchIn(id)
			}
		})
		type searchInput struct {
			revision uint64
			query    string
			index    int
		}
		ui.Watch(func() searchInput {
			return searchInput{m.revision.Get(), query.Get(), index.Get()}
		}, func(input, _ searchInput) {
			if !f.open {
				return
			}
			q, i := input.query, input.index
			if relocated != f.relocated {
				// A server refresh reordered the matches. Update each mounted
				// FindBar before treating its previous position as a key press.
				relocated = f.relocated
				i = f.index
				index.Set(i)
			}
			if q != f.query || i != f.index || f.query != f.shown {
				changed := f.query != q || f.shown != q
				f.query = q
				if changed {
					f.index = 0
					index.Set(0)
				} else if i >= 0 && i < len(f.matches) {
					f.index = i
					if s.Search == nil {
						s.List(m.slot).ScrollTo(f.matches[i].Turn, st.Center)
					}
				}
				s.refreshSearch(id, m.turns, f)
				if f.query != q {
					query.Set(f.query)
				}
				s.notifySession(id, false)
			} else if s.Search != nil {
				s.refreshSearch(id, m.turns, f)
			}
		})
	})
}

func (s *State) refreshSearch(id string, turns []Turn, f *search) {
	if r := []rune(f.query); len(r) > searchLimit {
		f.query = string(r[:searchLimit])
	}
	if f.query != f.shown {
		f.stop()
		f.generation++
		f.before = nil
		f.loading, f.refreshing = false, false
		f.selected = -1
		f.shown, f.index = f.query, 0
		if s.Search != nil {
			f.matches = nil
			s.searchPage(id, false)
		} else {
			f.matches = Find(turns, f.query)
		}
		if len(f.matches) > 0 {
			if s.Search == nil {
				s.List(id).ScrollTo(f.matches[0].Turn, st.Center)
			}
		}
	}
	// While the first page refreshes, the old matches only supply marks.
	// Navigation must use the new revision before it can restore history.
	if s.Search != nil && !f.refreshing && len(f.matches) > 0 {
		f.index = min(max(f.index, 0), len(f.matches)-1)
		if f.selected != f.index {
			f.selected = f.index
			if f.reveal != nil {
				f.reveal()
			}
			selected, generation := f.index, f.generation
			target := f.matches[selected]
			if s.Reveal != nil {
				s.listOf(id).cancelLatest()
				f.reveal = s.Reveal(id, target, func(index int, ok bool) {
					if !ok || !f.open || f.generation != generation || f.index != selected || selected >= len(f.matches) {
						return
					}
					f.matches[selected].Turn = index
					s.notifySession(id, false)
					s.List(id).ScrollTo(index, st.Center)
				})
			}
		}
		if f.index == len(f.matches)-1 && f.before != nil && !f.loading {
			s.searchPage(id, false)
		}
	}
}

func (s *State) searchPage(id string, replace bool) {
	f := s.finds[id]
	if f == nil || s.Search == nil || strings.TrimSpace(f.shown) == "" {
		return
	}
	before := f.before
	if replace {
		f.stop()
		f.generation++
		before = nil
	}
	f.loading, f.refreshing = true, replace
	s.readSearchPage(id, f, before, nil)
}

func (s *State) readSearchPage(id string, f *search, before *uint64, restored []Match) {
	generation, revision := f.generation, f.revision
	f.cancel = s.Search(id, f.shown, before, func(page SearchPage) {
		if f.generation != generation || !f.open {
			return
		}
		if revision != f.revision && (before != nil || len(page.Matches) == 0 || page.Matches[0].Revision != f.revision) {
			s.searchPage(id, true)
			return
		}
		if f.refreshing {
			restored = append(restored, page.Matches...)
			// Only restore up to the previously selected position. Each
			// continuation must advance both the result count and cursor.
			old, ok := f.current()
			next := page.NextBefore
			if ok && len(page.Matches) > 0 && len(restored) <= f.index && old.Sequence > 0 &&
				next != nil && *next > old.Sequence && (before == nil || *next < *before) {
				if f.cancel != nil {
					f.cancel()
				}
				s.readSearchPage(id, f, next, restored)
				return
			}
			s.replaceMatches(id, f, restored)
		} else {
			f.matches = append(f.matches, page.Matches...)
		}
		f.loading, f.refreshing = false, false
		f.before = page.NextBefore
		s.notifySession(id, false)
	})
}

// Search pages are newest first. A rewind can change an entry's place
// in the results without removing it or moving its row in the transcript.
func (s *State) replaceMatches(id string, f *search, matches []Match) {
	old, ok := f.current()
	located := ok && f.selected == f.index && old.Turn >= 0
	f.matches = matches
	f.selected = -1
	index := -1
	if ok && old.Target != "" {
		index = slices.IndexFunc(matches, func(m Match) bool {
			return old.Target == m.Target && old.Entry == m.Entry
		})
	}
	if index < 0 {
		index = min(f.index, max(0, len(matches)-1))
	} else if l := s.lists[id]; located && l != nil {
		// An already revealed input can have moved with an older page.
		if row := old.row(l.frame.turns); row >= 0 {
			f.matches[index].Turn = row
			f.selected = index
		}
	}
	if f.index != index {
		f.index = index
		f.relocated++
	}
}

func (m Match) row(turns []Turn) int {
	if m.Turn >= 0 && m.Turn < len(turns) && m.belongsTo(&turns[m.Turn]) {
		return m.Turn
	}
	for i := range turns {
		if m.belongsTo(&turns[i]) {
			return i
		}
	}
	return -1
}

// A joined input keeps its own target ID under its receiving turn.
func (m Match) belongsTo(t *Turn) bool {
	if t.ID == m.Target {
		return true
	}
	for _, segment := range t.Segments {
		for _, input := range segment.Inputs {
			if input.ID == m.Target {
				return true
			}
		}
	}
	return false
}

type searchMarks struct {
	query   string
	current int
}

func (s *State) highlight(id string, i int) searchMarks {
	f := s.finds[id]
	if f == nil || !f.open || f.shown == "" || len(f.matches) == 0 {
		return searchMarks{}
	}
	m, _ := f.current()
	h := searchMarks{query: f.shown, current: -1}
	if !m.User || m.Turn < 0 || i < 0 {
		return h
	}
	if m.Target == "" {
		if m.Turn == i {
			h.current = m.N
		}
		return h
	}
	l := s.lists[id]
	if l == nil || i >= len(l.frame.turns) {
		return h
	}
	t := &l.frame.turns[i]
	if !m.belongsTo(t) {
		return h
	}
	h.current = m.N
	if t.ID != m.Target {
		q := strings.ToLower(strings.TrimSpace(h.query))
		for _, segment := range t.Segments {
			for _, input := range segment.Inputs {
				if input.ID == m.Target {
					return h
				}
				h.current += strings.Count(strings.ToLower(input.User), q)
			}
		}
	}
	return h
}

func (h searchMarks) applies(t *Turn, bound bool) bool {
	q := strings.ToLower(strings.TrimSpace(h.query))
	if t.Compaction != nil || q == "" {
		return false
	}
	if strings.Contains(strings.ToLower(t.User), q) {
		return true
	}
	for _, seg := range t.Segments {
		for _, input := range seg.Inputs {
			if strings.Contains(strings.ToLower(input.User), q) {
				return true
			}
		}
	}
	if bound {
		return false
	}
	for _, block := range cited(t.Reply.Blocks, t.Reply.Citations) {
		if block.Kind == TextBlock && strings.Contains(strings.ToLower(block.Text), q) {
			return true
		}
	}
	return false
}

// markBlocks returns a copy of the answer blocks with the query marked.
func markBlocks(blocks []Block, q string) []Block {
	out := append([]Block(nil), blocks...)
	for i := range out {
		if out[i].Kind == TextBlock {
			out[i].Text = Mark(out[i].Text, q)
		}
	}
	return out
}
