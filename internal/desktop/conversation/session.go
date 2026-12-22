package conversation

import (
	"fmt"
	"slices"
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The session around the turns: the first page loading, older pages loading
// as the start comes into view, the connection's banner while it recovers, a
// diagnostic of a failure, and the selection's Quote and Copy.

// loading is the transcript before its first page: a loader and its label.
func loading(c *ui.Context) {
	ui.Column().Key("loading").Style(st.Grow(1), st.Align(st.Center), st.Justify(st.Center), st.Gap(12)).Children(func() {
		ui.Dynamic(func() {
			kit.Loader(c, 20)
			ui.Text(i18n.T(c, "chat_history_loading")).Style(st.FontSize(kit.RowFont), st.TextColor(theme.Of(c).MutedForeground))
		})
	})
}

// The marker moves when an older page arrives. Only the old and new
// first rows need to update it, without replacing either message.
func (m *sessionMount) olderMarker(id string) {
	type marker struct{ visible, failed bool }
	state := ui.NewMemo(func() marker {
		m.revision.Get()
		s := m.session
		if s == nil || s.Older == 0 || len(m.turns) == 0 || m.turns[0].ID != id {
			return marker{}
		}
		return marker{true, s.OlderFailed}
	})
	ui.Dynamic(func() {
		if value := state.Get(); value.visible {
			m.state.listOf(m.slot).older(m.c, id, value.failed)
		}
	})
}

// older marks where scrolling requests the preceding page.
func (l *transcriptList) older(c *ui.Context, turn string, failed bool) {
	p := theme.Of(c)
	l.olderTurn = turn
	ui.Row().Key("older").Ref(&l.olderMarker).Style(st.Position(st.Absolute), st.Top(0), st.Left(padX), st.Right(padX)).Style(st.Height(turnTop), st.Justify(st.Center), st.Align(st.Center), st.TextColor(p.MutedForeground)).Children(func() {
		if failed {
			ui.Text(i18n.T(c, "chat_history_failed")).Style(st.FontSize(kit.RowFont), st.TextColor(p.MutedForeground))
		} else {
			kit.Loader(c, 14)
		}
	})
}

// The last row hosts the session status. Compare the fields by value so a
// repeated failure, a new observation or a reconnect leaves messages intact.
func (s *State) turnStatus(c *ui.Context, cache *turnCache) {
	type status struct {
		connection Connection
		diagnostic *Diagnostic
	}
	var previous *Diagnostic
	m := cache.mount
	shown := ui.NewMemo(func() status {
		if !cache.last() {
			previous = nil
			return status{}
		}
		m.revision.Get()
		if m.session == nil {
			previous = nil
			return status{}
		}
		d := m.session.Diagnostic
		if d == nil {
			previous = nil
		} else if previous == nil || previous.Title != d.Title || previous.Detail != d.Detail ||
			previous.RecoveryHint != d.RecoveryHint || !slices.Equal(previous.Fields, d.Fields) {
			snapshot := *d
			snapshot.Fields = slices.Clone(d.Fields)
			previous = &snapshot
		}
		return status{m.session.Connection, previous}
	})
	ui.Dynamic(func() {
		current := shown.Get()
		if current.diagnostic != nil {
			// As with late reply blocks, selection finds these elements by
			// their current bounds, outside the initial turn's text spans.
			spans := s.spans
			s.spans = nil
			defer func() { s.spans = spans }()
			s.diagnostic(c, current.diagnostic)
		}
		if current.connection != Connected {
			banner(c, m.session)
		}
	})
}

// banner tells the connection is recovering or lost: the last row of the
// transcript, after the last turn. It is the session's state, not a message,
// and offers nothing: the Client reconnects by itself (AGENTS.md, Removed UI).
func banner(c *ui.Context, sess *Session) {
	if sess == nil || sess.Connection == Connected {
		return
	}
	p := theme.Of(c)
	ui.Row().Key("banner").Style(st.Width(st.Fill), st.MaxWidth(theme.ContentWidth), st.Margin(8, st.AutoMargin, 0, st.AutoMargin), st.Padding(10, 12)).Style(st.Gap(8), st.Shrink(0), st.Radius(p.RadiusLg), st.Background(p.Floating())).Style(st.BorderWidth(1), st.BorderColor(p.Border), st.Align(st.Center)).Role(ui.RoleStatus).Children(func() {
		if sess.Connection == Reconnecting {
			kit.Loader(c, 14)
			kit.Shimmer(c, i18n.T(c, "chat_reconnecting"), 14, p.MutedForeground).Style(st.Grow(1))
		} else {
			ui.Icon(icons.TriangleAlert).Style(st.FontSize(16), st.TextColor(p.Danger))
			ui.Text(i18n.T(c, "plugins_view_offline")).Style(st.FontSize(kit.RowFont), st.Grow(1), st.TextColor(p.Danger))
		}
	})
}

// diagnostic is a failure in detail after the last turn: its heading,
// each field as a label and value, and the raw message, with Copy.
func (s *State) diagnostic(c *ui.Context, d *Diagnostic) {
	if d == nil {
		return
	}
	p := theme.Of(c)
	size := textSize(c)
	ui.Column().Key("diagnostic").Style(st.Width(st.Fill), st.Padding(12), st.Gap(8), st.Radius(p.RadiusLg)).Style(st.BorderWidth(1), st.BorderColor(p.Danger.Alpha(0.4)), st.Background(p.Danger.Alpha(0.06))).Children(func() {
		ui.Row().Style(st.Gap(8), st.Align(st.Center)).Children(func() {
			ui.Icon(icons.TriangleAlert).Style(st.FontSize(rowIcon(size)), st.TextColor(p.Danger))
			ui.Text(d.Title).Style(st.FontSize(size), st.Grow(1), st.TextColor(p.Danger))
			kit.IconButton(c, icons.Copy, i18n.T(c, "content_copy"), 28, false).OnClick(func() {
				s.copyText(c, DiagnosticText(d))
				kit.Copied(c)
			})
		})
		// A recovery hint replaces technical details on screen only. Copy
		// retains the original host diagnostic for support.
		if d.RecoveryHint != "" {
			ui.Text(d.RecoveryHint).Selectable().Style(st.FontSize(size), st.LineHeight(1.5), st.TextColor(p.MutedForeground))
			return
		}
		for i, f := range d.Fields {
			ui.Row().Key(i).Style(st.Gap(8)).Children(func() {
				ui.Text(f[0]).Style(st.FontSize(size), st.Shrink(0), st.TextColor(p.MutedForeground))
				s.span(ui.Text(f[1]).Selectable().Style(st.Font("monospace"), st.FontSize(size), st.Grow(1), st.Shrink(1)).Style(st.MinWidth(0)), 0, 0, 0)
			})
		}
		if d.Detail != "" {
			box := ui.ScrollView().Style(st.MaxHeight(120))
			box.Children(func() {
				ui.Text(d.Detail).Selectable().Style(st.Font("monospace"), st.FontSize(size), st.LineHeight(1.5), st.TextColor(p.MutedForeground))
			})
			s.span(box, 0, 0, 0)
		}
	})
}

// DiagnosticText is what Copy copies of a diagnostic: the heading, the
// fields as "label: value" lines, and the message.
func DiagnosticText(d *Diagnostic) string {
	var b strings.Builder
	b.WriteString(d.Title)
	for _, f := range d.Fields {
		fmt.Fprintf(&b, "\n%s: %s", f[0], f[1])
	}
	if d.Detail != "" {
		b.WriteString("\n\n" + d.Detail)
	}
	return b.String()
}

// Quote is a selection as the composer quotes it: each line after "> ", then
// a blank line.
func Quote(text string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n") + "\n\n"
}

// A turn retains element references rather than a frame's stale window
// coordinates. Elements become invalid automatically when the row unmounts.
type textSpan struct {
	id         uint64
	el         ui.Element
	padY, padX float32
}

func (s *State) span(el ui.Element, id uint64, padY, padX float32) {
	s.spans = append(s.spans, textSpan{id, el, padY, padX})
}

// selectionAt is a turn's selection and where its pill stands, in the turn's
// own coordinates so that it moves with the text.
type selectionAt struct {
	onPill         bool
	text           string
	press, release ui.Point // where the pointer began and ended the selection
	keyboard       bool     // the selection was made without the pointer
	pointed        bool     // the pointer let go and no key followed: a change is its own
	hidden         bool     // dismissed until the selection changes
	offset         float32  // the turn's place in the visible area
	seen           bool
	pill           ui.Rect // the pill as placed last; W and H as measured
	placed         bool
}

// HoldPlace lasts one layout. Output can change the list height both on
// delivery and later, when the next line becomes visible during reveal.
func (l *transcriptList) holdSelection() {
	if l.selection != nil && !l.selection.hidden && ui.Untrack(l.layout.AtEnd) {
		l.layout.list.HoldPlace()
	}
}

// selectionGap is between the pill and the selection, the reference's.
const selectionGap = 8

// selection is the pill of a turn holding a selection: Quote (disabled in a
// read-only session), Copy and New conversation.
//
// It shows once the pointer lets go, above the selection and centred on it,
// below it where the turn or the visible transcript has no room above, and
// inside both; never over the selected lines unless they fill the view. A
// press elsewhere, Escape, one of its actions or the transcript scrolling
// dismisses it until the selection changes.
//
// MyGo tells the selected paragraphs' ids and text, not where they are, so
// the selection's place is taken from the pointer: the lines between where
// the press began and where it ended, a line's height around each. The text
// boxes the turn noted correct a pointer that left the text, which selects
// to the nearest paragraph: a selection inside the user bubble stays in the
// bubble's own box, and an end outside every box widens the lines to the
// nearest box's edge. A selection made with the keyboard takes the boxes
// themselves.
func (s *State) selection(c *ui.Context, session string, turn ui.Element, readonly func() bool, actions Actions) {
	slot := s.renderSlot
	if slot == "" {
		slot = session
	}
	at := &selectionAt{}
	spans := append([]textSpan(nil), s.spans...)
	dismiss := ui.NewSignal(uint64(0))
	hide := func() { at.hidden = true; dismiss.Set(dismiss.Peek() + 1) }
	turn.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputKeyDown:
			at.pointed = false
			if ev.Key == ui.KeyEscape {
				hide()
			}
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return
			}
			x, y := ev.X, ev.Y
			at.onPill = at.placed && x >= at.pill.X && x < at.pill.X+at.pill.W && y >= at.pill.Y && y < at.pill.Y+at.pill.H
			if !at.onPill {
				if at.text == "" || ev.Mods&ui.Shift == 0 {
					at.press = ui.Point{X: x, Y: y}
				}
				at.pointed = true
			}
		case ui.InputPointerUp:
			if ev.Button == 0 && !at.onPill {
				at.release = ui.Point{X: ev.X, Y: ev.Y}
				at.pointed = true
			}
		}
	})
	l := s.lists[slot]
	if l != nil {
		ui.OnCleanup(func() {
			if l.selection == at {
				l.selection = nil
			}
		})
	}
	type placement struct {
		top, bottom, left, right                 float32
		roomTop, roomBottom, roomLeft, roomRight float32
		visible                                  bool
	}
	anchor := ui.NewMemo(func() placement {
		sel := turn.SelectedTexts()
		held := turn.Selecting() && !at.onPill
		var parts []string
		for _, t := range sel {
			r := []rune(t.Text)
			parts = append(parts, string(r[min(t.Start, len(r)):min(t.End, len(r))]))
		}
		text := strings.Join(parts, "\n")
		if strings.TrimSpace(text) == "" {
			if l != nil && l.selection == at {
				l.selection = nil
			}
			at.text, at.hidden, at.keyboard, at.seen, at.placed = "", false, false, false, false
			return placement{}
		}
		changed := text != at.text
		if changed {
			at.text, at.hidden = text, false
			// MyGo tells the selection as of the last frame: a quick drag's shows
			// in the frame after the pointer let go.
			at.keyboard = !held && !at.pointed
			// A pane command can move focus before MyGo reports the selection
			// made by the same key. Don't offer actions on that inactive text.
			if at.keyboard && !turn.FocusWithin() {
				at.hidden = true
			}
		}
		dismiss.Get()
		if l != nil {
			if !at.hidden {
				l.selection = at
			}
			if l.scrollY != nil {
				l.scrollY.Get()
			}
			if l.layout.list != nil {
				l.layout.list.Size().Get()
			}
		}
		box, area := turn.Bounds(), s.area[slot]
		if box.W <= 0 || box.H <= 0 {
			return placement{}
		}
		if area.W <= 0 || area.H <= 0 {
			area = box
		}
		// The transcript moving under a pill that shows dismisses it; not the
		// last step of a drag that scrolled it, seen as the pointer lets go.
		if offset := box.Y - area.Y; at.seen && !held && !changed && (offset-at.offset > 0.5 || at.offset-offset > 0.5) {
			at.hidden = true
			at.offset = offset
		} else {
			at.offset, at.seen = offset, true
		}
		if held || at.hidden {
			at.placed = false
			return placement{}
		}

		// The selected lines, in the turn.
		line := textSize(c) * 1.75
		top, bottom := min(at.press.Y, at.release.Y)-line, max(at.press.Y, at.release.Y)+line
		left, right := min(at.press.X, at.release.X), max(at.press.X, at.release.X)
		var bubble *ui.Rect
		var bubbleID uint64
		var texts []ui.Rect // the other boxes
		// A disclosure may be mounted after the turn collected its initial spans.
		// Include the actual selected elements, regardless of their mount time.
		selected := make([]textSpan, 0, len(sel))
		for _, part := range sel {
			selected = append(selected, textSpan{el: part.Element})
		}
		for _, sp := range append(selected, spans...) {
			r := sp.el.Bounds()
			if r.W <= 2*sp.padX || r.H <= 2*sp.padY {
				continue
			}
			r.X += sp.padX
			r.Y += sp.padY
			r.W -= 2 * sp.padX
			r.H -= 2 * sp.padY
			r.X, r.Y = r.X-box.X, r.Y-box.Y
			if sp.id != 0 {
				bubble, bubbleID = &r, sp.id
			} else {
				texts = append(texts, r)
			}
		}
		inBubble, onlyBubble := false, bubble != nil
		for _, t := range sel {
			same := bubble != nil && bubbleID == t.Element.ID()
			inBubble, onlyBubble = inBubble || same, onlyBubble && same
		}
		switch {
		case onlyBubble:
			if at.keyboard || top >= bubble.Y+bubble.H || bottom <= bubble.Y {
				top, bottom = bubble.Y, bubble.Y+bubble.H
			}
			top, bottom = max(top, bubble.Y), min(bottom, bubble.Y+bubble.H)
			left, right = bubble.X, bubble.X+bubble.W
		case at.keyboard:
			// Everything the turn's boxes hold, as Select All takes it.
			top, bottom, left, right = 0, box.H, 0, box.W
			for i, r := range texts {
				if i == 0 {
					top, bottom, left, right = r.Y, r.Y+r.H, r.X, r.X+r.W
				}
				top, bottom = min(top, r.Y), max(bottom, r.Y+r.H)
				left, right = min(left, r.X), max(right, r.X+r.W)
			}
			if inBubble {
				top = bubble.Y
			}
		default:
			for _, y := range []float32{at.press.Y, at.release.Y} {
				// An end outside every box selected to the nearest one's edge.
				var near *ui.Rect
				distance := float32(0)
				for i, r := range texts {
					d := max(r.Y-y, y-r.Y-r.H, 0)
					if near == nil || d < distance {
						near, distance = &texts[i], d
					}
				}
				switch {
				case near == nil || distance == 0:
				case near.Y > y:
					bottom = max(bottom, near.Y+line)
				default:
					top = min(top, near.Y+near.H-line)
				}
			}
			if bubble != nil {
				if edge := bubble.Y + bubble.H; inBubble {
					top = max(top, bubble.Y)
				} else if edge < bottom {
					top = max(top, edge)
				}
			}
		}
		top, bottom = max(top, 0), min(bottom, box.H)

		// The room: the visible transcript down to the turn's end. The pill may
		// stand over the turn before, which paints under it, not the one after.
		roomTop, roomBottom := area.Y-box.Y, min(area.Y+area.H-box.Y, box.H)
		roomLeft, roomRight := max(area.X-box.X, 0), min(area.X+area.W-box.X, box.W)
		return placement{top, bottom, left, right, roomTop, roomBottom, roomLeft, roomRight,
			min(bottom, roomBottom) > max(top, roomTop)}
	})
	// A move changes the style, not the buttons. A new element starts with
	// a zero Size and is transparent until its first layout has finished.
	visible := ui.NewMemo(func() bool { return anchor.Get().visible })
	ui.Dynamic(func() {
		if !visible.Get() {
			at.placed = false
			return
		}
		pill := kit.Floating(c, ui.Row().Key("selection")).Style(st.Position(st.Absolute), st.Padding(4), st.Gap(4), st.Radius(18))
		pill.Children(func() {
			button := func(key, label string, do func()) ui.Element {
				return kit.Ghost(c, label, false).Key(key).Style(st.Height(28), st.PaddingX(10), st.Radius(14)).
					Children(func() { ui.Text(label).Style(st.FontSize(kit.RowFont)) }).OnClick(func() {
					do()
					hide()
				})
			}
			button("quote", i18n.T(c, "message_quote"), func() { actions.Quote(Quote(at.text)) }).Disabled(readonly)
			button("copy", i18n.T(c, "message_copy"), func() {
				s.copyText(c, at.text)
				kit.Copied(c)
			})
			button("new", i18n.T(c, "chat_new"), func() { actions.Start(Quote(at.text)) })
		})
		// Track only the pill's own layout. Selection and focus remain on the text.
		size := pill.Size()
		pill.OnPressOutside(hide)
		pill.Style(st.Dynamic(func() st.Attr {
			sz := size.Get()
			w, h := sz.Width, sz.Height
			at.pill.W, at.pill.H = w, h
			if w == 0 || h == 0 {
				at.placed = false
				return st.Opacity(0)
			}
			p := anchor.Get()
			y := p.top - selectionGap - h
			if y < p.roomTop {
				y = p.bottom + selectionGap
			}
			if y+h > p.roomBottom {
				// The selection fills the view: the pill stays in it, at its top.
				y = min(p.roomTop+selectionGap, p.roomBottom-h)
			}
			x := max(min((p.left+p.right-w)/2, p.roomRight-w), p.roomLeft)
			at.pill.X, at.pill.Y, at.placed = x, y, true
			return st.Of(st.Top(y), st.Left(x))
		}))
	})
}
