package composer

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (s *State) hasChipStart(at int) bool {
	return s.referenceDraft != "" && slices.ContainsFunc(s.References, func(r Reference) bool { return slices.Contains(r.chipStarts, at) })
}

// In a composer with project choices, a project and a recipient (or two
// projects) can share the same visible @label. Keep their chosen occurrences
// separate; matching labels in the draft cannot identify those chips.
func (s *State) editChipPositions(start, end, inserted int) {
	if s.referenceDraft == "" {
		return
	}
	shift := inserted - (end - start)
	for i, r := range s.References {
		if len(r.chipStarts) == 0 {
			continue
		}
		_, label := tokenParts(r)
		width := 1 + utf8.RuneCountInString(label)
		var starts []int
		for j, at := range r.chipStarts {
			switch {
			case at+width <= start:
				continue
			case at >= end:
				if shift == 0 {
					continue
				}
				if starts == nil {
					starts = slices.Clone(r.chipStarts)
				}
				starts[j] = at + shift
			default:
				if starts == nil {
					starts = slices.Clone(r.chipStarts)
				}
				starts[j] = -1
			}
		}
		if starts != nil {
			s.References[i].chipStarts = slices.DeleteFunc(starts, func(at int) bool { return at < 0 })
		}
	}
	s.referenceDraft = s.Draft
}

// The text area binds a value, not an edit range. Reconcile changes using the
// common edges; the caret disambiguates a deletion between identical chips.
func (s *State) syncChipPositions(caret int) {
	before, after := s.referenceDraft, s.Draft
	if before == after || before == "" {
		return
	}
	if !slices.ContainsFunc(s.References, func(r Reference) bool { return len(r.chipStarts) > 0 }) {
		s.referenceDraft = ""
		return
	}
	// The live owner can retain the submitted text without outer whitespace.
	if strings.TrimSpace(before) == after {
		leading := utf8.RuneCountInString(before) - utf8.RuneCountInString(strings.TrimLeftFunc(before, unicode.IsSpace))
		s.editChipPositions(0, leading, 0)
		return
	}
	var prefix, suffix int
	l, r := before, after
	for len(l) != 0 && len(r) != 0 {
		x, n := utf8.DecodeRuneInString(l)
		y, m := utf8.DecodeRuneInString(r)
		if x != y {
			break
		}
		prefix++
		l, r = l[n:], r[m:]
	}
	l, r = before, after
	for len(l) != 0 && len(r) != 0 {
		x, n := utf8.DecodeLastRuneInString(l)
		y, m := utf8.DecodeLastRuneInString(r)
		if x != y {
			break
		}
		suffix++
		l, r = l[:len(l)-n], r[:len(r)-m]
	}
	oldSize, newSize := utf8.RuneCountInString(before), utf8.RuneCountInString(after)
	if low := min(oldSize, newSize) - suffix; prefix > low {
		// The common prefix and suffix overlap for an insertion/deletion
		// in repeated text. Any edit in that overlap produces this value.
		if caret >= 0 {
			prefix = min(max(caret-max(newSize-oldSize, 0), low), prefix)
		}
		suffix = min(oldSize, newSize) - prefix
	}
	s.editChipPositions(prefix, oldSize-suffix, newSize-prefix-suffix)
}
