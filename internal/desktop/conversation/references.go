package conversation

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type referenceDetail struct {
	session, title, subtitle, body string
	open                           bool
	changed                        *ui.Signal[int]
}

// SetReferences replaces only this transcript's view-only mention bindings.
func (s *State) SetReferences(session string, references map[string][]Reference) {
	if s.references == nil {
		s.references = map[string]map[string][]Reference{}
	}
	if len(references) == 0 {
		delete(s.references, session)
	} else {
		s.references[session] = references
	}
}

func (s *State) ShowReference(session, title, subtitle, body string) {
	detail := &s.referenceDetail
	detail.session, detail.title, detail.subtitle, detail.body, detail.open = session, title, subtitle, body, true
	if detail.changed != nil {
		detail.changed.Set(detail.changed.Peek() + 1)
	}
}

func (s *State) referenceDialog(c *ui.Context, session string) {
	detail := &s.referenceDetail
	if detail.changed == nil {
		detail.changed = ui.NewSignal(0)
	}
	changed := detail.changed
	ui.Dynamic(func() {
		changed.Get()
		if detail.session != session || !detail.open {
			return
		}
		open := ui.NewSignal(true)
		kit.Details(c, open, detail.title, detail.subtitle, detail.body)
		ui.Watch(open.Get, func(now, _ bool) {
			if !now && detail.session == session {
				*detail = referenceDetail{changed: changed}
			}
		})
	})
}

func referenceText(c *ui.Context, text string, marks inputMarks, references []Reference) ui.Element {
	palette := theme.Of(c)
	pieces, detached := referencePieces(text, references)
	return ui.RichText(func() {
		for i, piece := range pieces {
			spans := func() []ui.Span {
				if found := marks.get(); found != nil {
					if part := sliceSpans(found.spans, piece.start, piece.start+len(piece.text)); len(part) != 0 {
						return part
					}
				}
				return []ui.Span{{Text: piece.text}}
			}
			key := referenceKey{Index: i}
			if piece.target == nil {
				ui.Spans(spans).Key(key)
				continue
			}
			key.ID, key.TypeKey = piece.target.ID, piece.target.TypeKey
			var left, right float32
			if i > 0 && referenceNeedsOuterSpace(pieces[i-1].text, true) {
				left = 4
			}
			if i+1 < len(pieces) && referenceNeedsOuterSpace(pieces[i+1].text, false) {
				right = 4
			}
			linkColor := palette.LinkInk()
			mix := float32(.16)
			if palette.Dark {
				mix = .42
			}
			active := linkColor.Mix(palette.Foreground, mix)
			on := style.Of(style.TextColor(active), style.Background(active.Alpha(.24)))
			inline := ui.Spans(spans).Key(key).Style(style.Margin(0, right, 0, left), style.TextColor(linkColor), style.Background(linkColor.Alpha(.12)), style.Radius(6), style.Padding(1, 6), style.Hover(on), style.FocusVisible(on))
			if piece.target.Open != nil {
				referenceLink(inline, piece.target.Label, piece.target.Open)
			}
		}
		if len(detached) != 0 {
			detachedReferenceLinks(c, detached, palette)
		}
	})
}

func detachedReferenceLinks(c *ui.Context, references []*Reference, palette *theme.Palette) {
	names := make([]string, len(references))
	counts := make(map[string]int, len(references))
	for i, ref := range references {
		name := referenceToken(ref.Label)
		if ref.TypeKey != "" {
			name = i18n.T(c, ref.TypeKey) + ": " + name
		}
		names[i] = name
		counts[name]++
	}
	for i, ref := range references {
		name := names[i]
		if counts[name] > 1 {
			name += " · " + ref.ID
		}
		ui.Text("\n")
		key := referenceKey{Index: i, ID: ref.ID, TypeKey: ref.TypeKey}
		linkColor := palette.LinkInk()
		link := ui.Text(name).Key(key).Style(style.TextColor(linkColor), style.Background(linkColor.Alpha(.12)), style.Radius(6), style.Padding(1, 5))
		referenceLink(link, name, ref.Open)
	}
}

func referenceLink(el ui.Element, label string, open func()) {
	el.Role(ui.RoleLink).Label(label).Focusable().Style(style.Cursor(style.CursorPointer)).OnClick(open)
}
