//go:build !mygo1

package conversation

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type referenceDetail struct {
	session, title, subtitle, body string
	open                           bool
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
	s.referenceDetail = referenceDetail{session: session, title: title, subtitle: subtitle, body: body, open: true}
}

func (s *State) referenceDialog(c *ui.Context, session string) {
	detail := &s.referenceDetail
	if detail.session == session {
		kit.Details(c.Key("reference-detail"), &detail.open, detail.title, detail.subtitle, detail.body)
		if !detail.open {
			*detail = referenceDetail{}
		}
	}
}

func referenceText(c *ui.Context, text string, marks []ui.Span, references []Reference) ui.Element {
	palette := theme.Of(c)
	pieces, detached := referencePieces(text, references)
	root := ui.RichText(c)
	hoveredRefs := *ui.Local(root, "ref-hover", func() map[referenceKey]bool {
		return make(map[referenceKey]bool)
	})
	return root.Children(func() {
		for i, piece := range pieces {
			spans := sliceSpans(marks, piece.start, piece.start+len(piece.text))
			if len(spans) == 0 {
				spans = []ui.Span{{Text: piece.text}}
			}
			key := referenceKey{Index: i}
			if piece.target != nil {
				key.ID, key.TypeKey = piece.target.ID, piece.target.TypeKey
				if i > 0 && referenceNeedsOuterSpace(pieces[i-1].text, true) {
					ui.RichText(c.Key(referenceKey{Index: -1 - i*2}), ui.Span{Text: "\uFFFC", ObjectWidth: 4})
				}
				linkColor := palette.LinkInk()
				bg := linkColor.Alpha(0.12)
				if hoveredRefs[key] {
					if palette.Dark {
						linkColor = linkColor.Mix(palette.Foreground, 0.42)
					} else {
						linkColor = linkColor.Mix(palette.Foreground, 0.16)
					}
					bg = linkColor.Alpha(0.24)
				}
				for j := range spans {
					spans[j].Color, spans[j].Weight = linkColor, 500
					spans[j].Background = bg
					spans[j].Radius = 6
					spans[j].PaddingX = 6
					spans[j].PaddingY = 1
				}
			}
			inline := ui.RichText(c.Key(key), spans...)
			if piece.target != nil {
				nowHovered := inline.Hovered() || inline.FocusVisible()
				if nowHovered != hoveredRefs[key] {
					if nowHovered {
						hoveredRefs[key] = true
					} else {
						delete(hoveredRefs, key)
					}
					c.Invalidate()
				}
				if piece.target.Open != nil {
					referenceLink(inline, piece.target.Label, piece.target.Open)
				}
			}
			if piece.target != nil && i+1 < len(pieces) && referenceNeedsOuterSpace(pieces[i+1].text, false) {
				ui.RichText(c.Key(referenceKey{Index: -2 - i*2}), ui.Span{Text: "\uFFFC", ObjectWidth: 4})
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
		ui.Text(c.Key("reference-break").Key(i), "\n")
		key := referenceKey{Index: i, ID: ref.ID, TypeKey: ref.TypeKey}
		linkColor := palette.LinkInk()
		link := ui.RichText(c.Key("selected-reference").Key(key), ui.Span{
			Text:       name,
			Color:      linkColor,
			Weight:     500,
			Background: linkColor.Alpha(0.12),
			Radius:     6,
			PaddingX:   5,
			PaddingY:   1,
		})
		referenceLink(link, name, ref.Open)
	}
}

func referenceLink(el ui.Element, label string, open func()) {
	el.Role(ui.RoleLink).Label(label).Focusable().Cursor(ui.CursorPointer).OnClick(open)
}
