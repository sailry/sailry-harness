package conversation

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// Reference binds a saved mention to its controller-owned target opener.
// Canonical targets remain outside the renderer and its Turn contract.
type Reference struct {
	ID, Label string
	TypeKey   string // translation key for the target type on detached links
	Open      func()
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
