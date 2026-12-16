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

	userLeading    = 1.6 // the user message's line height, in ems
	collapsedLines = 5   // the lines a long user message shows until expanded
)

// State is the transcript's UI state: a list state per conversation, so
// each keeps its place, the disclosures opened and view-only mention bindings.
// Canonical conversation data remains in Client.
type State struct {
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
	boundLists           []*transcriptList
	spareBindings        []transcriptBindings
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
	presses              map[string]*press  // the pointer's button over each conversation's transcript
	spans                []textSpan         // the turn being built's text boxes, for its selection pill
	area                 map[string]ui.Rect // each conversation's list above its dock: what shows of it
	docks                map[string]*dock   // what floats over each conversation's end (Docked)
	recentDocks          []dockSize         // measurements only, newest first
	md                   markdown.Options   // the replies' (kit.Markdown fills the rest)
	mdBase               *markdown.Theme
	mdSize               float32
	views                map[string]*Viewer // the image viewer of each conversation
	edits                map[string]*edit   // the open message editor of each conversation
	rewind               string             // the turn whose rewind waits to be confirmed
	rewindOf             string             // the conversation it is of
	reading              string             // the turn read aloud
	finds                map[string]*search // the search bar of each conversation
	navigated            *transcriptList    // the transcript built last, when it has a rail not built yet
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
	Color          ui.Color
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
	s.followDefault(c, link)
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
		s.followDefault(c, link)
		return false
	}
	return s.follow(c, session, link)
}

func (s *State) followDefault(c *ui.Context, link string) {
	switch {
	case strings.HasPrefix(link, "#"):
		// OnLink takes every link, so a heading link scrolls here.
		s.md.Anchor = strings.TrimPrefix(link, "#")
		s.md.AnchorVersion++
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
	return &State{lists: map[string]*transcriptList{}, open: map[string]bool{}, work: map[string]bool{}, built: map[string]bool{}, area: map[string]ui.Rect{}, docks: map[string]*dock{}}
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
	if l := s.navigated; l != nil {
		s.navigated = nil
		if l.nav == nil {
			l.nav = &navigation{}
		}
		l.nav.view(c, l)
	}
}

// pressOf returns the press tracker of a conversation: two transcripts on
// screen each watch their own pane.
func (s *State) pressOf(id string) *press {
	p := s.presses[id]
	if p == nil {
		p = &press{}
		if s.presses == nil {
			s.presses = map[string]*press{}
		}
		s.presses[id] = p
	}
	return p
}

// viewOf returns the image viewer of a conversation, so the transcript
// that opened it builds it and takes its actions.
func (s *State) viewOf(id string) *Viewer {
	v := s.views[id]
	if v == nil {
		v = &Viewer{}
		if s.views == nil {
			s.views = map[string]*Viewer{}
		}
		s.views[id] = v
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

type dock struct {
	c            *ui.Context
	state        *State
	key          dockKey
	showLoaderAt time.Time
	reserve      float32
	check        func(*ui.Painter, ui.Rect)
}

// Record the actual sheet height after layout. An estimate only applies to
// the first frame, even when a composer intentionally shrinks to zero.
func (d *dock) settle(_ *ui.Painter, r ui.Rect) {
	d.state.rememberDock(dockSize{key: d.key, height: r.H, provisional: !d.showLoaderAt.IsZero()})
	if h := r.H - d.reserve; h > 0.5 || h < -0.5 {
		d.c.Invalidate()
	}
	d.reserve = r.H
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
// main conversation pane without sharing a MyGo ListState or dock measurement.
func DockedSlot(c *ui.Context, s *State, slot, id string, turns []Turn, sess *Session, actions Actions, below func()) {
	if slot == "" {
		slot = id
	}
	docked(c, s, slot, id, turns, sess, actions, below)
}

func docked(c *ui.Context, s *State, slot, id string, turns []Turn, sess *Session, actions Actions, below func()) {
	previousSlot, previousSession := s.renderSlot, s.renderSession
	previousSpeaker, previousAvatar, previousMode := s.defaultSpeaker, s.defaultSpeakerAvatar, s.speakers
	previousHideTurnMenus, previousHideTurnChanges := s.hideTurnMenus, s.hideTurnChanges
	previousReplyFooter := s.replyFooter
	s.renderSlot, s.renderSession = slot, id
	s.speakers = sess.speakerMode()
	if sess != nil {
		s.defaultSpeaker, s.defaultSpeakerAvatar = sess.DefaultSpeaker, sess.DefaultSpeakerAvatar
		s.hideTurnMenus = sess.HideTurnMenus
		s.hideTurnChanges = sess.HideTurnChanges
		s.replyFooter = sess.ReplyFooter
	} else {
		s.defaultSpeaker, s.defaultSpeakerAvatar = "", nil
		s.hideTurnMenus = false
		s.hideTurnChanges = false
		s.replyFooter = nil
	}
	defer func() {
		s.renderSlot, s.renderSession = previousSlot, previousSession
		s.defaultSpeaker, s.defaultSpeakerAvatar, s.speakers = previousSpeaker, previousAvatar, previousMode
		s.hideTurnMenus, s.hideTurnChanges = previousHideTurnMenus, previousHideTurnChanges
		s.replyFooter = previousReplyFooter
	}()
	s.messageTheme(c)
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
		return fn(c, s.renderSession, dest)
	}
	pal := theme.Of(c)
	defaultColor := pal.LinkInk()
	var baseIcon func(string, float32) (markdown.InlineObject, bool)
	if sessionLink != nil {
		baseIcon = sessionIcon(c, sessionLink)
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
					if color == (ui.Color{}) {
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
			var tipText string
			if sessionLink != nil && sessionLink(dest) {
				tipText = i18n.T(c, "notification_open_conversation")
			} else if dec, ok := resolveDecoration(c, dest); ok && !dec.HideTooltip && strings.TrimSpace(dec.Tooltip) != "" {
				tipText = strings.TrimSpace(dec.Tooltip)
			}
			if tipText == "" {
				return nil
			}
			return func(tip ui.Element) {
				t := c.Theme()
				kit.Floating(c, tip).Radius(theme.Of(c).Radius).
					MaxWidth(t.Space(80)).Padding(t.Space(1.25), t.Space(2)).FontSize(t.FontSize).
					Margin(0, 0, t.Space(1.5), 0).
					Children(func() { ui.Text(c, tipText) })
			}
		}
	}
	waiting := sess != nil && sess.Loading
	if waiting {
		s.navigated = nil
		if below == nil {
			loading(c)
			return
		}
	} else if len(turns) == 0 {
		banner(c, sess)
	}
	// The dock is not in the box that watches the transcript's presses: a
	// press on it is one the transcript does not see.
	pane := ui.Box(c.Key(slot)).Grow(1)
	if below == nil {
		s.transcript(c, pane, slot, id, turns, sess, actions, 0)
	} else {
		key := dockKey{slot: slot, split: s.Split, embedded: slot != id}
		d := s.docks[slot]
		if waiting {
			// A loading view has no transcript. Keep its measurement binding
			// local to the pane so leaving it cannot orphan a mounted dock.
			d = ui.Local(pane, "loading-dock", func() dock {
				return dock{showLoaderAt: c.Now().Add(switchGrace)}
			})
		} else if d == nil {
			d = &dock{}
			s.docks[slot] = d
		}
		if d.check == nil || d.key != key {
			d.key, d.reserve = key, s.dockReserve(key)
			d.check = d.settle
		}
		d.c, d.state = c, s
		pane.Children(func() {
			if waiting {
				// A quick switch should not flash a spinner between two transcripts.
				if delay := d.showLoaderAt.Sub(c.Now()); delay > 0 && len(turns) == 0 {
					c.After(delay)
				} else {
					ui.Column(c.Key("loader")).Fill().Padding(0, s.Aside, d.reserve, 0).Children(func() { loading(c) })
				}
			} else {
				s.transcript(c, ui.Box(c.Key("transcript")).Fill(), slot, id, turns, sess, actions, d.reserve)
			}
			ui.Column(c.Key("dock")).Absolute().Left(0).Right(s.Aside).Bottom(0).PassThrough().DrawOver(d.check).Children(func() {
				ui.Column(c.Key("sheet")).FillWidth().MaxWidth(theme.ContentWidth).Margin(0, ui.Auto).Children(below)
			})
		})
		if waiting {
			return
		}
	}
	s.viewer(c, id, actions, sess)
	s.confirmRewind(c, id, actions)
	s.searchResult(c, id)
	s.referenceDialog(c, id)
}

// transcript fills pane with the list of turns, the jump button and the
// search bar, over the theme's conversation effects. reserve is the room the
// list leaves under its last turn: the height of what floats over its end.
func (s *State) transcript(c *ui.Context, pane ui.Element, slot, id string, turns []Turn, sess *Session, actions Actions, reserve float32) {
	kit.Draws(pane, kit.Backdrop(c, "conversation"))
	s.pressOf(slot).watch(pane)
	pane.Children(func() {
		// Only the main slot restores a session bookmark. Embedded slots
		// measure their own viewport even when the main slot has an anchor.
		opening := !s.built[slot] && (slot != id || !s.HasTranscriptAnchor(id))
		l, n := s.bindTranscript(c, slot, id, turns, sess, actions), len(turns)
		s.navigated = nil
		// A watched conversation can publish its newest page just before
		// recovering the saved row. Avoid flashing the tail in between. A
		// missing bookmark must not delay reading when no request follows.
		if !s.built[slot] && slot == id && sess != nil && sess.Older > 0 && s.HasTranscriptAnchor(id) {
			until := ui.Local(pane, "restore-until", func() time.Time { return c.Now().Add(switchGrace) })
			if delay := until.Sub(c.Now()); delay > 0 {
				c.After(delay)
				return
			}
			if sess.LoadingOlder {
				ui.Column(c.Key("loader")).Fill().Padding(0, s.Aside, reserve, 0).Children(func() { loading(c) })
				return
			}
		}
		// A fitted history page can shrink to a handful of rows after tool
		// grouping. Measure it before its first paint, not after showing a
		// short tail. Never gate a bookmark or an already visible transcript.
		if opening && n > 0 && sess != nil && sess.Older > 0 && sess.FillOnOpen {
			l.openingSince = c.Now()
		}
		// Read last frame's geometry before ui.List builds the new first row.
		measured := false
		wasVisible := l.olderVisible
		l.olderVisible = false
		filling := !l.openingSince.IsZero()
		remeasure := filling && sess != nil && l.wasLoading && !sess.LoadingOlder
		if filling && sess != nil {
			l.wasLoading = sess.LoadingOlder
			if sess.LoadingOlder || n > 0 && l.olderTurn != turns[0].ID {
				l.openingRead = false
			}
		}
		if !remeasure && sess != nil && sess.Older > 0 && n > 0 && l.olderTurn == turns[0].ID {
			// MyGo builds rows outside the viewport, and one turn can be much taller
			// than the entire pane. Request history only when its marker is on screen.
			area := s.area[slot]
			first, last := l.layout.Visible()
			marker := l.olderMarker.Bounds(c)
			measured = last >= first && area.H > 0 && (first > 0 || marker.H > 0)
			l.olderVisible = measured && first == 0 && marker.Y < area.Y+area.H && marker.Y+marker.H > area.Y
			request := !sess.OlderFailed || !wasVisible || l.olderRetry
			if filling {
				request = !l.openingRead && !sess.OlderFailed
			}
			if l.olderVisible && !sess.LoadingOlder && request {
				l.openingRead = filling
				actions.LoadOlder()
			}
		}
		l.olderRetry = false
		// What shows of the transcript is the list above the dock.
		// ScrollTo anchors the row at the start. Shift the content origin
		// for that first layout so a partially visible row paints in place.
		// Equal trailing space keeps the scroll extent unchanged.
		inset := l.restoreInset
		list := ui.List(c, &l.layout, n, l.row).TrackScroll(&l.scroll).Fill().Padding(-inset, s.Aside, reserve+inset, 0).Role(ui.RoleLog).Draw(l.paint)
		if filling {
			elapsed := c.Now().Sub(l.openingSince)
			// Even a stalled host must leave the available messages readable.
			const maxFill = 2 * time.Second
			first, _ := l.layout.Visible()
			filled := first > 0 || measured && !l.olderVisible
			canFill := n > 0 && sess != nil && sess.Older > 0 && !sess.OlderFailed && sess.Connection == Connected
			if !canFill || elapsed >= maxFill || filled && !sess.LoadingOlder {
				l.openingSince = time.Time{}
			} else {
				list.Invisible()
				if opening || remeasure {
					c.Invalidate()
				}
				if elapsed < switchGrace {
					c.After(switchGrace - elapsed)
				} else {
					c.After(maxFill - elapsed)
					ui.Column(c.Key("loader")).Absolute().Top(0).Left(0).Right(s.Aside).Bottom(reserve).Children(func() { loading(c) })
				}
			}
		}
		if l.latest != nil || l.jumping || l.olderVisible && sess.OlderFailed && !sess.LoadingOlder {
			list.HandleInput(l.input)
		}
		area := list.Bounds()
		fadeUnder(c, list, area, reserve, l.scroll.Y > 0.5)
		area.H = max(area.H-reserve, 0)
		s.area[slot] = area

		// A delegated session's transcript, the child panel's (no session), is
		// read-only and has no navigation. The pane builds it (Navigation).
		if sess != nil && n > 0 && !s.Split {
			s.navigated = l
		}
		if l.jumping && l.layout.AtEnd() {
			l.jumping = false
			if source, ok := actions.(interface{ ReturnToLatest(context.Context) }); ok {
				ctx, cancel := context.WithCancel(context.Background())
				l.latest = cancel
				source.ReturnToLatest(ctx)
			}
		} else if l.latest != nil && !l.layout.AtEnd() {
			l.cancelLatest()
		}
		jump(c, &l.layout, n, !s.built[slot], reserve, s.Aside, l.jump)
		s.built[slot] = true
		s.searchBar(c, id, turns)
	})
}

// dockFade is how far under the dock's top a turn fades out, behind its
// padding and status strip, within the room the last turn keeps over the
// list's end, so nothing fades at the end.
const dockFade = 24

// fadeUnder masks the list, laid out at area, so its turns fade out as they
// pass under what floats over its last reserve DIPs, and do not show behind
// the rest of it.
// The strip at the trailing edge stays whole: the scroll bar runs the pane's
// height, beside the dock.
func fadeUnder(c *ui.Context, list ui.Element, area ui.Rect, reserve float32, scrolled bool) {
	// Bounds are from the previous frame and empty on remount. Use the
	// effect's live paint bounds immediately, so turns do not flash under
	// the dock before the first measurement arrives.
	if (reserve <= 0 && !scrolled) || area.H > 0 && (area.H <= reserve || area.W <= scrollStrip) {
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
	// Keep the source layer when only the controls over the transcript change.
	// MyGo redraws it when the list's scene changes, including scroll and animation.
	list.Effect(dockFadeEffect{reserve: reserve, scrolled: scrolled}).Cache()
}

// scrollStrip is the width at the list's trailing edge the fade leaves
// whole, the scroll bar's; a turn's side padding is wider.
const scrollStrip = 16

func (s *State) turn(c *ui.Context, session string, i int, t *Turn, n int, sess *Session, actions Actions) ui.Element {
	first, last := i == 0, i == n-1
	// The list anchors the row's top by ID. Keep the message at the same
	// offset when an older page moves it away from the first row.
	bottom := float32(turnBottom)
	if last {
		bottom = 24
	}
	q, current, marked := s.highlight(session, i, t)
	col := ui.Column(c).FillWidth().MaxWidth(theme.ContentWidth).Margin(0, ui.Auto).Padding(turnTop, padX, bottom, padX).Gap(turnGap).Selectable()
	if t.Arriving {
		col.Transition(blockEnter)
	}
	s.spans = s.spans[:0]
	renderedResult := false
	renderResult := func(c *ui.Context) {
		if !renderedResult && sess != nil && sess.RenderTurnResult != nil {
			renderedResult = true
			sess.RenderTurnResult(c.Key("turn-results"), t.ID)
		}
	}
	col.Children(func() {
		// The pill is built last, over the turn and knowing its text boxes.
		// The session's state follows the last turn whatever it is, a
		// compaction too.
		defer func() {
			renderResult(c)
			if last && sess != nil {
				s.diagnostic(c, sess.Diagnostic)
				banner(c, sess)
			}
			s.selection(c, session, col, sess != nil && sess.ReadOnly, actions)
		}()
		if first {
			s.older(c, session, t.ID, sess)
		}
		if t.Compaction != nil {
			s.compaction(c, t)
			return
		}
		// Guidance the user sent into a continued turn still shows below.
		if t.Marker != nil {
			marker(c, t.Marker)
		}
		mark := ""
		if marked {
			mark = q
		}
		cachedCited := func(blocks []Block, citations []Citation) []Block {
			if len(citations) == 0 || len(blocks) == 0 {
				return blocks
			}
			type citedCache struct {
				blocksPtr    *Block
				blocksLen    int
				citationsPtr *Citation
				citationsLen int
				sig          uint64
				out          []Block
			}
			cache := ui.Local(col, "cited-cache", func() citedCache { return citedCache{} })
			sig := blocksSignature(blocks)
			if cache.blocksPtr == &blocks[0] && cache.blocksLen == len(blocks) &&
				cache.citationsPtr == &citations[0] && cache.citationsLen == len(citations) &&
				cache.sig == sig {
				return cache.out
			}
			out := cited(blocks, citations)
			*cache = citedCache{
				blocksPtr:    &blocks[0],
				blocksLen:    len(blocks),
				citationsPtr: &citations[0],
				citationsLen: len(citations),
				sig:          sig,
				out:          out,
			}
			return out
		}
		if len(t.Segments) == 0 {
			s.user(c, session, sess, t, q, current, marked, actions)
			if !t.InputOnly {
				s.replyPart(c, t, cachedCited(t.Reply.Blocks, t.Reply.Citations), mark, actions, true, t.ID, renderResult)
			}
			return
		}
		blocks := cachedCited(t.Reply.Blocks, t.Reply.Citations)
		for index, segment := range t.Segments {
			key := fmt.Sprintf("%s-segment-%d", t.ID, index)
			ui.Column(c.Key(key)).FillWidth().Gap(turnGap).Children(func() {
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
					ui.Column(c.Key(inputIndex)).FillWidth().Children(func() {
						s.user(c, session, sess, &message, q, current, marked, actions)
					})
					if marked {
						current -= strings.Count(strings.ToLower(input.User), strings.ToLower(q))
					}
				}
				end := len(blocks)
				latest := index == len(t.Segments)-1
				if !latest {
					end = t.Segments[index+1].From
				}
				if latest || end > segment.From {
					s.replyPart(c, t, blocks[segment.From:end], mark, actions, latest, key, renderResult)
				}
			})
		}
	})
	return col
}

// user renders one original or consumed input with its own identity.
func (s *State) user(c *ui.Context, session string, sess *Session, t *Turn, q string, current int, marked bool, actions Actions) {
	if t.User == "" && len(t.Images) == 0 && len(t.Files) == 0 {
		return
	}
	if isSystemParticipant(t) {
		s.systemParticipantMessage(c, session, sess, t, q, current, marked, actions)
		return
	}
	col := ui.Column(c.Key("user")).Gap(8)
	over := col.Hovered()
	col.Children(func() {
		if t.ExternalSender != nil {
			externalSender(c, session, sess, t)
		}
		var fold userFold
		if t.Editing != nil {
			s.editor(c, session, t, actions)
		} else if t.User != "" {
			var hl []ui.Span
			// The search's current match shows even where it is in the lines
			// a collapsed message hides; the message folds again after it.
			reveal := false
			if marked {
				hl = spans(t.User, q, current, theme.Of(c))
				reveal = current >= 0 && current < len(hl)/2
			}
			fold.key = "user-more-" + t.ID
			fold.open = s.opened(fold.key)
			text, shown, long := userMessage(c, t.User, hl, s.turnReferences(session, sess, t.ID), fold.open || reveal)
			fold.long = long && !reveal
			s.span(shown, text.ID(), 0, 14)
		}
		if len(t.Images) > 0 {
			s.thumbnails(c, "user-images", t.Images, true)
		}
		if len(t.Files) > 0 {
			ui.Row(c).Justify(ui.End).Children(func() {
				ui.Column(c).Width(bubbleMax).Children(func() { s.files(c, "user-files", t.Files, actions) })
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

func (s *State) systemParticipantMessage(c *ui.Context, session string, sess *Session, t *Turn, q string, current int, marked bool, actions Actions) {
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
	col := ui.Column(c.Key("system-participant")).FillWidth().Gap(6).Padding(10, 12).Radius(p.RadiusLg).
		Background(p.Background.Mix(accent, 0.05)).InsetShadow(0, 0, 0, 1, accent.Alpha(0.14))
	over := col.Hovered()
	col.Children(func() {
		var fold userFold
		ui.Row(c.Key("head")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c.Key("icon"), systemParticipantIcon(t.ExternalSender.ExternalID)).FontSize(15).TextColor(accent).Shrink(0)
			if name != "" {
				ui.Text(c.Key("name"), name).FontSize(size).TextColor(p.Foreground).SingleLine()
			}
			if channel != "" {
				kit.Tag(c.Key("channel"), channel)
			}
			if !t.Sent.IsZero() {
				ui.Text(c.Key("time"), t.Sent.Format("15:04")).FontSize(kit.CaptionFont).TextColor(p.MutedForeground).SingleLine().Margin(0, 0, 0, ui.Auto)
			}
		})
		if t.User != "" {
			var hl []ui.Span
			reveal := false
			if marked {
				hl = spans(t.User, q, current, p)
				reveal = current >= 0 && current < len(hl)/2
			}
			fold.key = "user-more-" + t.ID
			fold.open = s.opened(fold.key)
			expanded := fold.open || reveal
			line := size * userLeading
			limit := (collapsedLines + 0.5) * line
			shown := ui.Column(c.Key("text")).FillWidth().MinWidth(0).ClipY()
			var body ui.Element
			shown.Children(func() {
				refs := s.turnReferences(session, sess, t.ID)
				if len(refs) > 0 {
					body = referenceText(c, t.User, hl, refs)
				} else if hl != nil {
					body = ui.RichText(c, hl...)
				} else {
					body = ui.Text(c, t.User)
				}
				body.FontSize(size).LineHeight(userLeading).TextColor(p.Foreground).FillWidth().MinWidth(0).Shrink(0)
			})
			long := body.LayoutBounds().H > limit
			if !expanded {
				body.MaxLines(collapsedLines + 1)
				shown.MaxHeight(collapsedLines * line)
			}
			body.Draw(func(_ *ui.Painter, r ui.Rect) {
				if (r.H > limit) != long {
					c.Invalidate()
				}
			})
			fold.long = long && !reveal
			s.span(shown, body.ID(), 0, 0)
		}
		if len(t.Images) > 0 {
			s.thumbnails(c, "user-images", t.Images, false)
		}
		if len(t.Files) > 0 {
			ui.Column(c.Key("files")).FillWidth().MinWidth(0).Children(func() { s.files(c, "user-files", t.Files, actions) })
		}
		if fold.long || t.User != "" {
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
	var face ui.ImageSource
	if len(sender.AvatarURL) >= 8 && strings.EqualFold(sender.AvatarURL[:8], "https://") && sess != nil && sess.Embed != nil && sess.ResolveImage != nil {
		embed, ok := sess.Embed(session, turn.ID, sender.AvatarURL, name, true)
		if ok && embed.Image != nil {
			face = sess.ResolveImage(session, *embed.Image).Source
		}
	}
	ui.Row(c.Key("external-sender")).FillWidth().Justify(ui.End).AlignItems(ui.Center).Gap(6).Children(func() {
		if face != nil || name != "" {
			ui.Row(c).Size(24, 24).Radius(12).Clip().Center().Background(theme.Of(c).Muted).Children(func() {
				if face != nil {
					ui.Image(c, face).Fill().Fit(ui.Cover)
					return
				}
				r, _ := utf8.DecodeRuneInString(name)
				if name != "" {
					ui.Text(c, string(r)).FontSize(kit.CaptionFont)
				}
			})
		}
		if name != "" {
			ui.Text(c, name).FontSize(kit.RowFont)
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
	key        string
	long, open bool
}

// userMessage is the muted bubble on the right, in the package's user message
// colors, border and radius, with its corner art; marks, when set, are its
// text with the search's matches marked. Unless expanded, it shows the first
// collapsedLines lines of the text as it wraps at the bubble's width. It
// returns the text's paragraph, the box that shows it and whether the text
// lays out in more lines than a collapsed bubble shows.
func userMessage(c *ui.Context, text string, marks []ui.Span, references []Reference, expanded bool) (body, shown ui.Element, long bool) {
	size := textSize(c)
	// Every line is at least the leading high, and system fonts reach no
	// higher at 1.6 ems: half a line past the collapsed ones is a line more.
	line := size * userLeading
	limit := (collapsedLines + 0.5) * line
	ui.Row(c).Justify(ui.End).Children(func() {
		// The text keeps the bubble's sides as its padding, and the bubble its
		// top and bottom, so the clip ends at a line.
		bubble(c, ui.Column(c.Key("bubble")).Padding(9, 0).MaxWidth(bubbleMax)).Children(func() {
			shown = ui.Column(c.Key("text")).ClipY()
			shown.Children(func() {
				if len(references) > 0 {
					body = referenceText(c, text, marks, references)
				} else if marks != nil {
					body = ui.RichText(c, marks...)
				} else {
					body = ui.Text(c, text)
				}
				body.FontSize(size).LineHeight(userLeading).PaddingX(14).Shrink(0)
			})
		})
	})
	// MyGo v0.10.0 reports neither a text's lines nor that MaxLines cut it,
	// only the box its layout takes. Collapsed, the text lays out one line
	// past those shown, under a clip, so that box tells a longer text without
	// a second layout or laying out the rest of it; expanded, it is all of it.
	// The box is the last frame's: painting a box on the other side of the
	// limit builds again, so the toggle follows a new width or text size.
	long = body.LayoutBounds().H > limit
	if !expanded {
		body.MaxLines(collapsedLines + 1)
		shown.MaxHeight(collapsedLines * line)
	}
	body.Draw(func(_ *ui.Painter, r ui.Rect) {
		if (r.H > limit) != long {
			c.Invalidate()
		}
	})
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
	b.Radius(p.RadiusLg * 1.5).Background(kit.Veil(c, fill)).TextColor(p.Foreground)
	v := p.Variant
	if v == nil {
		return b
	}
	if m, ok := v.Messages["user"]; ok {
		b.Background(kit.Veil(c, m.Background.Or(p.Muted))).TextColor(m.Foreground.Or(p.Foreground))
		if m.Radius != nil {
			b.Radius(*m.Radius)
		}
		if m.BorderWidth > 0 {
			b.Border(m.BorderWidth, m.Border.Or(p.Border))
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
	s.replyPart(c, t, cited(t.Reply.Blocks, t.Reply.Citations), mark, actions, true, t.ID, nil)
}

func (s *State) drawSpeakerAvatar(c *ui.Context, speaker, speakerRole string, size float32) bool {
	if s.SpeakerRoleAvatar != nil {
		return s.SpeakerRoleAvatar(c, speaker, speakerRole, size)
	}
	return s.SpeakerAvatar != nil && s.SpeakerAvatar(c, speaker, size)
}

func (s *State) replyPart(c *ui.Context, t *Turn, blocks []Block, mark string, actions Actions, latest bool, key string, renderResult func(*ui.Context)) {
	p := theme.Of(c)
	size := textSize(c)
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
	// A reply one team or role gave reads as its message: its avatar in a
	// gutter, its name leading the status line, no rule under it, and the
	// answer's text without its own name. When a Bot or group conversation
	// supplies a default speaker and no per-block speaker was captured, fall
	// back to that default participant so every reply has an avatar and name.
	// A plain conversation (SpeakersOff) drops the single speaker's name and
	// keeps the status line alone, with no rule under it either.
	speaker, speakerRole := replySpeaker(blocks)
	stripSpeaker := ""
	defaultSpeaker := false
	if speaker != "" {
		stripSpeaker = speaker
		if s.speakers == SpeakersOff {
			speaker, speakerRole = "", ""
		}
	} else if s.speakers == SpeakersAlways && !hasAnySpeaker(blocks) && s.defaultSpeaker != "" {
		speaker = s.defaultSpeaker
		defaultSpeaker = true
	}
	render := func() {
		col := ui.Column(c.Key("reply"))
		parts := cachedPartitionReply(col, blocks, stripSpeaker, workOpen)
		active := r.Status.Active()
		live := latest && active && r.Status != Unsynced
		phaseVisible := live && showPhase(r, parts)
		// Once a reply has started, model work can continue between visible tool
		// calls. Keep that state at the end of the answer instead of leaving the
		// transcript looking idle after its last streamed text.
		trailingModelLine := live && (r.Phase == PhaseNone || r.Phase == Thinking) && len(parts.answer) > 0 && !parts.runningToolVisible()
		shimmerTools := r.Status == Running || r.Status == Stopping
		gap := float32(8)
		if parts.hasWork {
			gap = workGap
		}
		col.Gap(gap)
		over := col.Hovered()
		col.Children(func() {
			// The header: the status, its time, and the work region's trigger.
			// Every part keeps it, so a reply answered before consumed guidance
			// still reads as its own reply and its work can be folded.
			{
				ui.Column(c).Gap(8).Children(func() {
					label := i18n.T(c, StatusKey(partStatus))
					// A quiet line: the speaker name stays crisp and static, while
					// the status and work disclosure sit beside it as a quiet pill.
					statusText := func() {
						row := ui.Row(c).Gap(6).Shrink(1).MinWidth(0).AlignItems(ui.Center)
						if latest && (r.Status == Failed || r.Status == Interrupted) {
							row.TextColor(p.Danger)
						}
						row.Children(func() {
							if live && r.Phase == ExecutingTool && !parts.runningToolVisible() {
								kit.Shimmer(c, label, size, p.MutedForeground)
							} else {
								ui.Text(c, label).FontSize(size).SingleLine()
							}
							if latest && r.Elapsed > 0 {
								ui.Text(c, Elapsed(r.Elapsed)).FontSize(size).FontFeatures("tnum").SingleLine()
							}
						})
					}
					ui.Row(c).Height(rowHeight(size)).Gap(8).AlignItems(ui.Center).Children(func() {
						if speaker != "" {
							ui.Text(c, speaker).FontSize(size).SingleLine().Shrink(1).MinWidth(0).TextColor(p.Foreground)
						}
						if !parts.hasWork {
							ui.Row(c).AlignItems(ui.Center).TextColor(p.SecondaryInk()).Children(statusText)
						} else {
							b := ui.ButtonBase(c.Key("work")).Label(label).Height(rowHeight(size)).MaxWidthPercent(100).Gap(4).
								Justify(ui.Start).AlignItems(ui.Center).Expanded(workOpen).Cursor(ui.CursorPointer).TextColor(p.SecondaryInk())
							if b.Hovered() || b.FocusVisible() {
								b.TextColor(p.Foreground)
							}
							session := s.renderSession
							b.Children(func() {
								statusText()
								chevron := icons.ChevronRight
								if workOpen {
									chevron = icons.ChevronDown
								}
								ui.Icon(c, chevron).FontSize(rowIcon(size) - 2).Shrink(0)
							}).OnClick(func() { s.setWork(session, workKey, !workOpen) })
						}
					})
					// Keep every phase outside the status and disclosure row.
					if phaseVisible {
						phaseRow(c, r, t.ID, actions)
					}
					if parts.hasWork && workOpen {
						ui.Column(c.Key("work-body")).Gap(workGap).Children(func() {
							s.blocks(c, workKey, parts.work, live && len(parts.answer) == 0 && len(parts.failures) == 0, shimmerTools, false, r.Phase, actions)
						})
					}
				})
			}
			if len(parts.answer) > 0 {
				answer := parts.answer
				if mark != "" {
					answer = markBlocks(answer, mark)
				}
				ui.Column(c.Key("answer")).Gap(workGap).Children(func() {
					s.blocks(c, key, answer, live, shimmerTools, r.Status == Completed, r.Phase, actions)
				})
				if trailingModelLine {
					phaseRow(c, r, t.ID, actions)
				}
			}
			if latest && !active && r.Changes != nil && !s.hideTurnChanges {
				s.changes(c, t.ID, r.Changes, actions)
			}
			if len(parts.failures) > 0 {
				ui.Column(c.Key("errors")).Gap(workGap).Children(func() {
					s.blocks(c, key+"-errors", parts.failures, false, false, false, PhaseNone, actions)
				})
			}
			if latest && renderResult != nil {
				renderResult(c)
			}
			if latest && !active {
				s.footer(c, t, over, actions)
			}
		})
	}
	if speaker == "" {
		render()
		return
	}
	// The avatar is a step smaller than the status line beside it, and its
	// body starts where the speaker's name does.
	avatar := rowHeight(size)
	replying := latest && r.Status.Active() && r.Status != Unsynced
	motion := kit.BotIdle
	if replying {
		motion = kit.BotWorking
	}
	ui.Row(c.Key("speaker-reply")).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Row(c.Key("speaker-avatar")).Size(avatar, avatar).Shrink(0).Center().Margin(max(0, (rowHeight(size)-avatar)/2), 0, 0, 0).Children(func() {
			kit.WithBotMotion(c, motion, func() {
				if defaultSpeaker && s.defaultSpeakerAvatar != nil {
					s.defaultSpeakerAvatar(c, avatar)
				} else if !s.drawSpeakerAvatar(c, speaker, speakerRole, avatar) {
					kit.BeamAvatar(c, speaker, avatar)
				}
			})
		})
		ui.Column(c.Key("speaker-body")).Grow(1).Shrink(1).MinWidth(0).Children(render)
	})
}

// MyGo reshapes an open Markdown paragraph for each distinct source. Batch
// rapid appends to longer replies without delaying short, slow or final text.
const streamPreviewInterval = 80 * time.Millisecond

type streamPreview struct {
	shown string
	next  time.Time
}

func streamSource(c *ui.Context, row ui.Element, src string, streaming bool) string {
	p := ui.Local(row, "stream-preview", func() streamPreview { return streamPreview{} })
	if !streaming || len(src) < 1024 {
		*p = streamPreview{}
		return src
	}
	if src != p.shown {
		now := c.Now()
		if now.Before(p.next) && strings.HasPrefix(src, p.shown) {
			c.After(p.next.Sub(now))
			return p.shown
		}
		p.shown, p.next = src, now.Add(streamPreviewInterval)
	}
	return src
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
	ui.Row(c.Key("speaker")).Gap(8).AlignItems(ui.Center).Margin(0, 0, 6, 0).Children(func() {
		ui.Row(c.Key("avatar")).Size(avatar, avatar).Shrink(0).Center().Children(func() {
			if !s.drawSpeakerAvatar(c, name, role, avatar) {
				kit.BeamAvatar(c, name, avatar)
			}
		})
		ui.Text(c, name).FontSize(size).SingleLine().Shrink(1).MinWidth(0).TextColor(p.Foreground)
	})
}

// blocks builds blocks in transcript order. Adjacent tool blocks read as one
// run: a standalone call (a subagent's spawn) starts a block of its own, yet
// it still links to, and in concise display merges with, the calls beside
// it. A run keeps its first block's key, so the blocks after it stay put.
func (s *State) blocks(c *ui.Context, turn string, blocks []Block, continuing, shimmerTools, allowEmbeds bool, phase Phase, actions Actions) {
	p := theme.Of(c)
	size := textSize(c)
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
		videos := s.resolveVideo != nil && videoBlock(b)
		if videos && i+1 < len(blocks) && videoBlock(blocks[i+1]) {
			b.Files = slices.Clone(b.Files)
			for i+1 < len(blocks) && videoBlock(blocks[i+1]) {
				i++
				b.Files = append(b.Files, blocks[i].Files...)
			}
		}
		last := i == len(blocks)-1
		row := ui.Column(c.Key(key)).Transition(blockEnter)
		row.Children(func() {
			switch b.Kind {
			case TextBlock:
				if b.Label != "" {
					s.speaker(c, b.Label, b.SpeakerRole, size)
				}
				streaming := continuing && last && phase == Generating
				text := streamSource(c, row, b.Text, streaming)
				s.span(s.replyMarkdown(c, row, b.SourceTurn, text, streaming, allowEmbeds), 0, 0, 0)
			case ReasoningBlock:
				if s.CompactDisplay {
					return
				}
				head := Call{Label: i18n.T(c, "turn_reasoning"), Icon: "bot", Running: continuing && last && phase == Thinking}
				s.disclosure(c, "reasoning-"+key, func(hovered, open bool, sw *kit.Sweep) { summary(c, head, hovered, true, open, sw) }, 4, 8, func() {
					scrollBox := ui.Scroll(c.Key("reasoning-scroll")).MaxHeight(160)
					st := ui.Local(scrollBox, "scroll", func() *ui.ScrollState { return &ui.ScrollState{} })
					scrollBox.TrackScroll(*st)
					kit.ScrollFadeMask(scrollBox, (*st).Y, (*st).MaxY, 120, 0.12)
					scrollBox.Children(func() {
						ui.Text(c, b.Text).FontSize(size).LineHeight(1.55).TextColor(p.MutedForeground)
					})
				})
			case ToolsBlock:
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
					s.videoRow(c.Key(key), b.Files, actions)
				} else {
					s.files(c, "files", b.Files, actions)
				}
			case SearchBlock:
				s.grounding(c, key, b)
			case RetryBlock:
				s.retry(c, key, b.Retry, continuing && last && phase == AwaitingResponse)
			case VisualBlock:
				visual(c, "visual", b.Visual)
			case CompactionBlock:
				s.compaction(c, &Turn{ID: turn + "-" + b.Label, Compaction: &Compaction{State: Compacted, Summary: b.Text}})
			case ScreenWaitBlock:
				ui.Text(c.Key("screen-wait"), i18n.T(c, "chat_screen_wait", "owner", b.Text)).FontSize(kit.RowFont).TextColor(p.MutedForeground)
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
	row := ui.Row(c.Key("phase")).Gap(8).Height(rowHeight(size)).AlignItems(ui.Center).MinWidth(0).Shrink(1)
	row.Children(func() {
		kit.Indicator(c, mark, rowIcon(size))
		if r.Status == Queued { // The status already names the queue.
			return
		}
		// Laid out as the sweep draws it (kit.Sweep.Text): a RichText.
		span := ui.Span{Text: label, Size: size, Color: p.MutedForeground}
		sw.Text(c, levelSpan(c, ui.RichText(c, span).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0), span, size, false), span)
		if r.Phase == WaitingController && r.LoginRecovery {
			kit.Secondary(c.Key("resume-login"), i18n.T(c, "controller_login_restore")).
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
