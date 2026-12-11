package conversation

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Reference binds a saved mention to its controller-owned target opener.
// Canonical targets remain outside the renderer and its Turn contract.
type Reference struct {
	ID, Label string
	TypeKey   string // translation key for the target type on detached links
	Open      func()
}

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

type referencePiece struct {
	text   string
	start  int
	target *Reference
}

type referenceKey struct {
	Index       int
	ID, TypeKey string
}

func referenceToken(label string) string {
	if strings.HasPrefix(label, "#") || strings.HasPrefix(label, "/") {
		return label
	}
	return "@" + strings.TrimPrefix(label, "@")
}

func uniqueReferenceStart(text, token string) int {
	start := strings.Index(text, token)
	if start < 0 || strings.Contains(text[start+1:], token) {
		return -1
	}
	// A picker chip is inserted between spaces (or at the text's edges).
	// Don't label an embedded substring as the picked mention.
	end := start + len(token)
	before, _ := utf8.DecodeLastRuneInString(text[:start])
	after, _ := utf8.DecodeRuneInString(text[end:])
	if start > 0 && !unicode.IsSpace(before) || end < len(text) && !unicode.IsSpace(after) {
		return -1
	}
	return start
}

// History saves the picked targets, not the chip positions. Only an isolated,
// unique occurrence with no competing target can be linked in the message.
// Keep uncertain text plain and expose the saved targets separately.
func referencePieces(text string, references []Reference) ([]referencePiece, []*Reference) {
	type match struct{ start, end, index int }
	var matches []match
	for i, ref := range references {
		if ref.Label != "" {
			token := referenceToken(ref.Label)
			if start := uniqueReferenceStart(text, token); start >= 0 {
				matches = append(matches, match{start, start + len(token), i})
			}
		}
	}
	slices.SortFunc(matches, func(a, b match) int { return cmp.Compare(a.start, b.start) })
	linked := make([]bool, len(references))
	var pieces []referencePiece
	offset, previousEnd := 0, 0
	for i, m := range matches {
		overlaps := m.start < previousEnd || i+1 < len(matches) && matches[i+1].start < m.end
		previousEnd = max(previousEnd, m.end)
		if overlaps {
			continue
		}
		if m.start > offset {
			pieces = append(pieces, referencePiece{text: text[offset:m.start], start: offset})
		}
		pieces = append(pieces, referencePiece{text: text[m.start:m.end], start: m.start, target: &references[m.index]})
		linked[m.index], offset = true, m.end
	}
	if offset < len(text) {
		pieces = append(pieces, referencePiece{text: text[offset:], start: offset})
	}
	var detached []*Reference
	for i, ref := range references {
		if !linked[i] && ref.Label != "" && ref.Open != nil {
			detached = append(detached, &references[i])
		}
	}
	return pieces, detached
}

func sliceSpans(spans []ui.Span, start, end int) []ui.Span {
	var out []ui.Span
	offset := 0
	for _, span := range spans {
		next := offset + len(span.Text)
		from, to := max(start, offset), min(end, next)
		if from < to {
			span.Text = span.Text[from-offset : to-offset]
			out = append(out, span)
		}
		offset = next
	}
	return out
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

func referenceNeedsOuterSpace(neighbor string, before bool) bool {
	if neighbor == "" {
		return false
	}
	var r rune
	if before {
		r, _ = utf8.DecodeLastRuneInString(neighbor)
		switch r {
		case ' ', '\t', '\n', '(', '（', '[', '【', '{', '「', '《':
			return false
		}
		return true
	}
	r, _ = utf8.DecodeRuneInString(neighbor)
	switch r {
	case ' ', '\t', '\n', '。', '，', '、', '；', '：', '！', '？', '.', ',', ';', ':', '!', '?', ')', '）', ']', '】', '}', '」', '》':
		return false
	}
	return true
}
