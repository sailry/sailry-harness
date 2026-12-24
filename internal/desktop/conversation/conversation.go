// Package conversation is the transcript of a conversation: a virtualized
// list of turns, each a user message and the assistant's reply with its work
// region, tool calls and Markdown answer. The view models and actions are in
// model.go.
package conversation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Layout metrics.
const (
	padX       = 24
	turnGap    = 16           // user message to reply
	turnTop    = 24           // also holds the history marker
	turnBottom = 32 - turnTop // between turns
	bubbleMax  = 440
	userLift   = 0.06 // the user message's lift toward the text on a dark page
	workGap    = 16   // between the blocks of a reply

	replyHeaderGap = 8
	userLeading    = 1.6 // the user message's line height, in ems
	collapsedLines = 5   // the lines a long user message shows until expanded
)

// State is the transcript's UI state: a list state per conversation, so
// each keeps its place, the disclosures opened and view-only mention bindings.
// Canonical conversation data remains in Client.
type State struct {
	anchorsMD            map[string]string
	toolCards            map[string]map[string]func(*ui.Context)
	copyCancel           context.CancelFunc
	renderSlot           string
	renderSession        string
	defaultSpeaker       string
	defaultSpeakerAvatar func(*ui.Context, float32)
	speakers             SpeakerMode
	hideTurnMenus        bool
	hideTurnChanges      bool
	replyFooter          func(*ui.Context, string, bool)
	lists                map[string]*transcriptList
	mounts               map[*sessionMount]struct{}
	cache                *turnCache
	anchors              map[string]transcriptAnchor
	anchorOrder          uint64
	open                 map[string]bool                // the disclosures open
	openOwner            map[string]map[string]struct{} // open keys owned per session
	revealOpen           string                         // disclosure opened on the last click, to scroll into view
	revealWaiting        bool                           // true while revealOpen awaits an async detail load
	work                 map[string]bool                // work regions the user opened or closed
	workOwner            map[string]map[string]struct{} // work keys owned per session
	ownerOrder           map[string]uint64              // LRU touch order for openOwner/workOwner eviction
	ownerClock           uint64
	built                map[string]bool    // lists built once, so laid out
	spans                []textSpan         // the turn being built's text boxes, for its selection pill
	area                 map[string]ui.Rect // each conversation's list above its dock: what shows of it
	docks                map[string]*dock   // what floats over each conversation's end (Docked)
	recentDocks          []dockSize         // measurements only, newest first
	md                   markdown.Options   // the replies' (kit.Markdown fills the rest)
	mdBase               *markdown.Theme
	mdSize               float32
	views                map[string]*Viewer // the image viewer of each transcript slot
	edits                map[string]*edit   // the open message editor of each conversation
	rewind               string             // the turn whose rewind waits to be confirmed
	rewindOf             string             // the conversation it is of
	reading              string             // the turn read aloud
	finds                map[string]*search // the search bar of each conversation
	navigated            *sessionMount      // the transcript built last, when it has a rail not built yet
	// Split is whether the transcripts show in the panes of a split, which have
	// no navigation rail.
	Split bool
	// Logo is the welcome page's logo in its own colors (the product's,
	// identity.Desktop.WelcomeLogo); nil shows none.
	Logo *ui.SVG
	// WelcomeCompact keeps the welcome page to its greeting and composer
	// (Settings › Appearance).
	WelcomeCompact bool
	// Recent are the sessions the welcome page offers to resume, newest
	// first; OpenRecent opens one, and nil leaves them out.
	Recent     []RecentSession
	OpenRecent func(RecentSession)
	// DefaultCards are the embedding app's welcome cards by slot (SDK
	// config only); missing slots show the built-in modes.
	DefaultCards []WelcomeCard
	// Aside is the room Docked keeps clear at the transcript's end for what
	// floats there (the session overview card): the turns, the dock and the
	// rail center in what is left, while the list still fills the pane, so
	// its scroll bar stays at the pane's edge. The caller sets it per call.
	Aside           float32
	CompactDisplay  bool
	ReaderActive    func(string) bool
	resolveImage    func(string, Image) Image
	resolveVideo    VideoResolver
	Search          func(string, string, *uint64, func(SearchPage)) func()
	Reveal          func(string, Match, func(int, bool)) func()
	references      map[string]map[string][]Reference
	referenceDetail referenceDetail
	// OpenLink takes a link or a file path of the conversation's content
	// the application opens itself: in the right panel on a click, with the
	// system on a click with the platform modifier (External). It reports
	// false for one it leaves to the transcript: a heading anchor scrolls,
	// and an address ui.SafeToOpen allows opens in the system.
	OpenLink func(c *ui.Context, session, link string) bool
	OpenMCP  func(c *ui.Context, session, name string)
	// Embed resolves image markup (image true), or a link, standing alone in
	// a reply of session to its picture or file card. A link resolves only
	// to a deliverable or a picture; false leaves it as Markdown shows it.
	Embed func(session, dest, label string, image bool) (Embed, bool)
	// SessionLink reports a link that opens a session: it carries the
	// agent's icon.
	SessionLink func(link string) bool
	// SpeakerAvatar draws the avatar of an addressed reply's speaker, a
	// team or role by its captured name, at size; nil, or false, leaves
	// the face the name generates.
	SpeakerAvatar func(c *ui.Context, speaker string, size float32) bool
	// SpeakerRoleAvatar resolves the speaker avatar by canonical RoleID first,
	// falling back to speaker name when SpeakerRole is empty (historical turns).
	SpeakerRoleAvatar func(c *ui.Context, speaker, speakerRole string, size float32) bool
	// MarkdownBlocks renders product-registered fenced Markdown blocks (e.g.
	// "tasks"). Returning false falls back to the standard code block.
	MarkdownBlocks map[string]func(c *ui.Context, session, code string) bool
	// LinkDecorations decorates custom URL schemes with an
	// inline leading icon and optional hover tooltip in conversation Markdown.
	LinkDecorations map[string]func(c *ui.Context, session, dest string) (LinkDecoration, bool)
	result          *Block            // the search result open over the window
	resultOf        string            // the conversation it is of
	resultMD        *markdown.Options // its answer's Markdown
}

// LinkDecoration describes an inline leading icon or custom artwork, optional
// hover tooltip, and interactivity flag for a custom Markdown link scheme.
type LinkDecoration struct {
	Icon           *ui.SVG
	Color          st.Color
	Draw           func(p *ui.Painter, r ui.Rect)
	Tooltip        string
	HideTooltip    bool
	NonInteractive bool
}

// External reports whether the click being handled opens its target with
// the system rather than in the right panel: the platform modifier is held
// (Command on macOS, Control elsewhere).
func External(c *ui.Context) bool { return c.Modifiers()&ui.Cmd != 0 }

// follow opens a link or a file path of session's content, and reports
// whether the application took it (OpenLink).
func (s *State) follow(c *ui.Context, session, link string) bool {
	if s.OpenLink != nil && s.OpenLink(c, session, link) {
		return true
	}
	s.followDefault(c, session, link)
	return false
}

// followTurn routes a reply link with the Node bound to its transcript. A live
// turn with no known worktree must not retry as an unscoped session link.
func (s *State) followTurn(c *ui.Context, slot, session, turn, link string) bool {
	if slot == "" {
		slot = session
	}
	l := s.lists[slot]
	if l == nil || l.frame.state == nil {
		return true // a click retained after the transcript was unmounted
	}
	if l.frame.session != nil && l.frame.session.OpenTurnLink != nil {
		if l.frame.session.OpenTurnLink(c, session, turn, link) {
			return true
		}
		s.followDefault(c, session, link)
		return false
	}
	return s.follow(c, session, link)
}

func (s *State) followDefault(c *ui.Context, session, link string) {
	switch {
	case strings.HasPrefix(link, "#"):
		// OnLink takes every link, so a heading link scrolls here.
		if s.anchorsMD == nil {
			s.anchorsMD = make(map[string]string)
		}
		s.anchorsMD[session] = strings.TrimPrefix(link, "#")
		s.NotifySession(session)
	case ui.SafeToOpen(link):
		c.OpenURL(link)
	}
}

// pathLink is a file's path as the link OpenLink takes: the characters a
// link reads as its query, fragment or escapes are escaped.
func pathLink(path string) string {
	return strings.NewReplacer("%", "%25", "#", "%23", "?", "%3F").Replace(path)
}

func New() *State {
	s := &State{mounts: make(map[*sessionMount]struct{}), lists: map[string]*transcriptList{}, open: map[string]bool{}, work: map[string]bool{}, built: map[string]bool{}, area: map[string]ui.Rect{}, docks: map[string]*dock{}}
	s.resolveImage = s.resolveMountedImage
	return s
}

// Media blocks can appear after the row builder has returned (a Markdown
// fence closed or a tool was expanded). Resolve against their mounted slot,
// never against the session most recently drawn in an adjacent pane.
func (s *State) resolveMountedImage(id string, im Image) Image {
	l := s.lists[s.renderSlot]
	if l == nil || l.frame.id != id {
		l = s.lists[id]
	}
	if l != nil && l.frame.id == id && l.frame.session != nil && l.frame.session.ResolveImage != nil {
		return l.frame.session.ResolveImage(id, im)
	}
	return im
}

// Forget releases retained per-session transcript state after a session is
// deleted or a local draft is discarded.
func (s *State) Forget(id string) {
	delete(s.anchors, id)
	delete(s.edits, id)
	delete(s.references, id)
	if s.referenceDetail.session == id {
		s.referenceDetail = referenceDetail{}
	}
	if s.rewindOf == id {
		s.rewind, s.rewindOf = "", ""
	}
	for key := range s.openOwner[id] {
		delete(s.open, key)
		if s.revealOpen == key {
			s.revealOpen = ""
			s.revealWaiting = false
		}
	}
	delete(s.openOwner, id)
	for key := range s.workOwner[id] {
		delete(s.work, key)
	}
	delete(s.workOwner, id)
	delete(s.ownerOrder, id)
}

func (s *State) touchOwner(session string) {
	if session == "" {
		return
	}
	if s.ownerOrder == nil {
		s.ownerOrder = map[string]uint64{}
	}
	s.ownerClock++
	s.ownerOrder[session] = s.ownerClock
	for len(s.openOwner) > transcriptBookmarks || len(s.workOwner) > transcriptBookmarks {
		var oldest string
		var oldestOrder uint64
		for id, order := range s.ownerOrder {
			if id == session {
				continue
			}
			if oldest == "" || order < oldestOrder {
				oldest, oldestOrder = id, order
			}
		}
		if oldest == "" {
			break
		}
		for key := range s.openOwner[oldest] {
			delete(s.open, key)
			if s.revealOpen == key {
				s.revealOpen = ""
				s.revealWaiting = false
			}
		}
		delete(s.openOwner, oldest)
		for key := range s.workOwner[oldest] {
			delete(s.work, key)
		}
		delete(s.workOwner, oldest)
		delete(s.ownerOrder, oldest)
	}
}

func (s *State) setOpen(session, key string, open bool) {

	if open {
		s.open[key] = true
		if session != "" {
			if s.openOwner == nil {
				s.openOwner = map[string]map[string]struct{}{}
			}
			keys := s.openOwner[session]
			if keys == nil {
				keys = map[string]struct{}{}
				s.openOwner[session] = keys
			}
			keys[key] = struct{}{}
			s.touchOwner(session)
		}
		return
	}
	delete(s.open, key)
	if keys := s.openOwner[session]; keys != nil {
		delete(keys, key)
		if len(keys) == 0 {
			delete(s.openOwner, session)
			if len(s.workOwner[session]) == 0 {
				delete(s.ownerOrder, session)
			}
		}
	}
}

func (s *State) setWork(session, key string, open bool) {
	defer s.notifyDisclosure(session, key)
	s.work[key] = open
	if session != "" {
		if s.workOwner == nil {
			s.workOwner = map[string]map[string]struct{}{}
		}
		keys := s.workOwner[session]
		if keys == nil {
			keys = map[string]struct{}{}
			s.workOwner[session] = keys
		}
		keys[key] = struct{}{}
		s.touchOwner(session)
	}
}

// Navigation builds the message navigation of the transcript View built
// last, over the element it is called in: the pane that holds the transcript
// and what is under it, the composer, so the ticks centre in the pane's
// height rather than in the list's. It builds nothing for a transcript
// without one.
func Navigation(c *ui.Context, s *State) {
	m := s.navigated
	s.navigated = nil
	if m == nil {
		return
	}
	ui.DynamicOn(m.rail.Get, func(l *transcriptList) {
		if l == nil {
			return
		}
		u := &navigation{hover: -1, went: -1}
		l.nav = u
		ui.OnCleanup(func() { u.c, u.transcript = nil, nil })
		u.view(c, l)
	})
}

// A dock and the main transcript can share a session but not a viewer.
func (s *State) viewOf(slot string) *Viewer {
	v := s.views[slot]
	if v == nil {
		v = &Viewer{}
		if s.views == nil {
			s.views = map[string]*Viewer{}
		}
		s.views[slot] = v
	}
	return v
}

// View builds the transcript of conversation id: its turns in a list that
// follows its end, the session's states around them, the search bar and
// the jump button over it, and the image viewer and rewind confirmation
// over the window. sess may be nil.
func View(c *ui.Context, s *State, id string, turns []Turn, sess *Session, actions Actions) {
	Docked(c, s, id, turns, sess, actions, nil)
}

// A transcript's list and UI bindings are released on unmount. Keep only
// a bounded set of measured heights to place the last turn on the first
// frame after switching conversations.
const recentDockLimit = 16

const switchGrace = 100 * time.Millisecond

type dockKey struct {
	slot            string
	split, embedded bool
}

type dockSize struct {
	key         dockKey
	height      float32
	provisional bool
}

func (s *State) dockReserve(key dockKey) float32 {
	var fallback float32
	for _, size := range s.recentDocks {
		if size.key == key {
			return size.height
		}
		// A first visit may borrow the previous height in the same layout.
		if fallback == 0 && !size.provisional && size.key.split == key.split && size.key.embedded == key.embedded {
			fallback = size.height
		}
	}
	return fallback
}

func (s *State) rememberDock(size dockSize) {
	if size.height <= 0 {
		return
	}
	recent := s.recentDocks
	for i, prev := range recent {
		if prev.key == size.key {
			// The loading dock can be missing session-specific controls. Only
			// use its measurement until we have seen the complete composer.
			if size.provisional && !prev.provisional {
				return
			}
			copy(recent[1:i+1], recent[:i])
			recent[0] = size
			return
		}
	}
	if len(recent) < recentDockLimit {
		recent = append(recent, dockSize{})
	}
	copy(recent[1:], recent)
	recent[0] = size
	s.recentDocks = recent
}

// Place the sheet and update the transcript inset in the same layout pass;
// Size() reports after paint, a frame too late when the input grows.
func (d *dock) ContentSize() (float32, float32) { return 0, d.reserve }
func (d *dock) Place(w, h float32) {
	if !d.sheet.Valid() {
		return
	}
	width := min(w, theme.ContentWidth)
	_, height := d.sheet.MeasureWithin(width, 1e6)
	d.sheet.Place((w-width)/2, h-height, width, height)
	if d.reserve != height {
		d.reserve = height
		d.reserveSignal.Set(height)
	}
}

type dock struct {
	sheet         ui.Element
	reserveSignal *ui.Signal[float32]
	key           dockKey
	reserve       float32
	showLoaderAt  time.Time
}

// Docked is View with below, the composer and what goes with it, floating
// over the transcript's end rather than under the transcript: the list fills
// the pane, so its scroll bar runs the pane's height at the pane's edge and
// the turns pass behind what floats. The list ends with room as tall as the
// dock was laid out last, so its end rests on the dock, and follows it as the
// dock grows or shrinks while the list shows its end. Beside the content
// column the dock lets the pointer through: the wheel and presses there are
// the transcript's. The turns fade out as they reach the dock and do not
// show behind it (fadeUnder), so the dock needs no sheet of its own. A
// session still loading keeps the same dock below its loader.
func Docked(c *ui.Context, s *State, id string, turns []Turn, sess *Session, actions Actions, below func()) {
	docked(c, s, id, id, turns, sess, actions, below)
}

// DockedSlot is Docked with an explicit UI slot key separate from the canonical
// session id, allowing a docked panel to display the same session alongside the
// main conversation pane without sharing a virtual list or dock measurement.
func DockedSlot(c *ui.Context, s *State, slot, id string, turns []Turn, sess *Session, actions Actions, below func()) {
	if slot == "" {
		slot = id
	}
	docked(c, s, slot, id, turns, sess, actions, below)
}

func docked(c *ui.Context, s *State, slot, id string, turns []Turn, sess *Session, actions Actions, below func()) {
	m := &sessionMount{slot: slot, transcriptFrame: transcriptFrame{state: s, c: c, id: id, turns: turns, session: sess, actions: actions, aside: s.Aside},
		revision: ui.NewSignal(uint64(0)), searchRevision: ui.NewSignal(uint64(0)), rail: ui.NewSignal[*transcriptList](nil)}
	s.mounts[m] = struct{}{}
	s.navigated = m
	ui.OnCleanup(func() {
		delete(s.mounts, m)
		if s.navigated == m {
			s.navigated = nil
		}
	})
	waiting := func() bool { m.revision.Get(); return m.session != nil && m.session.Loading }
	key := dockKey{slot: slot, split: s.Split, embedded: slot != id}
	d := &dock{key: key}
	if below != nil {
		d.reserve = s.dockReserve(key)
		ui.OnCleanup(func() {
			if s.docks[slot] == d {
				delete(s.docks, slot)
			}
		})
	}
	reserve := ui.NewSignal(d.reserve)
	ui.Column().Key(slot).Style(st.Grow(1), st.Shrink(1), st.MinHeight(0), st.MinWidth(0)).Children(func() {
		ui.DynamicOn(waiting, func(loadingNow bool) {
			if loadingNow {
				delete(s.docks, slot)
				if below == nil {
					loading(c)
					return
				}
				d.showLoaderAt = c.Now().Add(switchGrace)
				elapsed := ui.NewSignal(false)
				ui.OnCleanup(c.After(switchGrace, func() { elapsed.Set(true) }))
				ui.Show(func() bool { m.revision.Get(); return elapsed.Get() || len(m.turns) > 0 }, func() {
					ui.Column().Key("loader").Style(st.Size(st.Fill), st.PaddingRight(m.aside), st.PaddingBottom(reserve.Get)).Children(func() { loading(c) })
				})
				return
			}
			d.showLoaderAt = time.Time{}
			if below != nil {
				s.docks[slot] = d
			}
			empty := ui.NewMemo(func() Connection {
				m.revision.Get()
				if len(m.turns) == 0 && m.session != nil {
					return m.session.Connection
				}
				return Connected
			})
			ui.Dynamic(func() {
				if empty.Get() != Connected {
					banner(c, m.session)
				}
			})
			s.transcript(m, reserve)
			s.viewer(c, m)
			// Keep pressed controls alive across feed and clock notifications.
			ui.DynamicOn(func() string {
				m.revision.Get()
				if s.rewindOf == id {
					return s.rewind
				}
				return ""
			}, func(turn string) {
				if turn != "" {
					s.confirmRewind(c, m, turn)
				}
			})
			result := ui.NewMemo(func() *Block {
				m.revision.Get()
				if s.resultOf == id {
					return s.result
				}
				return nil
			})
			ui.Dynamic(func() {
				if result.Get() != nil {
					s.searchResult(c, id)
				}
			})
			s.referenceDialog(c, id)
		})
		if below != nil {
			d.reserveSignal = reserve
			ui.Column().Key("dock").Style(st.Position(st.Absolute), st.Left(0), st.Right(m.aside), st.Bottom(0)).PassThrough(true).Placer(d).Children(func() {
				d.sheet = ui.Column().Key("sheet").Style(st.Width(st.Fill), st.MaxWidth(theme.ContentWidth)).Children(below)
			})
			ui.Effect(func() { s.rememberDock(dockSize{key: key, height: reserve.Get(), provisional: waiting()}) })
		}
	})
}

// Virtual rows can mount long after their pane. Bind all projection-dependent
// options together and restore the previous slot when the row is finished.
func (m *sessionMount) withSession(build func()) {
	s, c, id, slot, sess := m.state, m.c, m.id, m.slot, m.session
	oldSlot, oldID, oldImage, oldVideo := s.renderSlot, s.renderSession, s.resolveImage, s.resolveVideo
	oldSpeaker, oldAvatar, oldMode := s.defaultSpeaker, s.defaultSpeakerAvatar, s.speakers
	menus, changes, footer, aside := s.hideTurnMenus, s.hideTurnChanges, s.replyFooter, s.Aside
	s.renderSlot, s.renderSession, s.Aside = slot, id, m.aside
	s.speakers = sess.speakerMode()
	if sess != nil {
		s.defaultSpeaker, s.defaultSpeakerAvatar = sess.DefaultSpeaker, sess.DefaultSpeakerAvatar
		s.hideTurnMenus, s.hideTurnChanges, s.replyFooter = sess.HideTurnMenus, sess.HideTurnChanges, sess.ReplyFooter
		if s.replyFooter != nil && !m.opaqueTurnDetails(sess) {
			s.replyFooter = m.dockedFooter
		}
		s.resolveImage, s.resolveVideo = sess.ResolveImage, sess.ResolveVideo
	} else {
		s.defaultSpeaker, s.defaultSpeakerAvatar = "", nil
		s.hideTurnMenus, s.hideTurnChanges, s.replyFooter = false, false, nil
		s.resolveImage, s.resolveVideo = nil, nil
	}
	defer func() {
		s.renderSlot, s.renderSession, s.resolveImage, s.resolveVideo = oldSlot, oldID, oldImage, oldVideo
		s.defaultSpeaker, s.defaultSpeakerAvatar, s.speakers = oldSpeaker, oldAvatar, oldMode
		s.hideTurnMenus, s.hideTurnChanges, s.replyFooter, s.Aside = menus, changes, footer, aside
	}()
	s.messageTheme(c)
	s.md.Anchor = s.anchorsMD[id]
	s.md.ShareSelection = true
	s.md.CodeBlock = kit.CodeBlock
	kit.BindMermaid(&s.md, drawMermaidChart)
	s.bindDataCards(&s.md)
	bindMath(&s.md)
	s.md.LinkIcon, s.md.Preview, s.md.LinkInteractive, s.md.LinkSuppressDefaultTooltip = nil, nil, nil, nil
	sessionLink := s.SessionLink
	decorations := s.LinkDecorations
	resolveDecoration := func(c *ui.Context, dest string) (LinkDecoration, bool) {
		if len(decorations) == 0 {
			return LinkDecoration{}, false
		}
		scheme, _, ok := strings.Cut(strings.TrimSpace(dest), ":")
		if !ok || scheme == "" {
			return LinkDecoration{}, false
		}
		fn := decorations[strings.ToLower(scheme)]
		if fn == nil {
			return LinkDecoration{}, false
		}
		return fn(c, id, dest)
	}
	pal := theme.Of(c)
	defaultColor := pal.LinkInk()
	var baseIcon func(string, float32) (markdown.InlineObject, bool)
	if sessionLink != nil {
		baseIcon = sessionIcon(pal, sessionLink)
	}
	s.md.LinkIcon = func(dest string, size float32) (markdown.InlineObject, bool) {
		if baseIcon != nil {
			if obj, ok := baseIcon(dest, size); ok {
				return obj, true
			}
		}
		if len(decorations) > 0 {
			if dec, ok := resolveDecoration(c, dest); ok {
				if dec.Draw != nil {
					drawFn := dec.Draw
					return markdown.InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15, Draw: func(p *ui.Painter, r ui.Rect) {
						drawFn(p, ui.Rect{X: r.X, Y: r.Y, W: size, H: size})
					}}, true
				}
				if dec.Icon != nil {
					color := dec.Color
					if color == (st.Color{}) {
						color = defaultColor
					}
					icon := dec.Icon
					return markdown.InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15, Draw: func(p *ui.Painter, r ui.Rect) {
						p.Icon(icon, ui.Rect{X: r.X, Y: r.Y, W: size, H: size}, color)
					}}, true
				}
			}
		}
		if obj, ok := kit.DefaultLinkObject(dest, size, pal); ok {
			return obj, true
		}
		return markdown.InlineObject{}, false
	}
	if len(decorations) > 0 {
		s.md.LinkInteractive = func(dest string) bool {
			dec, ok := resolveDecoration(c, dest)
			return !(ok && dec.NonInteractive)
		}
	}
	if sessionLink != nil || len(decorations) > 0 {
		s.md.LinkSuppressDefaultTooltip = func(dest string) bool {
			if sessionLink != nil && sessionLink(dest) {
				return true
			}
			_, ok := resolveDecoration(c, dest)
			return ok
		}
		s.md.Preview = func(c *ui.Context, dest string) func(ui.Element) {
			var tipText func() string
			if sessionLink != nil && sessionLink(dest) {
				tipText = func() string { return i18n.T(c, "notification_open_conversation") }
			} else if dec, ok := resolveDecoration(c, dest); ok && !dec.HideTooltip && strings.TrimSpace(dec.Tooltip) != "" {
				text := strings.TrimSpace(dec.Tooltip)
				tipText = func() string { return text }
			} else {
				return nil
			}
			return func(tip ui.Element) {
				kit.Floating(c, tip).Style(st.Dynamic(func() st.Attr {
					t := c.Theme()
					return st.Of(st.Radius(theme.Of(c).Radius), st.MaxWidth(t.Space(80)), st.Padding(t.Space(1.25), t.Space(2)), st.FontSize(t.FontSize), st.Margin(0, 0, t.Space(1.5), 0))
				})).Children(func() { ui.Text(tipText) })
			}
		}
	}
	build()
}

func (s *State) transcript(m *sessionMount, reserve *ui.Signal[float32]) {
	c, slot, id := m.c, m.slot, m.id
	l := s.bindTranscript(m)
	pending := slot == id && s.HasTranscriptAnchor(id) && m.session != nil && m.session.Older > 0
	if !pending {
		s.mountList(l, reserve)
		return
	}
	// Suppress the newest page during recovery of an older bookmark.
	elapsed := ui.NewSignal(false)
	ui.OnCleanup(c.After(switchGrace, func() { elapsed.Set(true) }))
	ui.DynamicOn(func() int {
		m.revision.Get()
		l.frame = m.transcriptFrame
		if !s.built[slot] {
			s.restoreTranscript(l)
		}
		if s.HasTranscriptAnchor(id) && !s.built[slot] {
			if !elapsed.Get() {
				return 0
			}
			if m.session != nil && m.session.LoadingOlder {
				return 1
			}
		}
		return 2
	}, func(phase int) {
		if phase == 1 {
			loading(c)
		} else if phase == 2 {
			s.mountList(l, reserve)
		}
	})
}

func (s *State) mountList(l *transcriptList, reserve *ui.Signal[float32]) {
	m := l.mount
	c, slot := m.c, m.slot
	pane := ui.Box().Key("transcript").Style(st.Grow(1), st.Shrink(1), st.MinHeight(0), st.Width(st.Fill))
	ui.Effect(func() { pane.Draw(kit.Backdrop(c, "conversation")) })
	pane.OnScroll(l.handleInput)
	if sess := m.session; sess != nil && sess.Older > 0 && sess.FillOnOpen && !l.layout.pending {
		l.filling = true
	}
	s.built[slot] = true
	pane.Children(func() {
		inset := ui.NewSignal(l.restoreInset)
		// MyGo publishes Y and MaxY together. Growing content below the
		// viewport must not invalidate an active selection.
		l.scrollY = ui.NewMemo(l.scroll.Y)
		list := l.view().Style(st.Size(st.Fill), st.Dynamic(func() st.Attr {
			top := inset.Get()
			return st.Padding(-top, m.aside, reserve.Get()+top, 0)
		}))
		if l.restoreInset > 0 {
			ui.AfterFrame(func() {
				if !list.Valid() || l.restoreInset == 0 {
					return
				}
				l.layout.list.ScrollBy(l.restoreInset)
				l.restoreInset = 0
				inset.Set(0)
			})
		}
		size := list.Size()
		scrolled := ui.NewMemo(func() bool { return l.scrollY.Get() > 0.5 })
		ui.Effect(func() {
			m.revision.Get()
			size.Get()
			h := reserve.Get()
			r := list.Bounds()
			r.H = max(0, r.H-h)
			s.area[slot] = r

			if l.latest != nil && !l.layout.AtEnd() {
				l.cancelLatest()
			}
			if l.jumping && l.layout.AtEnd() {
				l.jumping = false
				if source, ok := m.actions.(interface{ ReturnToLatest(context.Context) }); ok {
					ctx, cancel := context.WithCancel(context.Background())
					l.latest = cancel
					source.ReturnToLatest(ctx)
				}
			}
		})
		// Effect reuses the source while the mask is active. An explicit
		// Cache would keep a viewport-sized layer even after Effect(nil).
		var masked bool
		ui.Effect(func() {
			h, moved := reserve.Get(), scrolled.Get()
			if h > 0 || moved && theme.Of(c).Variant != nil {
				fadeUnder(c, list, h, moved)
				masked = true
			} else if masked {
				list.Effect(nil)
				masked = false
			}
		})
		ui.AfterFrame(func() {
			if list.Valid() {
				l.checkOlder()
			}
		})
		ui.Effect(func() {
			palette := theme.Of(c)
			if palette.Variant != nil {
				list.DrawOver(nil)
				return
			}
			list.DrawOver(func(p *ui.Painter, r ui.Rect) {
				if reserve.Peek() == 0 && l.scroll != nil && l.scroll.Y() > 0.5 {
					paintHeaderFade(p, r, palette.Sidebar)
				}
			})
		})
		ui.Watch(m.revision.Get, func(_, _ uint64) {
			l.wasLoading = false
			if m.session != nil && len(m.turns) > 0 && !s.Split {
				m.rail.Set(l)
			} else {
				m.rail.Set(nil)
			}
		})
		jump(c, l, reserve)
		s.searchBar(c, m)
	})
}

// dockFade is how far under the dock's top a turn fades out, behind its
// padding and status strip, within the room the last turn keeps over the
// list's end, so nothing fades at the end.
const dockFade = 24

// fadeUnder masks the list using live paint bounds so its turns fade out as they
// pass under what floats over its last reserve DIPs, and do not show behind
// the rest of it.
// The strip at the trailing edge stays whole: the scroll bar runs the pane's
// height, beside the dock.
func fadeUnder(c *ui.Context, list ui.Element, reserve float32, scrolled bool) {
	// Bounds are from the previous frame and empty on remount. Use the
	// effect's live paint bounds immediately, so turns do not flash under
	// the dock before the first measurement arrives.
	if reserve <= 0 && !scrolled {
		return
	}
	// A plain history or child pane only needs the top strip. Avoid copying
	// the whole viewport on each scroll. Theme packages can paint artwork
	// behind the turns, so keep their true alpha mask.
	if reserve <= 0 {
		if palette := theme.Of(c); palette.Variant == nil {
			fill := palette.Sidebar
			list.DrawOver(func(p *ui.Painter, box ui.Rect) { paintHeaderFade(p, box, fill) })
			return
		}
	}
	list.Effect(dockFadeEffect{reserve: reserve, scrolled: scrolled})
}

// scrollStrip is the width at the list's trailing edge the fade leaves
// whole, the scroll bar's; a turn's side padding is wider.
const scrollStrip = 16

func (s *State) turn(c *ui.Context, session string, i int, t *Turn, n int, sess *Session, actions Actions) ui.Element {
	first, last := i == 0, i == n-1
	// A local send at the end will gain a status and a phase row on
	// claim. Reserve their height without implying that a run has begun.
	var pendingReply float32
	if t.InputOnly && t.Delivery != NoDelivery {
		pendingReply = turnGap + 2*rowHeight(textSize(c)) + replyHeaderGap
	}
	// The list anchors the row's top by ID. Keep the message at the same
	// offset when an older page moves it away from the first row.
	padding := func(end bool) st.Attr {
		bottom := float32(turnBottom)
		if end {
			bottom = 24 + pendingReply
		}
		return st.Padding(turnTop, padX, bottom, padX)
	}
	inset := padding(last)
	if cache := s.cache; cache != nil && cache.last != nil {
		inset = st.Dynamic(func() st.Attr { return padding(cache.last()) })
	}
	var marks func() searchMarks
	var query func() string
	if s.cache != nil {
		marks, query = s.cache.marks, s.cache.query
	}
	// Group constants before the bound inset. A third layer after the
	// binding gives every remounted row a private merged style.
	col := ui.Column().Style(st.Width(st.Fill), st.MaxWidth(theme.ContentWidth), st.Margin(0, st.AutoMargin), st.Gap(turnGap), inset).Selectable()
	if t.Arriving && (s.cache == nil || !s.cache.arrived) {
		col.Style(blockEnter)
		if s.cache != nil {
			s.cache.arrived = true
		}
	}
	s.spans = s.spans[:0]
	renderedResult := false
	renderResult := func(c *ui.Context) {
		if !renderedResult && sess != nil && sess.RenderTurnResult != nil {
			renderedResult = true
			sess.RenderTurnResult(c, t.ID)
		}
	}
	col.Children(func() {
		// The pill is built last, over the turn and knowing its text boxes.
		// The session's state follows the last turn whatever it is, a
		// compaction too.
		defer func() {
			renderResult(c)
			readonly := func() bool { return sess != nil && sess.ReadOnly }
			if cache := s.cache; cache != nil && cache.mount != nil {
				m := cache.mount
				readonly = func() bool {
					m.revision.Get()
					return m.session != nil && m.session.ReadOnly
				}
				s.turnStatus(c, cache)
			} else if last && sess != nil {
				s.diagnostic(c, sess.Diagnostic)
				banner(c, sess)
			}
			s.selection(c, session, col, readonly, actions)
		}()
		if s.cache != nil && s.cache.mount != nil {
			s.cache.mount.olderMarker(t.ID)
		} else if first && sess != nil && sess.Older > 0 {
			s.listOf(session).older(c, t.ID, sess.OlderFailed)
		}
		if t.Compaction != nil {
			s.compaction(c, t)
			return
		}
		// Guidance the user sent into a continued turn still shows below.
		if t.Marker != nil {
			marker(c, t.Marker)
		}
		if len(t.Segments) == 0 {
			s.user(c, session, sess, t, marks, actions)
			if !t.InputOnly {
				s.replyPart(c, t, cited(t.Reply.Blocks, t.Reply.Citations), query, actions, 0, true, t.ID, renderResult)
			}
			return
		}
		blocks := cited(t.Reply.Blocks, t.Reply.Citations)
		for index, segment := range t.Segments {
			key := fmt.Sprintf("%s-segment-%d", t.ID, index)
			ui.Column().Key(key).Style(st.Width(st.Fill), st.Gap(turnGap)).Children(func() {
				for inputIndex, input := range segment.Inputs {
					message := Turn{ID: input.ID, User: input.User, ExternalSender: input.ExternalSender, Origin: input.Origin, Sent: input.Sent, Controls: t.Controls}
					if message.ID == t.ID {
						message.Editing = t.Editing
					} else {
						message.Controls.NoEdit = true
					}
					for _, image := range input.Images {
						message.Images = append(message.Images, t.Images[image])
					}
					for _, file := range input.Files {
						message.Files = append(message.Files, t.Files[file])
					}
					ui.Column().Key(inputIndex).Style(st.Width(st.Fill)).Children(func() {
						s.user(c, session, sess, &message, marks, actions)
					})
					if marks != nil {
						marks = afterInput(marks, input.User)
					}
				}
				end := len(blocks)
				latest := index == len(t.Segments)-1
				if !latest {
					end = t.Segments[index+1].From
				}
				if latest || end > segment.From {
					s.replyPart(c, t, blocks[segment.From:end], query, actions, index, latest, key, renderResult)
				}
			})
		}
	})
	return col
}

// user renders one original or consumed input with its own identity.
func (s *State) user(c *ui.Context, session string, sess *Session, t *Turn, marks func() searchMarks, actions Actions) {
	if t.User == "" && len(t.Images) == 0 && len(t.Files) == 0 {
		return
	}
	if isSystemParticipant(t) {
		s.systemParticipantMessage(c, session, sess, t, marks, actions)
		return
	}
	col := ui.Column().Key("user").Style(st.Gap(8))
	hover := ui.NewSignal(false)
	col.OnHover(hover.Set)
	over := hover.Get
	col.Children(func() {
		if t.ExternalSender != nil {
			externalSender(c, session, sess, t)
		}
		var fold userFold
		if t.Editing != nil {
			s.editor(c, session, t, actions)
		} else if t.User != "" {
			hl := bindInputMarks(c, t.User, marks)
			fold.key = "user-more-" + t.ID
			fold.open = s.inputExpanded(fold.key)
			text, shown, long := userMessage(c, t.User, hl, s.inputReferences(session, sess, t.ID), fold.open)
			fold.long = func() bool { return long() && !hl.revealed() }
			s.span(shown, text.ID(), 0, 14)
		}
		if len(t.Images) > 0 {
			s.inputThumbnails(c, t, true)
		}
		if len(t.Files) > 0 {
			ui.Row().Style(st.Justify(st.End)).Children(func() {
				ui.Column().Style(st.Width(bubbleMax)).Children(func() { s.files(c, "user-files", t.Files, actions) })
			})
		}
		s.userFooter(c, t, over, fold, actions)
	})
}

func isSystemParticipant(turn *Turn) bool {
	if turn == nil || turn.Origin == nil || turn.ExternalSender == nil {
		return false
	}
	id := strings.TrimSpace(turn.ExternalSender.ExternalID)
	return len(id) > len("system:") && strings.EqualFold(id[:len("system:")], "system:")
}

func systemParticipantIcon(extID string) *ui.SVG {
	id := strings.TrimSpace(extID)
	rest := ""
	if len(id) > len("system:") && strings.EqualFold(id[:len("system:")], "system:") {
		rest = id[len("system:"):]
	}
	kind, _, _ := strings.Cut(rest, ":")
	switch strings.ToLower(kind) {
	case "inbox":
		return icons.Inbox
	case "bell", "alert":
		return icons.Bell
	default:
		return icons.Bot
	}
}

func (s *State) turnReferences(session string, sess *Session, turn string) []Reference {
	if sess != nil && sess.References != nil {
		return sess.References[turn]
	}
	return s.references[session][turn]
}

func (s *State) systemParticipantMessage(c *ui.Context, session string, sess *Session, t *Turn, marks func() searchMarks, actions Actions) {
	p := theme.Of(c)
	size := textSize(c)
	name := markerExplicitLabel(c, t.Origin)
	if name == "" {
		name = strings.TrimSpace(t.ExternalSender.Name)
	}
	if name == "" {
		name = markerLabel(c, t.Origin)
	}
	channel := strings.TrimSpace(t.ExternalSender.Channel)
	accent := p.Primary
	col := ui.Column().Key("system-participant").Style(st.Width(st.Fill), st.Gap(6), st.Padding(10, 12), st.Radius(p.RadiusLg)).Style(st.Background(p.Background.Mix(accent, 0.05)), st.BorderWidth(1), st.BorderColor(accent.Alpha(0.14)))
	hover := ui.NewSignal(false)
	col.OnHover(hover.Set)
	over := hover.Get
	col.Children(func() {
		var fold userFold
		ui.Row().Key("head").Style(st.Width(st.Fill), st.Align(st.Center), st.Gap(8)).Children(func() {
			ui.Icon(systemParticipantIcon(t.ExternalSender.ExternalID)).Key("icon").Style(st.FontSize(15), st.TextColor(accent), st.Shrink(0))
			if name != "" {
				ui.Text(name).Key("name").Style(st.FontSize(size), st.TextColor(p.Foreground), st.SingleLine(true))
			}
			if channel != "" {
				kit.Tag(c, channel)
			}
			if !t.Sent.IsZero() {
				ui.Text(t.Sent.Format("15:04")).Key("time").Style(st.FontSize(kit.CaptionFont), st.TextColor(p.MutedForeground), st.SingleLine(true), st.Margin(0, 0, 0, st.AutoMargin))
			}
		})
		if t.User != "" {
			hl := bindInputMarks(c, t.User, marks)
			fold.key = "user-more-" + t.ID
			fold.open = s.inputExpanded(fold.key)
			line := size * userLeading
			limit := (collapsedLines + 0.5) * line
			shown := ui.Column().Key("text").Style(st.Width(st.Fill), st.MinWidth(0), st.Overflow(st.Clip))
			var body ui.Element
			shown.Children(func() {
				refs := s.inputReferences(session, sess, t.ID)
				body = inputText(c, t.User, hl, refs)
				body.Style(st.FontSize(size), st.LineHeight(userLeading), st.TextColor(p.Foreground)).Style(st.Width(st.Fill), st.MinWidth(0), st.Shrink(0))
			})
			sz := body.Size()
			long := func() bool { return sz.Get().Height > limit }
			hl.clip(body, shown, line, fold.open)

			fold.long = func() bool { return long() && !hl.revealed() }
			s.span(shown, body.ID(), 0, 0)
		}
		if len(t.Images) > 0 {
			s.inputThumbnails(c, t, false)
		}
		if len(t.Files) > 0 {
			ui.Column().Key("files").Style(st.Width(st.Fill), st.MinWidth(0)).Children(func() { s.files(c, "user-files", t.Files, actions) })
		}
		if t.User != "" {
			footerTurn := *t
			footerTurn.Sent = time.Time{}
			footerTurn.Controls.ReadOnly = true
			s.userFooterAligned(c, &footerTurn, over, fold, actions, true)
		}
	})
}

func externalSender(c *ui.Context, session string, sess *Session, turn *Turn) {
	sender := turn.ExternalSender
	name := strings.TrimSpace(sender.Name)
	row := ui.Row().Key("external-sender").Style(st.Width(st.Fill), st.Justify(st.End), st.Align(st.Center), st.Gap(6))
	row.Children(func() {
		avatar := func(face ui.ImageSource) {
			if face == nil && name == "" {
				return
			}
			ui.Row().Style(st.Size(24), st.Radius(12), st.Overflow(st.Clip), st.Align(st.Center), st.Justify(st.Center)).Style(st.Background(theme.Of(c).Muted)).Children(func() {
				if face != nil {
					ui.Image(func() ui.ImageSource { return face }).Fit(ui.Cover).Style(st.Size(st.Fill))
					return
				}
				r, _ := utf8.DecodeRuneInString(name)
				ui.Text(string(r)).Style(st.FontSize(kit.CaptionFont))
			})
		}
		url, id := sender.AvatarURL, turn.ID
		if len(url) >= 8 && strings.EqualFold(url[:8], "https://") && sess != nil && sess.Embed != nil && sess.ResolveImage != nil {
			if name == "" && sender.Channel == "" {
				// An avatar-only row needs a measurable host before it loads.
				row.Style(st.MinHeight(1))
			}
			visibleImage(row, func() ui.ImageSource {
				embed, ok := sess.Embed(session, id, url, name, true)
				if !ok || embed.Image == nil {
					return nil
				}
				return sess.ResolveImage(session, *embed.Image).Source
			}, avatar)
		} else {
			avatar(nil)
		}
		if name != "" {
			ui.Text(name).Style(st.FontSize(kit.RowFont))
		}
		if sender.Channel != "" {
			kit.Tag(c, sender.Channel)
		}
	})
}

// userFold is whether a user message folds: long when its text lays out in
// more lines than a collapsed message shows, open while the user expanded it
// (the disclosure key).
type userFold struct {
	key  string
	long func() bool
	open func() bool
}

// Input clipping and the footer share the same per-input disclosure.
// A guided turn can have several of these beside a single answer.
func (s *State) inputExpanded(key string) func() bool {
	if s.cache == nil || s.cache.mount == nil {
		return func() bool { return s.opened(key) }
	}
	revision := ui.NewSignal(uint64(0))
	s.cache.registerDisclosure(key, revision)
	return func() bool {
		revision.Get()
		return s.opened(key)
	}
}

// userMessage is the muted bubble on the right, in the package's user message
// colors, border and radius, with its corner art; marks, when set, are its
// text with the search's matches marked. Unless expanded, it shows the first
// collapsedLines lines of the text as it wraps at the bubble's width. It
// returns the text's paragraph, the box that shows it and whether the text
// lays out in more lines than a collapsed bubble shows.
func userMessage(c *ui.Context, text string, marks inputMarks, references []Reference, expanded func() bool) (body, shown ui.Element, long func() bool) {
	size := textSize(c)
	// Every line is at least the leading high, and system fonts reach no
	// higher at 1.6 ems: half a line past the collapsed ones is a line more.
	line := size * userLeading
	limit := (collapsedLines + 0.5) * line
	ui.Row().Style(st.Justify(st.End)).Children(func() {
		// The text keeps the bubble's sides as its padding, and the bubble its
		// top and bottom, so the clip ends at a line.
		bubble(c, ui.Column().Key("bubble").Style(st.Padding(9, 0), st.MaxWidth(bubbleMax))).Children(func() {
			shown = ui.Column().Key("text").Style(st.Overflow(st.Clip))
			shown.Children(func() {
				body = inputText(c, text, marks, references)
				body.Style(st.FontSize(size), st.LineHeight(userLeading), st.PaddingX(14)).Style(st.Shrink(0))
			})
		})
	})
	// Measure at most one line past the visible clip. Only the footer
	// subscribes to the line count, leaving the selection owner intact.
	sz := body.Size()
	long = func() bool { return sz.Get().Height > limit }
	marks.clip(body, shown, line, expanded)

	return body, shown, long
}

// bubble gives b the user message's look: the theme's colors, border, radius
// and corner art.
func bubble(c *ui.Context, b ui.Element) ui.Element {
	p := theme.Of(c)
	// A step lighter than the muted surface on a dark page, so the message
	// stands apart from the replies around it.
	fill := p.Muted
	if p.Dark {
		fill = fill.Mix(kit.Opaque(p.Foreground), userLift)
	}
	b.Style(st.Radius(p.RadiusLg*1.5), st.Background(kit.Veil(c, fill))).Style(st.TextColor(p.Foreground))
	v := p.Variant
	if v == nil {
		return b
	}
	if m, ok := v.Messages["user"]; ok {
		b.Style(st.Background(kit.Veil(c, m.Background.Or(p.Muted))), st.TextColor(m.Foreground.Or(p.Foreground)))
		if m.Radius != nil {
			b.Style(st.Radius(*m.Radius))
		}
		if m.BorderWidth > 0 {
			b.Style(st.BorderWidth(m.BorderWidth), st.BorderColor(m.Border.Or(p.Border)))
		}
	}
	if v.Asset("message.user.top_left") != nil || v.Asset("message.user.bottom_right") != nil {
		b.Draw(func(pt *ui.Painter, r ui.Rect) { kit.Corners(pt, r, v, "message.user") })
	}
	return b
}

// messageTheme scales the caller-owned Markdown theme without changing Kit's
// shared theme. MyGo invalidates retained text geometry when this value changes.
func (s *State) messageTheme(c *ui.Context) {
	base, size := kit.MarkdownTheme(c, kit.Chat), textSize(c)
	if s.mdBase == base && s.mdSize == size {
		return
	}
	copy := *base
	copy.FontSize = size
	s.md.Theme = &copy
	s.mdBase = base
	s.mdSize = size
}

// StatusKey is the run's status label (frame::status).
func StatusKey(st RunStatus) string {
	switch st {
	case Queued:
		return "turn_queued"
	case Running:
		return "chat_running"
	case Stopping:
		return "chat_stopping"
	case Continued:
		return "turn_continued"
	case Cancelled:
		return "turn_cancelled"
	case Interrupted:
		return "chat_interrupted"
	case Failed:
		return "turn_failed"
	case Unsynced:
		return "chat_status_unsynced"
	}
	return "turn_completed"
}

// Elapsed formats a run's time as the reference does: 9s, 1m05s, 1h02m05s.
func Elapsed(d time.Duration) string {
	s := int(d / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh%02dm%02ds", s/3600, s/60%60, s%60)
}

// reply is the assistant's message: a header with the run's status over a
// separator, the work region folded under it, the answer, and the footer once
// the run ends.
func (s *State) reply(c *ui.Context, t *Turn, mark string, actions Actions) {
	s.replyPart(c, t, cited(t.Reply.Blocks, t.Reply.Citations), func() string { return mark }, actions, 0, true, t.ID, nil)
}

func (s *State) drawSpeakerAvatar(c *ui.Context, speaker, speakerRole string, size float32) bool {
	if s.SpeakerRoleAvatar != nil {
		return s.SpeakerRoleAvatar(c, speaker, speakerRole, size)
	}
	return s.SpeakerAvatar != nil && s.SpeakerAvatar(c, speaker, size)
}

func (s *State) replyAvatar(c *ui.Context, name, role string, size float32) {
	draw := func() {
		if !s.drawSpeakerAvatar(c, name, role, size) {
			kit.BeamAvatar(c, name, size)
		}
	}
	if s.cache == nil || s.cache.mount == nil || s.cache.mount.slot == s.cache.mount.id {
		draw()
		return
	}
	m := s.cache.mount
	if _, local := m.actions.(dockedDetails); !local && s.cache.binding == nil && s.cache.published == nil {
		draw()
		return
	}
	motion := kit.BotMotionOf(c)
	// The catalog can change while this panel keeps the same speaker and reply.
	catalog := ui.NewMemo(func() uint64 {
		m.revision.Get()
		if feed, ok := m.actions.(dockedFeed); ok {
			_, v := feed.DockedTextGeneration()
			return v
		}
		return 0
	})
	ui.Dynamic(func() { catalog.Get(); kit.WithBotMotion(c, motion, draw) })
}

func (s *State) replyHeader(c *ui.Context, partStatus RunStatus, speaker, workKey string, latest, hasWork, workOpen bool, elapsed time.Duration, shimmer func() bool) {
	p, size := theme.Of(c), textSize(c)
	label := i18n.T(c, StatusKey(partStatus))
	// A quiet line: the speaker name stays crisp and static, while
	// the status and work disclosure sit beside it as a quiet pill.
	statusText := func() {
		row := ui.Row().Style(st.Gap(6), st.Shrink(1), st.MinWidth(0), st.Align(st.Center))
		if latest && (partStatus == Failed || partStatus == Interrupted) {
			row.Style(st.TextColor(p.Danger))
		}
		row.Children(func() {
			ui.Show(shimmer, func() { kit.Shimmer(c, label, size, p.MutedForeground) }, func() { ui.Text(label).Style(st.FontSize(size), st.SingleLine(true)) })
			if latest {
				var clock func() string
				if s.cache != nil {
					clock = s.cache.elapsed
				}
				if clock != nil {
					ui.Show(func() bool { return clock() != "" }, func() { ui.Text(clock).Style(st.FontSize(size), st.FontFeatures("tnum"), st.SingleLine(true)) })
				} else if elapsed > 0 {
					ui.Text(Elapsed(elapsed)).Style(st.FontSize(size), st.FontFeatures("tnum"), st.SingleLine(true))
				}
			}
		})
	}
	ui.Row().Style(st.Height(rowHeight(size)), st.Gap(8), st.Align(st.Center)).Children(func() {
		if speaker != "" {
			ui.Text(speaker).Style(st.FontSize(size), st.SingleLine(true), st.Shrink(1), st.MinWidth(0)).Style(st.TextColor(p.Foreground))
		}
		if !hasWork {
			ui.Row().Style(st.Align(st.Center), st.TextColor(p.SecondaryInk())).Children(statusText)
		} else {
			b := ui.ButtonBase().Key("work").Label(label).Style(st.Height(rowHeight(size)), st.MaxWidth(st.Percent(100))).Style(st.Gap(4), st.Justify(st.Start), st.Align(st.Center)).Expanded(workOpen).Style(st.Cursor(st.CursorPointer), st.TextColor(p.SecondaryInk()))
			b.Style(st.Hover(st.TextColor(p.Foreground)), st.FocusVisible(st.TextColor(p.Foreground)))
			session := s.renderSession
			b.Children(func() {
				statusText()
				chevron := icons.ChevronRight
				if workOpen {
					chevron = icons.ChevronDown
				}
				ui.Icon(chevron).Style(st.FontSize(rowIcon(size)-2), st.Shrink(0))
			}).OnClick(func() { s.setWork(session, workKey, !workOpen) })
		}
	})
}

func (s *State) replyPart(c *ui.Context, t *Turn, blocks []Block, query func() string, actions Actions, segment int, latest bool, key string, renderResult func(*ui.Context)) {
	if s.cache != nil && s.cache.binding != nil {
		s.cache.binding.part(c, key, segment, latest)
		return
	}
	r := &t.Reply
	partStatus := r.Status
	if !latest {
		partStatus = Completed
	}
	workKey := "work-" + key
	workOpen, chosen := s.work[workKey]
	if !chosen {
		// Every part's work stays open until the run completes, the parts
		// before consumed guidance included, so the reply the user steered
		// from remains readable; then all of them fold. A run that ended
		// without completing keeps them open to show where it stopped.
		workOpen = r.Status != Completed
	}
	var localWork func() bool
	if s.cache != nil && s.cache.boundWork && AnswerFrom(blocks) > 0 {
		localWork = s.cache.workOpen(workKey, r.Status != Completed)
		workOpen = false
	}
	// A reply one team or role gave reads as its message: its avatar in a
	// gutter, its name leading the status line, no rule under it, and the
	// answer's text without its own name. When a Bot or group conversation
	// supplies a default speaker and no per-block speaker was captured, fall
	// back to that default participant so every reply has an avatar and name.
	// A plain conversation (SpeakersOff) drops the single speaker's name and
	// keeps the status line alone, with no rule under it either.
	stripSpeaker, role := replySpeaker(blocks)
	identity := speakerIdentity(blocks, stripSpeaker, role, s.speakers, s.defaultSpeaker)
	speaker := identity.name
	render := func() {
		col := ui.Column().Key("reply")
		var parts replySections
		if len(blocks) > 0 {
			cache := &replyPartitionCache{}
			if s.cache != nil {
				if saved := s.cache.parts[key]; saved != nil {
					cache = saved
				} else {
					s.cache.parts[key] = cache
				}
			}
			parts = cache.partition(blocks, stripSpeaker, workOpen)
		}
		workText, answerText := replyTextKeys(key, blocks, stripSpeaker)
		active := r.Status.Active()
		live := latest && active && r.Status != Unsynced
		if live && workOpen && len(parts.answer)+len(parts.failures) == 0 && s.cache != nil && s.cache.stream != nil {
			_, calls := toolTail(parts.work)
			s.cache.stream.bindTools(calls)
		}
		phaseVisible := live && showPhase(r, parts)
		// Once a reply has started, model work can continue between visible tool
		// calls. Keep that state at the end of the answer instead of leaving the
		// transcript looking idle after its last streamed text.
		trailingModelLine := live && (r.Phase == PhaseNone || r.Phase == Thinking) && len(parts.answer) > 0 && !parts.runningToolVisible()
		shimmerTools := r.Status == Running || r.Status == Stopping
		gap := func(work bool) st.Attr {
			if work {
				return st.Gap(workGap)
			}
			return st.Gap(8)
		}
		var folded *ui.Memo[bool]
		if cache := s.cache; cache != nil && cache.published != nil && !workOpen && len(t.Segments) == 0 {
			// The first live page can add folded tools above the same
			// answer. Keep its Markdown, selection and footer mounted.
			published := cache.published
			folded = ui.NewMemo(func() bool {
				published.Get()
				i := cache.index()
				return i >= 0 && AnswerFrom(cache.mount.turns[i].Reply.Blocks) > 0
			})
			col.Style(st.Dynamic(func() st.Attr { return gap(folded.Get()) }))
		} else {
			col.Style(gap(parts.hasWork))
		}
		hover := ui.NewSignal(false)
		col.OnHover(hover.Set)
		over := hover.Get
		col.Children(func() {
			// The header: the status, its time, and the work region's trigger.
			// Every part keeps it, so a reply answered before consumed guidance
			// still reads as its own reply and its work can be folded.
			{
				ui.Column().Style(st.Gap(replyHeaderGap)).Children(func() {
					shimmer := func() bool { return live && r.Phase == ExecutingTool && !parts.runningToolVisible() }
					if live && r.Phase == ExecutingTool && s.cache != nil && s.cache.stream != nil && s.cache.stream.tools != nil {
						busy := s.cache.stream.tools.running
						shimmer = func() bool { return !busy.Get() }
					}
					if localWork != nil {
						scope := s.contentScope()
						ui.Dynamic(func() {
							scope(func() {
								s.replyHeader(c, partStatus, speaker, workKey, latest, parts.hasWork, localWork(), r.Elapsed, shimmer)
							})
						})
						b := &replyBinding{mount: s.cache.mount, cache: s.cache, id: t.ID, status: r.Status}
						b.historyWork(c, key, segment, localWork)
					} else if folded != nil {
						s.cache.bindDisclosure(workKey)
						scope := s.contentScope()
						ui.Dynamic(func() {
							scope(func() {
								s.replyHeader(c, partStatus, speaker, workKey, latest, folded.Get(), false, r.Elapsed, shimmer)
							})
						})
					} else {
						if parts.hasWork {
							s.cache.bindDisclosure(workKey)
						}
						s.replyHeader(c, partStatus, speaker, workKey, latest, parts.hasWork, workOpen, r.Elapsed, shimmer)
					}
					if phaseVisible && r.Phase != Compacting {
						phaseRow(c, r, t.ID, actions)
					}
					if parts.hasWork && workOpen {
						ui.Column().Key("work-body").Style(st.Gap(workGap)).Children(func() {
							s.blocks(c, workKey, parts.work, live && len(parts.answer) == 0 && len(parts.failures) == 0, shimmerTools, false, r.Phase, actions, workText...)
						})
					}
				})
			}
			if len(parts.answer) > 0 {
				ui.Column().Key("answer").Style(st.Gap(workGap)).Children(func() {
					if s.cache != nil && s.cache.pagedAnswer != nil {
						s.historyAnswer(c, key, query, actions)
						return
					}
					walkBlocks(key, parts.answer, answerText, s.resolveVideo != nil, func(item blockItem) {
						s.drawBlock(c, key, item, live, shimmerTools, r.Status == Completed, r.Phase, actions, nil, query)
					})
				})
				if trailingModelLine {
					phaseRow(c, r, t.ID, actions)
				}
			}
			if latest && !active && !s.hideTurnChanges {
				s.changes(c, t.ID, r.Changes, actions)
			}
			if len(parts.failures) > 0 {
				ui.Column().Key("errors").Style(st.Gap(workGap)).Children(func() {
					s.blocks(c, key+"-errors", parts.failures, false, false, false, PhaseNone, actions)
				})
			}
			if latest && renderResult != nil {
				renderResult(c)
			}
			// Compaction follows all output, even when the work region is folded.
			if phaseVisible && r.Phase == Compacting {
				if s.cache != nil && s.cache.phaseElapsed != nil {
					clock := s.cache.phaseElapsed
					ui.Dynamic(func() {
						phase := *r
						phase.PhaseElapsed = clock()
						phaseRow(c, &phase, t.ID, actions)
					})
				} else {
					phaseRow(c, r, t.ID, actions)
				}
			}
			if latest && !active {
				s.footer(c, t, over, actions)
			}
		})
	}
	s.speakerReply(c, identity, latest, r.Status, render)
}

// The list owns only the inserted prefix. Count from the stable end of
// the completed answer so selection and decoded image readers survive.
func (s *State) historyAnswer(c *ui.Context, key string, query func() string, actions Actions) {
	cache, scope := s.cache, s.contentScope()
	count := cache.pagedAnswer
	ui.For(func() []int {
		keys := make([]int, count())
		for i := range keys {
			keys[i] = len(keys) - i
		}
		return keys
	}, func(n int) int { return n }, func(n int) {
		ui.Dynamic(func() {
			scope(func() {
				cache.mount.withSession(func() {
					i := ui.Untrack(cache.index)
					if i < 0 {
						return
					}
					blocks := cache.mount.turns[i].Reply.Blocks
					if n > len(blocks) {
						return
					}
					b := blocks[len(blocks)-n]
					b.Images = slices.Clone(b.Images)
					id := fmt.Sprintf("%s-history-%d", key, n)
					item := blockItem{key: id, motionKey: id, b: b, last: n == 1}
					spans := s.spans
					s.spans = nil
					defer func() { s.spans = spans }()
					var readText func() blockText
					if n == len(blocks) && b.Kind == TextBlock && cache.mount.turns[i].User == "" {
						// Older text can join this block until a different block
						// is prepended. Its key still counts from the stable end.
						readText = func() blockText {
							cache.mount.revision.Get()
							if i := cache.index(); i >= 0 {
								current := cache.mount.turns[i].Reply.Blocks
								if len(current) >= n {
									return blockText{text: current[len(current)-n].Text}
								}
							}
							return blockText{}
						}
					}
					s.drawBlock(c, key, item, false, false, true, PhaseNone, actions, readText, query)
				})
			})
		})
	})
}

type replyIdentity struct {
	name, role string
	fallback   bool
}

func speakerIdentity(blocks []Block, speaker, role string, mode SpeakerMode, fallback string) replyIdentity {
	if speaker != "" && mode != SpeakersOff {
		return replyIdentity{name: speaker, role: role}
	}
	if speaker == "" && mode == SpeakersAlways && fallback != "" && !hasAnySpeaker(blocks) {
		return replyIdentity{name: fallback, fallback: true}
	}
	return replyIdentity{}
}

func (s *State) speakerReply(c *ui.Context, who replyIdentity, latest bool, status RunStatus, render func()) {
	speaker := who.name
	if speaker == "" {
		render()
		return
	}
	// The avatar is a step smaller than the status line beside it, and its
	// body starts where the speaker's name does.
	size := textSize(c)
	avatar := rowHeight(size)
	replying := latest && status.Active() && status != Unsynced
	motion := kit.BotIdle
	if replying {
		motion = kit.BotWorking
	}
	ui.Row().Key("speaker-reply").Style(st.Width(st.Fill), st.Gap(8), st.Align(st.Start)).Children(func() {
		ui.Row().Key("speaker-avatar").Style(st.Size(avatar), st.Shrink(0), st.Align(st.Center), st.Justify(st.Center)).Style(st.Margin(max(0, (rowHeight(size)-avatar)/2), 0, 0, 0)).Children(func() {
			kit.WithBotMotion(c, motion, func() {
				if who.fallback && s.defaultSpeakerAvatar != nil {
					s.defaultSpeakerAvatar(c, avatar)
				} else {
					s.replyAvatar(c, speaker, who.role, avatar)
				}
			})
		})
		ui.Column().Key("speaker-body").Style(st.Grow(1), st.Shrink(1), st.MinWidth(0)).Children(render)
	})
}

// A tool can move an earlier answer into the work fold. Use the original
// text block's position and source, not its new position in either section.
func replyTextKeys(part string, blocks []Block, stripSpeaker string) (workKeys, answerKeys []string) {
	start := AnswerFrom(blocks)
	for i, b := range blocks {
		if b.Kind != TextBlock || strings.TrimSpace(b.Text) == "" {
			continue
		}
		key := fmt.Sprintf("text/%s/%d/%s", part, i, b.SourceTurn)
		if i < start && (b.Label == "" || b.Label == stripSpeaker) {
			workKeys = append(workKeys, key)
		} else {
			answerKeys = append(answerKeys, key)
		}
	}
	return
}

// MyGo reshapes an open Markdown paragraph for each distinct source. Batch
// rapid appends to longer replies without delaying short, slow or final text.
const streamPreviewInterval = 80 * time.Millisecond

type streamPreview struct {
	revealed string
	shown    string
	next     time.Time
}

type blockText struct {
	text      string
	streaming bool
}

func (s *State) streamSource(c *ui.Context, key string, src string, streaming bool) func() string {
	if s.cache == nil {
		return func() string { return src }
	}
	var live func() blockText
	if v := s.cache.stream; v != nil && !v.bound && v.text.Peek() == src {
		v.bound = true
		live = func() blockText { return blockText{v.text.Get(), streaming} }
	}
	return s.previewSource(c, key, blockText{src, streaming}, live)
}

func (s *State) previewSource(c *ui.Context, key string, initial blockText, live func() blockText) func() string {
	p := s.cache.previews[key]
	if p == nil {
		p = &streamPreview{}
		s.cache.previews[key] = p
	}
	var output *ui.Signal[string]
	preview := func(next blockText) string {
		src := next.text
		if !next.streaming || len(src) < 1024 {
			p.shown, p.next = "", time.Time{}
			return src
		}
		now := c.Now()
		if p.shown != "" && now.Before(p.next) && strings.HasPrefix(src, p.shown) {
			if src != p.shown {
				ui.OnCleanup(c.After(p.next.Sub(now), func() {
					p.shown, p.next = src, c.Now().Add(streamPreviewInterval)
					output.Set(src)
				}))
			}
			return p.shown
		}
		p.shown, p.next = src, now.Add(streamPreviewInterval)
		return src
	}
	if live == nil {
		// A projected block has no signal to watch. Its row owns any timer.
		output = ui.NewSignal(preview(initial))
	} else {
		output = ui.NewSignal(p.shown)
		// Each append cancels the previous apply's timer before scheduling another.
		ui.Watch(live, func(next, _ blockText) { output.Set(preview(next)) })
	}
	return output.Get
}

// replySpeaker is the one speaker a reply's text all names, "" for a plain
// reply or one where several members answer in turn (each text then keeps
// its own header).
func replySpeaker(blocks []Block) (string, string) {
	speaker, role := "", ""
	for _, b := range blocks {
		if b.Kind != TextBlock {
			continue
		}
		if b.Label == "" || speaker != "" && (b.Label != speaker || b.SpeakerRole != role) {
			return "", ""
		}
		speaker, role = b.Label, b.SpeakerRole
	}
	return speaker, role
}

func hasAnySpeaker(blocks []Block) bool {
	for _, b := range blocks {
		if b.Kind == TextBlock && b.Label != "" {
			return true
		}
	}
	return false
}

// withoutSpeaker copies blocks with speaker's name taken off its text: the
// reply's header carries it.
func withoutSpeaker(blocks []Block, speaker string) []Block {
	out := slices.Clone(blocks)
	for i := range out {
		if out[i].Kind == TextBlock && out[i].Label == speaker {
			out[i].Label = ""
		}
	}
	return out
}

// speaker heads an addressed reply's text (a group's or a team's member):
// its avatar and its name, so who answered reads at a glance. A plain
// conversation's replies have no speaker and no header.
func (s *State) speaker(c *ui.Context, name, role string, size float32) {
	p := theme.Of(c)
	avatar := rowHeight(size)
	ui.Row().Key("speaker").Style(st.Gap(8), st.Align(st.Center), st.Margin(0, 0, 6, 0)).Children(func() {
		ui.Row().Key("avatar").Style(st.Size(avatar), st.Shrink(0), st.Align(st.Center), st.Justify(st.Center)).Children(func() {
			s.replyAvatar(c, name, role, avatar)
		})
		ui.Text(name).Style(st.FontSize(size), st.SingleLine(true), st.Shrink(1), st.MinWidth(0)).Style(st.TextColor(p.Foreground))
	})
}

// blocks builds blocks in transcript order. Adjacent tool blocks read as one
// run: a standalone call (a subagent's spawn) starts a block of its own, yet
// it still links to, and in concise display merges with, the calls beside
// it. A run keeps its first block's key, so the blocks after it stay put.
func (s *State) blocks(c *ui.Context, turn string, blocks []Block, continuing, shimmerTools, deliverLinks bool, phase Phase, actions Actions, textKeys ...string) {
	walkBlocks(turn, blocks, textKeys, s.resolveVideo != nil, func(item blockItem) {
		s.drawBlock(c, turn, item, continuing, shimmerTools, deliverLinks, phase, actions, nil, nil)
	})
}

type blockItem struct {
	key, motionKey string
	b              Block
	videos, last   bool
}

func walkBlocks(turn string, blocks []Block, textKeys []string, allowVideo bool, visit func(blockItem)) {
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		key := fmt.Sprintf("%s-%d", turn, i)
		if b.Kind == ToolsBlock && i+1 < len(blocks) && blocks[i+1].Kind == ToolsBlock {
			b.Calls = slices.Clone(b.Calls)
			for i+1 < len(blocks) && blocks[i+1].Kind == ToolsBlock {
				i++
				b.Calls = append(b.Calls, blocks[i].Calls...)
			}
		}
		videos := allowVideo && videoBlock(b)
		if videos && i+1 < len(blocks) && videoBlock(blocks[i+1]) {
			b.Files = slices.Clone(b.Files)
			for i+1 < len(blocks) && videoBlock(blocks[i+1]) {
				i++
				b.Files = append(b.Files, blocks[i].Files...)
			}
		}
		last := i == len(blocks)-1
		motionKey := key
		if b.Kind == TextBlock && len(textKeys) > 0 {
			motionKey, textKeys = textKeys[0], textKeys[1:]
		}
		visit(blockItem{key, motionKey, b, videos, last})
	}
}

func (s *State) drawBlock(c *ui.Context, turn string, item blockItem, continuing, shimmerTools, deliverLinks bool, phase Phase, actions Actions, readText func() blockText, query func() string) {
	p, size := theme.Of(c), textSize(c)
	key, motionKey, b, videos, last := item.key, item.motionKey, item.b, item.videos, item.last
	row := ui.Column().Key(key)
	if s.cache == nil || s.cache.enterBlock(motionKey, b.Kind) {
		row.Style(blockEnter)
	}
	row.Children(func() {
		switch b.Kind {
		case TextBlock:
			if b.Label != "" {
				s.speaker(c, b.Label, b.SpeakerRole, size)
			}
			streaming := func() bool { return continuing && last && phase == Generating }
			var preview *streamPreview
			text := func() string { return b.Text }
			if readText != nil {
				streaming = ui.NewMemo(func() bool { return readText().streaming }).Get
				text = s.previewSource(c, motionKey, blockText{}, readText)
				preview = s.cache.previews[motionKey]
			} else if continuing && last {
				text = s.streamSource(c, motionKey, b.Text, streaming())
				if s.cache != nil {
					preview = s.cache.previews[motionKey]
				}
			}
			// Apply marks to the displayed text only. A changed query must not
			// restart streaming, replace the row or touch sibling tools.
			if query != nil {
				source := text
				text = ui.NewMemo(func() string {
					src, q := source(), query()
					if q == "" || !strings.Contains(strings.ToLower(src), strings.ToLower(strings.TrimSpace(q))) {
						return src
					}
					return Mark(src, q)
				}).Get
			}
			// A complete image may be the subject of a pending question, even
			// after another tool moves this paragraph into the work section.
			policy := imageEmbeds
			if deliverLinks {
				policy = allEmbeds
			}
			s.span(s.replyMarkdownStream(c, row, b.SourceTurn, text, streaming, func() replyEmbeds { return policy }, preview), 0, 0, 0)
		case ReasoningBlock:
			if s.CompactDisplay {
				return
			}
			head := Call{Label: i18n.T(c, "turn_reasoning"), Icon: "bot", Running: continuing && last && phase == Thinking}
			s.disclosure(c, "reasoning-"+key, func(h *toolHeading) { h.summary(c, head) }, 4, 8, func() {
				scrollBox := ui.ScrollView().Key("reasoning-scroll").Style(st.MaxHeight(160))
				scroll := ui.NewScrollState()
				scrollBox.TrackScroll(scroll)
				ui.Effect(func() { kit.ScrollFadeMask(scrollBox, scroll.Y(), scroll.MaxY(), 120, 0.12) })
				scrollBox.Children(func() {
					ui.Text(b.Text).Style(st.FontSize(size), st.LineHeight(1.55), st.TextColor(p.MutedForeground))
				})
			})
		case ToolsBlock:
			if continuing && last && s.cache != nil && s.cache.stream != nil {
				if run := s.cache.stream.tools; run != nil && len(b.Calls) > 0 && b.Calls[0].ID == run.first {
					s.liveTools(c, run, shimmerTools)
					return
				}
			}
			s.tools(c, b.Calls, shimmerTools)
		case QuestionBlock:
			s.question(c, b.Question)
		case ChildrenBlock:
			s.children(c, b.Children, actions)
		case ProgressBlock:
			s.steps(c, key, b.Steps, continuing)
		case ImagesBlock:
			s.thumbnails(c, "images", b.Images, false)
		case FilesBlock:
			if videos {
				s.videoRow(c, b.Files, actions)
			} else {
				s.files(c, "files", b.Files, actions)
			}
		case SearchBlock:
			s.grounding(c, key, b)
		case RetryBlock:
			if b.Retry != nil {
				view := retryView{*b.Retry, continuing && last && phase == AwaitingResponse}
				s.retry(c, key, view.Detail != "", func() retryView { return view })
			}
		case VisualBlock:
			visual(c, "visual", b.Visual)
		case CompactionBlock:
			s.compaction(c, &Turn{ID: turn + "-" + b.Label, Compaction: &Compaction{State: Compacted, Summary: b.Text}})
		case ScreenWaitBlock:
			ui.Text(i18n.T(c, "chat_screen_wait", "owner", b.Text)).Key("screen-wait").Style(st.FontSize(kit.RowFont), st.TextColor(p.MutedForeground))
		case LimitBlock:
			// Label names another runtime limit; none is the output limit.
			label := "chat_output_limit"
			if b.Label != "" {
				label = b.Label
			}
			plain(c, "limit-"+key, Call{Label: i18n.T(c, label), Icon: "triangle-alert", Warning: true})
		case ErrorBlock:
			s.diagnostic(c, &Diagnostic{Title: b.Label, Fields: b.Fields, Detail: b.Text, RecoveryHint: b.RecoveryHint})
		}
	})
}

func modelPhase(ph Phase) bool {
	return ph == PhaseNone || ph == Thinking || ph == AwaitingResponse || ph == Generating
}

// Report the parent's current phase, not the last activity in its
// history. A background child has its own status independent of the parent.
func showPhase(r *Reply, parts replySections) bool {
	if r.Status == Stopping || r.Phase == WaitingUser || r.Phase == ExecutingTool {
		return false
	}
	if r.Phase == WaitingController {
		return true
	}
	// The model's own progress shows only until the reply's first output:
	// between later steps the row would flash for a moment at each one.
	// Compaction and waiting on children remain distinct states.
	if modelPhase(r.Phase) && r.Status == Running &&
		(parts.hasWork || len(parts.answer)+len(parts.failures) > 0) {
		return false
	}
	if len(parts.work) > 0 && parts.endsInRetry && (r.Phase == AwaitingResponse || r.Phase == PhaseNone) && r.Status == Running {
		return false
	}
	// A committed reply or dismissed question remains visible after its draft
	// disappears and before the run's next status arrives.
	if r.Status == Running && (r.Phase == AwaitingResponse || r.Phase == PhaseNone || r.Phase == Thinking) && len(parts.answer) > 0 {
		last := parts.answer[len(parts.answer)-1]
		switch last.Kind {
		case TextBlock, ImagesBlock, FilesBlock, VisualBlock, LimitBlock:
			return false
		case QuestionBlock:
			if q := last.Question; q != nil && q.State != QuestionAnswered && q.State != QuestionAccepted {
				return false
			}
		}
	}
	visibleTail := parts.answer
	if len(visibleTail) == 0 && len(parts.failures) == 0 {
		visibleTail = parts.work
	}
	if n := len(visibleTail); n > 0 {
		last := visibleTail[n-1]
		if (last.Kind == TextBlock && r.Phase == Generating || last.Kind == ReasoningBlock && r.Phase == Thinking) && last.Text != "" {
			return false
		}
		// The latest call's own sweep already shows the model being awaited;
		// the task's progress card below it does not count as later output.
		for i := n - 1; i >= 0; i-- {
			if b := visibleTail[i]; b.Kind != ProgressBlock {
				if b.Kind == ToolsBlock && len(b.Calls) > 0 && awaitingModel(b.Calls[len(b.Calls)-1]) {
					return false
				}
				break
			}
		}
	}
	for _, blocks := range [][]Block{parts.work, parts.answer} {
		for _, b := range blocks {
			for _, call := range b.Calls {
				if call.Pending || call.Running {
					return false
				}
			}
			if b.Question != nil && b.Question.State == QuestionPending {
				return false
			}
		}
	}
	return true
}

// phaseRow draws the indicator and label together in either placement.
func phaseRow(c *ui.Context, r *Reply, turn string, actions Actions) {
	p := theme.Of(c)
	var label string
	switch r.Phase {
	case Generating:
		label = i18n.T(c, "turn_generating")
	case AwaitingResponse:
		label = i18n.T(c, "turn_awaiting_response")
	case Compacting:
		label = i18n.T(c, "turn_compacting")
		if r.PhaseElapsed >= time.Second {
			label += " " + Elapsed(r.PhaseElapsed)
		}
	case WaitingChildren:
		if r.Waiting == 1 {
			label = i18n.T(c, "turn_waiting_child")
		} else {
			label = i18n.T(c, "turn_waiting_children", "count", r.Waiting)
		}
	case WaitingController:
		label = i18n.T(c, "turn_waiting_controller")
	default:
		label = i18n.T(c, "turn_thinking")
	}
	mark := Indicator(r.Phase)
	// A run queued behind another has no phase yet: it waits.
	if r.Status == Queued {
		mark = kit.Waiting
	}
	// One band across the row, past the indicator.
	sw := &kit.Sweep{}
	size := textSize(c)
	row := ui.Row().Key("phase").Style(st.Gap(8), st.Height(rowHeight(size)), st.Align(st.Center), st.MinWidth(0)).Style(st.Shrink(1))
	row.Children(func() {
		kit.Indicator(c, mark, rowIcon(size))
		if r.Status == Queued { // The status already names the queue.
			return
		}
		// Laid out as the sweep draws it (kit.Sweep.Text): a RichText.
		span := ui.Span{Text: label, Style: st.Of(st.FontSize(size), st.TextColor(p.MutedForeground))}
		sw.Text(c, levelSpan(c, ui.Spans([]ui.Span{span}).Style(st.SingleLine(true), st.Ellipsis("…"), st.Shrink(1), st.MinWidth(0)), span, size, false), span)
		if r.Phase == WaitingController && r.LoginRecovery {
			kit.Secondary(c, i18n.T(c, "controller_login_restore")).
				OnClick(func() { actions.ResumeLogin(turn) })
		}
	})
	sw.Frame(row)
}

// Indicator is the thinking indicator's mark for a phase (ui/thinking
// state): searching while it thinks or waits, composing while it writes,
// working while children run, the still mark otherwise.
func Indicator(ph Phase) kit.Thinking {
	switch ph {
	case Thinking, AwaitingResponse, PhaseNone:
		return kit.Searching
	case Generating:
		return kit.Composing
	case WaitingChildren:
		return kit.Working
	}
	return kit.Breathing
}
