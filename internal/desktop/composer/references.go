//go:build !mygo1

package composer

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The @ and / pickers and the inline chips: typing @ or / at the caret opens
// a picker over the surface listing the page's rows the text after it
// matches; Up and Down move, Enter or Tab chooses, Escape closes it until the
// trigger changes, Backspace on an empty query goes back a page. A chosen
// reference becomes "@label" in the draft, drawn as a chip (the emphasis
// color, medium weight) and deleted whole by Backspace; commands put their
// prompt in the draft or choose the mode, the model or the effort.

// refState is the pickers' state.
type refState struct {
	shown     bool
	at        trigger
	dismissed trigger
	path      []Reference // the pages entered, innermost last
	sel       int
	// pointer is where the pointer was last seen over a row, in window
	// DIPs, once pointed: a row takes the selection as the pointer moves,
	// not while it rests where the picker opened or the rows scroll under it.
	pointer [2]int
	pointed bool
}

// trigger is the @ or / being typed: where its marker is in the draft (in
// runes), the marker, and the text after it up to the caret.
type trigger struct {
	start  int
	marker rune
	query  string
	ok     bool
}

// parseTrigger finds the nearest @ or / before the caret with no whitespace
// between it and the caret, regardless of adjacent text before the marker or
// after the caret. The caret and start count runes; the draft is scanned in
// place, as this runs every frame however long the draft is.
func parseTrigger(text string, caret int) trigger {
	if caret < 0 {
		return trigger{}
	}
	end, count := 0, 0
	for ; count < caret && end < len(text); count++ {
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	if count < caret {
		return trigger{}
	}
	for at, index := end, caret; at > 0; {
		r, size := utf8.DecodeLastRuneInString(text[:at])
		at -= size
		index--
		if r != '@' && r != '/' {
			if unicode.IsSpace(r) {
				return trigger{}
			}
			continue
		}
		return trigger{start: index, marker: r, query: text[at+size : end], ok: true}
	}
	return trigger{}
}

// tokenParts splits a reference into its inline marker ('@' or '/') and label body.
func tokenParts(r Reference) (byte, string) {
	if strings.HasPrefix(r.Label, "/") {
		return '/', strings.TrimPrefix(r.Label, "/")
	}
	return '@', strings.TrimPrefix(r.Label, "@")
}

// token is a reference's text in the draft.
func token(r Reference) string {
	marker, label := tokenParts(r)
	return string(marker) + label
}

// tokenAt is the byte offset in text, from from on, of the next whole
// "@label" or "/label" token, or -1; it matches as token does without building it.
func tokenAt(text string, r Reference, from int) int {
	marker, label := tokenParts(r)
	for from < len(text) {
		at := strings.IndexByte(text[from:], marker)
		if at < 0 {
			return -1
		}
		from += at
		if strings.HasPrefix(text[from+1:], label) {
			return from
		}
		from++
	}
	return -1
}

// chipped reports whether the reference's chip is still in the draft.
func (s *State) chipped(r Reference) bool {
	if r.chipStarts != nil {
		return len(r.chipStarts) > 0
	}
	return s.untrackedTokenAt(r, 0) >= 0
}

func (s *State) untrackedTokenAt(r Reference, from int) int {
	for at := tokenAt(s.Draft, r, from); at >= 0; at = tokenAt(s.Draft, r, at+1) {
		if s.referenceDraft == "" || !s.hasChipStart(utf8.RuneCountInString(s.Draft[:at])) {
			return at
		}
	}
	return -1
}

// rowKey keys a picker row by its owning page's Source, its Kind and its ID
// together, so rows from independent owners that share a bare ID (a files
// row and a same-named plugin) never collide into one framework state.
type rowKey struct {
	source string
	kind   ReferenceKind
	id     string
}

func refKey(r Reference) rowKey { return rowKey{source: r.Source, kind: r.Kind, id: r.ID} }

// active are the references whose chip is still in the draft.
func (s *State) active() []Reference {
	s.syncChipPositions(-1)
	var out []Reference
	for _, r := range s.References {
		if s.chipped(r) {
			out = append(out, r)
		}
	}
	return out
}

// syncReferences forgets the references whose chip was deleted.
func (s *State) syncReferences() {
	s.syncChipPositions(-1)
	if slices.ContainsFunc(s.References, func(r Reference) bool { return !s.chipped(r) }) {
		s.References = s.active()
	}
}

// chips styles every reference's token in the draft as a chip: Kit's
// inline token, as MyGo TextRanges (the text area draws no inline
// elements). Ranges count runes; the draft is scanned in place each frame.
func (s *State) chips(c *ui.Context, area ui.Element) {
	if len(s.References) == 0 {
		return
	}
	link := theme.Of(c).LinkInk()
	s.chipRanges(func(start, end int) {
		area.TextRanges(ui.TextRange{Start: start, End: end, Color: link, Weight: 500})
	})
}

// chipRanges yields the rune range of every reference's token in the draft.
func (s *State) chipRanges(yield func(start, end int)) {
	for _, r := range s.References {
		_, label := tokenParts(r)
		size, runes := 1+len(label), 1+utf8.RuneCountInString(label)
		if r.chipStarts != nil {
			for _, start := range r.chipStarts {
				yield(start, start+runes)
			}
			continue
		}
		index, from := 0, 0
		for at := s.untrackedTokenAt(r, 0); at >= 0; at = s.untrackedTokenAt(r, from) {
			index += utf8.RuneCountInString(s.Draft[from:at])
			yield(index, index+runes)
			index += runes
			from = at + size
		}
	}
}

type chipSpan struct {
	start, end int
	ref        Reference
}

// chipOccurrences returns every active @mention chip span in the draft, sorted by start rune offset.
func (s *State) chipOccurrences() []chipSpan {
	if len(s.References) == 0 {
		return nil
	}
	var spans []chipSpan
	for _, r := range s.References {
		_, label := tokenParts(r)
		if label == "" {
			continue
		}
		size, runes := 1+len(label), 1+utf8.RuneCountInString(label)
		if r.chipStarts != nil {
			for _, start := range r.chipStarts {
				spans = append(spans, chipSpan{start: start, end: start + runes, ref: r})
			}
			continue
		}
		index, from := 0, 0
		for at := s.untrackedTokenAt(r, 0); at >= 0; at = s.untrackedTokenAt(r, from) {
			index += utf8.RuneCountInString(s.Draft[from:at])
			spans = append(spans, chipSpan{start: index, end: index + runes, ref: r})
			index += runes
			from = at + size
		}
	}
	slices.SortFunc(spans, func(a, b chipSpan) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return a.end - b.end
	})
	return spans
}

func (s *State) chipContaining(caret int) (chipSpan, bool) {
	for _, sp := range s.chipOccurrences() {
		if sp.start < caret && caret < sp.end {
			return sp, true
		}
	}
	return chipSpan{}, false
}

func (s *State) hasExactChipSpan(start, end int) bool {
	for _, sp := range s.chipOccurrences() {
		if sp.start == start && sp.end == end {
			return true
		}
	}
	return false
}

func (s *State) hasChipAt(start int) bool {
	if s.hasChipStart(start) {
		return true
	}
	for _, sp := range s.chipOccurrences() {
		if sp.start == start {
			return true
		}
	}
	return false
}

func (s *State) removeChipSpan(start, end int) bool {
	rs := []rune(s.Draft)
	if start < 0 || end > len(rs) || start >= end {
		return false
	}
	delEnd := end
	if delEnd < len(rs) && rs[delEnd] == ' ' {
		delEnd++
	} else if start > 0 && rs[start-1] == ' ' && delEnd == len(rs) {
		start--
	}
	s.Draft = string(rs[:start]) + string(rs[delEnd:])
	s.editChipPositions(start, delEnd, 0)
	s.syncReferences()
	return true
}

func runeOffsetToUTF16(s string, runeIdx int) int {
	units, count := 0, 0
	for _, r := range s {
		if count >= runeIdx {
			break
		}
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		count++
	}
	return units
}

// drawInlineChipPills paints rounded pill backgrounds behind @mention chips
// inside the composer's TextAreaBase. When an exact chip is selected, it hides
// the native sharp selection rectangle and paints a highlighted rounded pill.
func (s *State) drawInlineChipPills(c *ui.Context, area ui.Element, selStart, selEnd int) {
	spans := s.chipOccurrences()
	if len(spans) == 0 {
		return
	}
	p := theme.Of(c)
	bounds := area.LayoutBounds()
	scrolled := bounds.H > 0 && s.draftLines.Height() > bounds.H+2
	chipSelected := false
	if selStart < selEnd {
		for _, sp := range spans {
			if sp.start == selStart && sp.end == selEnd {
				chipSelected = true
				break
			}
		}
	}
	if chipSelected && !scrolled {
		area.SelectionColor(ui.Transparent)
	}
	draft := s.Draft
	const padX = float32(4)
	type relPill struct {
		rect  ui.Rect
		start int
		end   int
	}
	type pillCache struct {
		draft    string
		contentW float32
		linesH   float32
		spanHash uint64
		pills    []relPill
	}
	cache := ui.Local(area, "chip-pills", func() pillCache { return pillCache{} })
	spanHash := uint64(len(spans))
	for _, sp := range spans {
		spanHash = spanHash*1099511628211 ^ uint64(sp.start)
		spanHash = spanHash*1099511628211 ^ uint64(sp.end)
	}
	area.Draw(func(pt *ui.Painter, r ui.Rect) {
		linesH := s.draftLines.Height()
		if r.W <= padX*2 || linesH > r.H+2 {
			return
		}
		contentW := r.W - padX*2
		if cache.draft != draft || cache.contentW != contentW || cache.linesH != linesH || cache.spanHash != spanHash {
			var built []relPill
			font := ui.Font{Size: 14, LineHeight: 1.5}
			paras := strings.Split(draft, "\n")
			paraStart := 0
			const pillPadX = float32(3)
			const minPillGap = float32(3)
			for pi, para := range paras {
				paraRunes := utf8.RuneCountInString(para)
				paraEnd := paraStart + paraRunes
				var local []chipSpan
				for _, sp := range spans {
					if sp.end <= paraStart || sp.start >= paraEnd {
						continue
					}
					local = append(local, sp)
				}
				if len(local) > 0 && para != "" {
					rs := []rune(para)
					var rich []ui.Span
					cursor := 0
					for _, sp := range local {
						ls := max(sp.start-paraStart, 0)
						le := min(sp.end-paraStart, paraRunes)
						if le <= cursor {
							continue
						}
						if ls < cursor {
							ls = cursor
						}
						if ls > cursor {
							rich = append(rich, ui.Span{Text: string(rs[cursor:ls])})
						}
						if le > ls {
							rich = append(rich, ui.Span{Text: string(rs[ls:le]), Weight: 500})
						}
						cursor = le
					}
					if cursor < paraRunes {
						rich = append(rich, ui.Span{Text: string(rs[cursor:])})
					}
					layout := ui.ShapeRichText(rich, font, contentW)
					paraTop := s.draftLines.Top(pi)
					startIdx := len(built)
					for _, sp := range local {
						ls := max(sp.start-paraStart, 0)
						le := min(sp.end-paraStart, paraRunes)
						if le <= ls {
							continue
						}
						uStart := runeOffsetToUTF16(para, ls)
						uEnd := runeOffsetToUTF16(para, le)
						rects := layout.SelectionRects(ui.TextInputRange{Start: uStart, End: uEnd})
						for _, sr := range rects {
							x0 := max(float32(0), padX+sr.X-pillPadX)
							x1 := min(r.W, padX+sr.X+sr.W+pillPadX)
							pillRect := ui.Rect{
								X: x0,
								Y: paraTop + sr.Y + 1,
								W: max(x1-x0, 0),
								H: max(sr.H-2, 0),
							}
							if pillRect.W <= 0 || pillRect.H <= 0 {
								continue
							}
							built = append(built, relPill{rect: pillRect, start: sp.start, end: sp.end})
						}
					}
					// Prevent adjacent inline @mention pills on the same line from
					// overlapping across a single space and keep a clean visual gap.
					for i := startIdx; i+1 < len(built); i++ {
						a, b := &built[i].rect, &built[i+1].rect
						if a.Y+a.H <= b.Y || b.Y+b.H <= a.Y {
							continue
						}
						aRight := a.X + a.W
						if gap := b.X - aRight; gap < minPillGap {
							mid := (aRight + b.X) / 2
							half := minPillGap / 2
							newARight := max(a.X+2, mid-half)
							newBLeft := min(b.X+b.W-2, mid+half)
							a.W = max(newARight-a.X, 0)
							bRight := b.X + b.W
							b.X = newBLeft
							b.W = max(bRight-b.X, 0)
						}
					}
				}
				paraStart = paraEnd + 1
			}
			*cache = pillCache{draft: draft, contentW: contentW, linesH: linesH, spanHash: spanHash, pills: built}
		}
		link := p.LinkInk()
		for _, pill := range cache.pills {
			rect := ui.Rect{X: r.X + pill.rect.X, Y: r.Y + pill.rect.Y, W: pill.rect.W, H: pill.rect.H}
			if rect.W <= 0 || rect.H <= 0 {
				continue
			}
			selected := selStart == pill.start && selEnd == pill.end
			fill := link.Alpha(0.12)
			stroke := link.Alpha(0.22)
			if selected {
				fill = link.Alpha(0.24)
				stroke = link.Alpha(0.55)
			}
			pt.Fill(rect, fill, 6)
			pt.Stroke(rect, stroke, 6, 1)
		}
	})
}

// deleteChip deletes a whole chip with Backspace at its end or while selected,
// as an inline token is one character.
func (s *State) deleteChip(start, end int, k ui.TextKey) bool {
	if len(s.References) == 0 {
		return false
	}
	s.syncChipPositions(-1)
	rs := []rune(k.Text())
	if start < end && s.hasExactChipSpan(start, end) && start >= 0 && end <= len(rs) {
		s.Draft = string(rs[:start]) + string(rs[end:])
		s.editChipPositions(start, end, 0)
		s.syncReferences()
		k.SetText(s.Draft)
		s.caret = start
		return true
	}
	if start != end {
		return false
	}
	for _, r := range s.References {
		t := []rune(token(r))
		from := end - len(t)
		if from < 0 || end > len(rs) {
			continue
		}
		if r.chipStarts != nil && !slices.Contains(r.chipStarts, from) || r.chipStarts == nil && s.hasChipStart(from) {
			continue
		}
		if slices.Equal(rs[from:end], t) {
			s.Draft = string(rs[:from]) + string(rs[end:])
			s.editChipPositions(from, end, 0)
			s.syncReferences()
			k.SetText(s.Draft)
			s.caret = from
			return true
		}
	}
	return false
}

// deleteChipForward deletes a whole chip with Delete at its start or while selected.
func (s *State) deleteChipForward(start, end int, k ui.TextKey) bool {
	if len(s.References) == 0 {
		return false
	}
	s.syncChipPositions(-1)
	rs := []rune(k.Text())
	if start < end && s.hasExactChipSpan(start, end) && start >= 0 && end <= len(rs) {
		s.Draft = string(rs[:start]) + string(rs[end:])
		s.editChipPositions(start, end, 0)
		s.syncReferences()
		k.SetText(s.Draft)
		s.caret = start
		return true
	}
	if start != end {
		return false
	}
	for _, sp := range s.chipOccurrences() {
		if sp.start == start && sp.end <= len(rs) {
			s.Draft = string(rs[:sp.start]) + string(rs[sp.end:])
			s.editChipPositions(sp.start, sp.end, 0)
			s.syncReferences()
			k.SetText(s.Draft)
			s.caret = sp.start
			return true
		}
	}
	return false
}

// OnReferencePage lets a lazy provider discard reads once its page closes.
func (s *State) OnReferencePage(source, id string) bool {
	if !s.ref.shown || len(s.ref.path) == 0 {
		return false
	}
	page := s.ref.path[len(s.ref.path)-1]
	return page.Source == source && page.ID == id
}

// rows are the picker's current page filtered by the query: the root's
// for the marker, or the page entered; a folder starts with Select
// current (reference_select_current).
func (s *State) rows(c *ui.Context, ctx *Context) []Reference {
	st := &s.ref
	q := strings.ToLower(st.at.query)
	var list []Reference
	switch {
	case len(st.path) > 0:
		page := st.path[len(st.path)-1]
		if page.Kind == Page && page.ID == "reasoning" && s.nativeLongTask(ctx, s.Chosen(ctx.Models)) {
			return nil
		}
		if len(st.path) == 1 && (isRosterPage(page) || isProjectsPage(page) || isEntityPage(page)) {
			// These listings can change while their page is open.
			if i := slices.IndexFunc(ctx.References, func(r Reference) bool { return refKey(r) == refKey(page) }); i >= 0 {
				page = ctx.References[i]
			} else {
				page.Children = nil
			}
		}
		if isProjectsPage(page) {
			return appendProjectMatches(nil, c, page.Children, q, "")
		}
		if s.referenceChildren != nil {
			if children, ok := s.referenceChildren(page); ok {
				page.Children = children
			}
		}
		if page.Kind == Folder {
			list = append(list, Reference{ID: page.ID, Kind: Folder, Label: "reference_select_current", Key: true,
				Description: label(c, page), Icon: icons.Folder, Insert: page.Label})
		}
		list = append(list, page.Children...)
	case st.at.marker == '/':
		list = ctx.Commands
		persistent := s.nativeLongTask(ctx, s.Chosen(ctx.Models))
		if ctx.modeHidden() || ctx.HideModelPicker || persistent {
			list = slices.DeleteFunc(slices.Clone(list), func(r Reference) bool {
				if persistent && (r.Kind == EffortCommand || r.Kind == Page && r.ID == "reasoning") {
					return true
				}
				if ctx.modeHidden() && r.Kind == ModeCommand {
					return true
				}
				if ctx.HideModelPicker && (r.Kind == ModelCommand || r.Kind == EffortCommand ||
					r.Kind == Page && (r.ID == "model" || r.ID == "reasoning")) {
					return true
				}
				return false
			})
		}
	default:
		return rootReferences(c, ctx, q)
	}
	if q == "" {
		return list
	}
	var out []Reference
	for _, r := range list {
		if matchesReference(c, r, q) {
			out = append(out, r)
		}
	}
	return out
}

// rootReferences searches the supplied roles and projects as well as the root.
// It never opens a page or reads any of its dynamic rows.
func rootReferences(c *ui.Context, ctx *Context, q string) []Reference {
	botMembers := ctx.DiscussionOnly || ctx.FixedRecipient.Team != "" || ctx.ShowRosterAtRoot
	if q == "" && !botMembers && len(ctx.GroupChatTeams) == 0 && !slices.ContainsFunc(ctx.References, Reference.isScoped) {
		return ctx.References
	}
	var rows []Reference
	appendMembers := func() {
		for _, r := range ctx.GroupChatTeams {
			if r.Kind == TeamReference && matchesReference(c, r, q) {
				r.Group = "teams_groups"
				rows = append(rows, r)
			}
		}
		for _, r := range ctx.References {
			switch {
			case r.Kind == Agent && matchesReference(c, r, q):
				r.Group = "teams_roles"
				rows = append(rows, r)
			case (q != "" || botMembers) && isRosterPage(r):
				for _, child := range r.Children {
					if child.Kind == Agent && matchesReference(c, child, q) {
						child.Group = "teams_roles"
						rows = append(rows, child)
					}
				}
			}
		}
	}
	if botMembers {
		// In group chats and team Bot chats, list every mentionable team and
		// role at the top so typing @ immediately exposes all room members.
		appendMembers()
	}
	for _, r := range ctx.References {
		if botMembers && isRosterPage(r) {
			continue
		}
		if !r.isScoped() && matchesReference(c, r, q) {
			rows = append(rows, r)
		}
	}
	if !botMembers {
		for _, r := range ctx.References {
			switch {
			case r.Kind == Agent && matchesReference(c, r, q):
				r.Group = "teams_roles"
				rows = append(rows, r)
			case q != "" && isRosterPage(r):
				for _, child := range r.Children {
					if child.Kind == Agent && matchesReference(c, child, q) {
						child.Group = "teams_roles"
						rows = append(rows, child)
					}
				}
			}
		}
		for _, r := range ctx.GroupChatTeams {
			if r.Kind == TeamReference && matchesReference(c, r, q) {
				r.Group = "teams_groups"
				rows = append(rows, r)
			}
		}
	}
	if q != "" {
		for _, r := range ctx.References {
			if isProjectsPage(r) {
				rows = appendProjectMatches(rows, c, r.Children, q, "projects")
			}
			if isEntityPage(r) {
				group := r.Label
				for _, child := range r.Children {
					if matchesReference(c, child, q) {
						child.Group = group
						child.GroupLiteral = !r.Key
						rows = append(rows, child)
					}
				}
			}
		}
	}
	return rows
}

func isEntityPage(r Reference) bool {
	return r.Kind == Page && strings.HasPrefix(r.Source, "entity:")
}

func appendProjectMatches(rows []Reference, c *ui.Context, projects []Reference, q, group string) []Reference {
	for _, r := range projects {
		if r.Kind == ProjectReference && matchesReference(c, r, q) {
			r.Group = group
			rows = append(rows, r)
		}
	}
	return rows
}

func matchesReference(c *ui.Context, r Reference, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(label(c, r)), q) ||
		strings.Contains(strings.ToLower(description(c, r)), q) ||
		strings.Contains(strings.ToLower(r.Badge), q) ||
		strings.Contains(strings.ToLower(r.Alias), q)
}

func label(c *ui.Context, r Reference) string {
	if r.Key && !strings.HasPrefix(r.Label, "/") {
		return i18n.T(c, r.Label)
	}
	return r.Label
}

func description(c *ui.Context, r Reference) string {
	if r.Key && r.Description != "" && !(r.Kind == Entity && r.Label == "reference_select_current") {
		return i18n.T(c, r.Description)
	}
	if r.Description == "" && r.Kind == NewSession {
		return i18n.T(c, "chat_new")
	}
	return r.Description
}

// applyTrigger updates the picker state from the parsed trigger at the caret:
// a new trigger opens the picker at its root; Escape's dismissal holds until
// the trigger moves or changes marker.
func (s *State) applyTrigger(t trigger) {
	st := &s.ref
	if t.ok && (t.marker == '@' || t.marker == '/') && s.hasChipAt(t.start) {
		t = trigger{}
	}
	if t.start != st.at.start || t.marker != st.at.marker || t.ok != st.at.ok {
		st.path, st.sel = nil, 0
		if t.start != st.dismissed.start || t.marker != st.dismissed.marker {
			st.dismissed = trigger{}
		}
	}
	if t.query != st.at.query {
		st.sel = 0
	}
	st.at = t
	st.shown = t.ok && !(st.dismissed.ok && st.dismissed.start == t.start && st.dismissed.marker == t.marker)
}

// trackTrigger follows the trigger at the caret.
func (s *State) trackTrigger(area ui.Element) {
	selStart, caret := area.TextSelection()
	if selStart != caret {
		s.applyTrigger(trigger{})
		return
	}
	s.applyTrigger(parseTrigger(s.Draft, caret))
}

// keyCaret infers the current rune caret offset inside after from the last
// observed draft (before) and selection (selStart, selEnd). When text changed
// since the last frame, the common prefix/suffix locates the edit; repeated
// characters disambiguate using the prior selection.
func keyCaret(before, after string, selStart, selEnd int) int {
	newLen := utf8.RuneCountInString(after)
	if before == after {
		return min(max(selEnd, 0), newLen)
	}
	oldLen := utf8.RuneCountInString(before)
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
	shorter := min(oldLen, newLen)
	if prefix+suffix <= shorter {
		return newLen - suffix
	}
	low := shorter - suffix
	if newLen >= oldLen {
		p := min(max(selStart, low), prefix)
		return p + (newLen - oldLen)
	}
	return min(max(selEnd-(oldLen-newLen), low), prefix)
}

// stepSelection tracks single-rune Left/Right caret steps between frames when
// multiple keys arrive before the next render pass.
func stepSelection(text string, selStart, selEnd int, key ui.Key) (int, int) {
	switch key {
	case ui.KeyLeft:
		if selStart < selEnd {
			return selStart, selStart
		}
		next := max(0, selStart-1)
		return next, next
	case ui.KeyRight:
		if selStart < selEnd {
			return selEnd, selEnd
		}
		next := min(utf8.RuneCountInString(text), selEnd+1)
		return next, next
	}
	return selStart, selEnd
}

// replace puts with in place of the trigger, the caret after it.
func (s *State) replace(with string) {
	s.syncChipPositions(-1)
	rs := []rune(s.Draft)
	t := s.ref.at
	end := min(t.start+1+utf8.RuneCountInString(t.query), len(rs))
	s.Draft = string(rs[:t.start]) + with + string(rs[end:])
	size := utf8.RuneCountInString(with)
	s.editChipPositions(t.start, end, size)
	s.caret = t.start + size
	s.focus = true
}

func isRosterPage(r Reference) bool   { return r.Kind == Page && r.ID == "agents" }
func isProjectsPage(r Reference) bool { return r.Kind == Page && r.ID == "projects" }

func (r Reference) isRecipient() bool { return r.Kind == Agent || r.Kind == TeamReference }
func (r Reference) isScoped() bool    { return r.isRecipient() || r.Kind == ProjectReference }

// offeredReference resolves the row by ID against the current choices, not
// the copy held by an open page or the name shown in the draft.
func (ctx *Context) offeredReference(r Reference) (Reference, bool) {
	if r.ID == "" {
		return Reference{}, false
	}
	matches := func(row Reference) bool { return row.Kind == r.Kind && row.ID == r.ID }
	if r.Kind == TeamReference {
		if i := slices.IndexFunc(ctx.GroupChatTeams, matches); i >= 0 {
			return ctx.GroupChatTeams[i], true
		}
		return Reference{}, false
	}
	for _, row := range ctx.References {
		if r.Kind == Agent && matches(row) {
			return row, true
		}
		if (r.Kind == Agent && isRosterPage(row)) || (r.Kind == ProjectReference && isProjectsPage(row)) {
			if i := slices.IndexFunc(row.Children, matches); i >= 0 {
				return row.Children[i], true
			}
		}
	}
	return Reference{}, false
}

// choose carries out a row.
func (s *State) choose(c *ui.Context, ctx *Context, actions Actions, r Reference) {
	st := &s.ref
	stale := ctx.Stale != nil && ctx.Stale(r)
	scoped := r.isScoped()
	if scoped && !stale {
		if ctx.Readonly || st.at.marker != '@' {
			return
		}
		current, ok := ctx.offeredReference(r)
		r, stale = current, !ok
	}
	if stale {
		// The row is no longer available: say so and show the picker's root.
		s.inFrame(c, func(c *ui.Context) { kit.Toast(c, kit.Failed, i18n.T(c, "reference_stale")) })
		st.path, st.sel = nil, 0
		return
	}
	trackChips := s.referenceDraft != "" || r.Kind == ProjectReference || r.Kind == Entity ||
		slices.ContainsFunc(ctx.References, isProjectsPage) || slices.ContainsFunc(ctx.References, isEntityPage)
	if scoped {
		if s.chip(c, ctx, r, trackChips || ctx.GroupMemberMentions) {
			st.shown, st.at = false, trigger{}
		}
		st.path = nil
		return
	}
	if s.pluginCommand != nil {
		if replacement, handled := s.pluginCommand(r); handled {
			s.replace(replacement)
			st.shown, st.at, st.path = false, trigger{}, nil
			return
		}
	}
	closePicker := true
	switch r.Kind {
	case Page, Folder:
		if r.Kind == Folder && r.Insert != "" {
			// Select current: the folder itself.
			closePicker = s.chip(c, ctx, Reference{ID: r.ID, Kind: Folder, Label: r.Insert, Icon: icons.Folder}, trackChips)
			break
		}
		// Enter the page: the query starts over after the marker.
		s.replace(string(st.at.marker))
		st.at.query = ""
		st.path = append(st.path, r)
		st.sel = 0
		return
	case Prompt:
		// Enter chooses between frames: the prompt is put in the next one,
		// in its language.
		at := s.ref.at
		s.inFrame(c, func(c *ui.Context) {
			s.ref.at = at
			s.replace(i18n.T(c, r.Insert))
			s.ref.shown, s.ref.at = false, trigger{}
		})
	case ModeCommand:
		if !ctx.modeHidden() {
			for i, m := range Modes {
				if m.label == r.Insert {
					s.selectMode(ctx, Mode(i))
				}
			}
		}
		s.replace("")
	case ModelCommand:
		if r.Insert != s.Model && ctx.PreconnectModel != nil {
			ctx.PreconnectModel(r.Insert)
		}
		if r.Insert != s.Model || !s.nativeLongTask(ctx, s.Chosen(ctx.Models)) {
			s.Model, s.Effort = r.Insert, float64(defaultEffort(modelOf(ctx, r.Insert)))
		}
		s.replace("")
	case EffortCommand:
		model := s.Chosen(ctx.Models)
		if i := slices.Index(efforts(model), r.Insert); i >= 0 && !s.nativeLongTask(ctx, model) {
			s.Effort = float64(i)
		}
		s.replace("")
	case NewSession:
		s.clear()
		s.caret, s.focus = 0, true
		if ctx.NewSession != nil {
			ctx.NewSession()
		}
	case Compact:
		// The focus is what the draft already says after /compact.
		focus, typed := compactFocus(s.Draft)
		if typed {
			s.clear()
			s.caret, s.focus = 0, true
		} else {
			s.replace("")
		}
		s.compact(ctx, actions, focus)
	case AttachFiles:
		s.replace("")
		s.openFiles(c, ctx)
	default:
		if r.Kind == Entity && len(r.Children) > 0 {
			if ctx.Readonly || st.at.marker != '@' {
				return
			}
			s.insertEntities(r.Children)
			break
		}
		if r.Kind == Entity && r.Key && r.Label == "reference_select_current" {
			r.Label, r.Description, r.Key = r.Description, "", false
		}
		if r.Kind == Database && r.Key && r.Insert != "" {
			// Select current: the database page itself.
			r.Label, r.Description, r.Key = r.Insert, "", false
		}
		closePicker = s.chip(c, ctx, r, trackChips || ctx.GroupMemberMentions)
	}
	if closePicker {
		st.shown, st.at = false, trigger{}
	}
	st.path = nil
}

// Insert the selection in one text edit, recording each occurrence separately
// even when multiple items have the same label. No proxy/group is submitted.
func (s *State) insertEntities(rows []Reference) {
	var text strings.Builder
	starts := make([]int, len(rows))
	at := s.ref.at.start
	for i, row := range rows {
		starts[i] = at
		part := token(row) + " "
		text.WriteString(part)
		at += utf8.RuneCountInString(part)
	}
	s.replace(text.String())
	s.referenceDraft = s.Draft
	byID := make(map[string]int)
	for i, row := range s.References {
		if row.Kind == Entity {
			byID[row.ID] = i
		}
	}
	for i, row := range rows {
		if j, ok := byID[row.ID]; ok {
			ref := &s.References[j]
			ref.chipStarts = append(slices.Clone(ref.chipStarts), starts[i])
			continue
		}
		row.chipStarts = []int{starts[i]}
		byID[row.ID] = len(s.References)
		s.References = append(s.References, row)
	}
}

func (s *State) dropEntity(ctx *Context, row Reference) {
	rows := row.Children
	if len(rows) == 0 {
		rows = []Reference{row}
	}
	for _, ref := range rows {
		if ctx.Readonly || ref.Kind != Entity || ref.Insert == "" || ctx.Stale != nil && ctx.Stale(ref) {
			return
		}
	}
	if last, _ := utf8.DecodeLastRuneInString(s.Draft); s.Draft != "" && !unicode.IsSpace(last) {
		s.Draft += " "
	}
	s.ref.at = trigger{start: utf8.RuneCountInString(s.Draft), marker: '@'}
	s.insertEntities(rows)
	s.ref.shown, s.ref.at, s.ref.path = false, trigger{}, nil
}

// compactFocus reads a draft that starts with the whole /compact command:
// the text after it is what the compaction keeps in focus, "" for none
// (compaction::focus). typed reports that the draft is such a command.
func compactFocus(draft string) (focus string, typed bool) {
	text := strings.TrimLeftFunc(draft, unicode.IsSpace)
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		end = len(text)
	}
	if text[:end] != "/compact" {
		return "", false
	}
	return strings.TrimSpace(text[end:]), true
}

// isNewSessionCommand reports whether the draft is the /new command alone.
func isNewSessionCommand(draft string) bool {
	return strings.TrimSpace(draft) == "/new"
}

// canStartNewSession reports whether the conversation offers /new.
func canStartNewSession(ctx *Context) bool {
	return ctx.NewSession != nil && slices.ContainsFunc(ctx.Commands, func(r Reference) bool { return r.Kind == NewSession })
}

// compacts reports whether the conversation offers /compact.
func compacts(ctx *Context) bool {
	return slices.ContainsFunc(ctx.Commands, func(r Reference) bool { return r.Kind == Compact })
}

// compact compacts the conversation, with the focus where the owner takes it.
func (s *State) compact(ctx *Context, actions Actions, focus string) {
	if ctx.Compact != nil {
		ctx.Compact(focus)
		return
	}
	actions.Compact()
}

// chip inserts an offered reference and enforces the recipient scope of the conversation.
func (s *State) chip(c *ui.Context, ctx *Context, r Reference, track bool) bool {
	if r.isRecipient() && !ctx.ExecutorMentions {
		s.syncReferences()
		for _, x := range s.References {
			if ctx.GroupMemberMentions && x.Kind == Agent && r.Kind == Agent {
				continue
			}
			if x.isRecipient() && (x.Kind != r.Kind || x.ID != r.ID) {
				s.inFrame(c, func(c *ui.Context) { kit.Toast(c, kit.Failed, i18n.T(c, "reference_one_recipient")) })
				return false
			}
		}
	}
	r.Label, r.Description, r.Key, r.Children = label(c, r), description(c, r), false, nil
	if r.Kind == Skill && s.ref.at.marker == '/' && !strings.HasPrefix(r.Label, "/") {
		r.Label = "/" + strings.TrimPrefix(r.Label, "@")
	}
	r.chipStarts = nil
	s.replace(token(r) + " ")
	i := slices.IndexFunc(s.References, func(x Reference) bool { return x.Kind == r.Kind && x.ID == r.ID })
	if i < 0 {
		if track {
			s.referenceDraft = s.Draft
			r.chipStarts = []int{s.ref.at.start}
		}
		s.References = append(s.References, r)
	} else if track && s.References[i].Label == r.Label {
		s.referenceDraft = s.Draft
		current := &s.References[i]
		current.chipStarts = append(slices.Clone(current.chipStarts), s.ref.at.start)
	}
	return true
}

// InsertMention places a recipient with the leading mentions and focuses the draft.
func (s *State) InsertMention(r Reference, groupMembers bool) bool {
	if s.pluginEdit.composing || !r.isRecipient() || strings.TrimSpace(r.Label) == "" {
		return false
	}
	s.syncReferences()
	for _, x := range s.References {
		if x.isRecipient() && x.Kind == r.Kind && x.ID == r.ID {
			s.ref = refState{}
			s.Focus()
			return true
		}
	}
	// Replace any existing recipient chip while preserving the draft's text
	// and non-recipient references (such as @project chips).
	for i := len(s.References) - 1; i >= 0; i-- {
		x := s.References[i]
		if !x.isRecipient() || groupMembers && r.Kind == Agent && x.Kind == Agent {
			continue
		}
		_, label := tokenParts(x)
		width := 1 + utf8.RuneCountInString(label)
		var starts []int
		if len(x.chipStarts) > 0 {
			starts = slices.Clone(x.chipStarts)
			slices.Sort(starts)
		} else {
			for at := s.untrackedTokenAt(x, 0); at >= 0; at = s.untrackedTokenAt(x, at+1) {
				starts = append(starts, utf8.RuneCountInString(s.Draft[:at]))
			}
		}
		rs := []rune(s.Draft)
		for j := len(starts) - 1; j >= 0; j-- {
			start := starts[j]
			end := start + width
			if start < 0 || end > len(rs) {
				continue
			}
			if end < len(rs) && rs[end] == ' ' {
				end++
			}
			rs = append(rs[:start], rs[end:]...)
			s.Draft = string(rs)
			s.editChipPositions(start, end, 0)
		}
		s.References = slices.Delete(s.References, i, i+1)
	}
	r.Key, r.Children, r.chipStarts = false, nil, nil
	insert := token(r) + " "
	size := utf8.RuneCountInString(insert)
	rs := []rune(s.Draft)
	at := 0
	if groupMembers && r.Kind == Agent {
		for _, span := range s.chipOccurrences() {
			if span.start != at || span.ref.Kind != Agent {
				break
			}
			at = span.end
			for at < len(rs) && unicode.IsSpace(rs[at]) {
				at++
			}
		}
	}
	if at > 0 && !unicode.IsSpace(rs[at-1]) {
		insert = " " + insert
		size++
	}
	s.Draft = string(rs[:at]) + insert + string(rs[at:])
	s.editChipPositions(at, at, size)
	chipAt := at
	if strings.HasPrefix(insert, " ") {
		chipAt++
	}
	r.chipStarts = []int{chipAt}
	s.References = append(s.References, r)
	s.referenceDraft = s.Draft
	s.ref = refState{}
	s.pluginEdit.pending = nil
	s.caret = utf8.RuneCountInString(s.Draft)
	s.Focus()
	return true
}

// InsertReference places a reference that is not a recipient, as a
// module's entity, at the draft's end and focuses the draft. A reference
// already in the draft keeps its place.
func (s *State) InsertReference(r Reference) bool {
	if s.pluginEdit.composing || r.isRecipient() || strings.TrimSpace(r.Label) == "" {
		return false
	}
	s.syncReferences()
	for _, x := range s.References {
		if x.Kind == r.Kind && x.ID == r.ID {
			s.ref = refState{}
			s.Focus()
			return true
		}
	}
	if r.Kind == Entity && strings.HasPrefix(r.ID, "studio_template:") {
		s.removeReferencesByPrefixLocked("studio_template:")
	}
	r.Key, r.Children, r.chipStarts = false, nil, nil
	if s.Draft != "" && !strings.HasSuffix(s.Draft, " ") && !strings.HasSuffix(s.Draft, "\n") {
		s.Draft += " "
	}
	at := utf8.RuneCountInString(s.Draft)
	s.Draft += token(r) + " "
	r.chipStarts = []int{at}
	s.References = append(s.References, r)
	s.referenceDraft = s.Draft
	s.ref = refState{}
	s.pluginEdit.pending = nil
	s.caret = utf8.RuneCountInString(s.Draft)
	s.Focus()
	return true
}

// RemoveReferencesByPrefix removes every tracked Entity reference whose ID
// begins with prefix (splicing its "@label" chip and trailing space out of
// Draft while preserving user text and all other chips).
func (s *State) RemoveReferencesByPrefix(prefix string) bool {
	if s.pluginEdit.composing || strings.TrimSpace(prefix) == "" {
		return false
	}
	s.syncReferences()
	before := len(s.References)
	s.removeReferencesByPrefixLocked(prefix)
	if len(s.References) == before {
		return false
	}
	s.referenceDraft = s.Draft
	s.ref = refState{}
	s.pluginEdit.pending = nil
	if n := utf8.RuneCountInString(s.Draft); s.caret > n {
		s.caret = n
	}
	s.Focus()
	return true
}

func (s *State) removeReferencesByPrefixLocked(prefix string) {
	for i := len(s.References) - 1; i >= 0; i-- {
		x := s.References[i]
		if x.Kind != Entity || !strings.HasPrefix(x.ID, prefix) {
			continue
		}
		_, label := tokenParts(x)
		width := 1 + utf8.RuneCountInString(label)
		var starts []int
		if len(x.chipStarts) > 0 {
			starts = slices.Clone(x.chipStarts)
			slices.Sort(starts)
		} else {
			for at := s.untrackedTokenAt(x, 0); at >= 0; at = s.untrackedTokenAt(x, at+1) {
				starts = append(starts, utf8.RuneCountInString(s.Draft[:at]))
			}
		}
		rs := []rune(s.Draft)
		for j := len(starts) - 1; j >= 0; j-- {
			start := starts[j]
			end := start + width
			if start < 0 || end > len(rs) {
				continue
			}
			if end < len(rs) && rs[end] == ' ' {
				end++
			}
			rs = append(rs[:start], rs[end:]...)
			s.Draft = string(rs)
			s.editChipPositions(start, end, 0)
		}
		s.References = slices.Delete(s.References, i, i+1)
	}
}

func modelOf(ctx *Context, id string) Model {
	for _, m := range ctx.Models {
		if m.ID == id {
			return m
		}
	}
	return Model{}
}

// pickerKey takes the picker's keys from the draft.
func (s *State) pickerKey(c *ui.Context, ctx *Context, actions Actions, k ui.TextKey, caret int) bool {
	st := &s.ref
	text := k.Text()
	if len(st.path) == 0 && k.Key == ui.KeyEnter && k.Mods == 0 {
		if isNewSessionCommand(text) && canStartNewSession(ctx) {
			st.shown, st.path = false, nil
			return false
		}
		if _, typed := compactFocus(text); typed && compacts(ctx) {
			st.shown, st.path = false, nil
			return false
		}
	}
	marker := st.at.marker
	s.applyTrigger(parseTrigger(text, caret))
	if !st.shown || st.at.marker != marker {
		return false
	}
	rows := s.rows(c, ctx)
	switch {
	case k.Mods != 0:
		return false
	case k.Key == ui.KeyDown:
		st.sel = next(len(rows), st.sel, false)
	case k.Key == ui.KeyUp:
		st.sel = next(len(rows), st.sel, true)
	case k.Key == ui.KeyEnter || k.Key == ui.KeyTab:
		if st.sel < 0 || st.sel >= len(rows) {
			return k.Key == ui.KeyEnter
		}
		s.Draft = text
		s.choose(c, ctx, actions, rows[st.sel])
		if s.Draft != text {
			k.SetText(s.Draft)
		}
	case k.Key == ui.KeyEscape:
		st.dismissed, st.shown, st.path = st.at, false, nil
	case k.Key == ui.KeyBackspace && st.at.query == "" && len(st.path) > 0:
		st.path, st.sel = st.path[:len(st.path)-1], 0
	default:
		return false
	}
	return true
}

// referencePicker is a panel over the surface, as wide as it: rows 36 high
// under their group headings, 320 high at most. Its rows take no focus, so
// typing goes on in the draft.
func (s *State) referencePicker(c *ui.Context, ctx *Context, actions Actions, surface ui.Element) {
	st := &s.ref
	if s.area != (ui.Element{}) {
		s.trackTrigger(s.area)
		s.area = ui.Element{} // this pass's alone
	}
	visible := st.shown && !ctx.Readonly
	opened := visible && !s.referenceVisible
	s.referenceVisible = visible
	if opened {
		st.pointed = false
	}
	if opened && s.referencePickerOpen != nil {
		s.referencePickerOpen()
	}
	if !visible {
		return
	}
	p := theme.Of(c)
	rows := s.rows(c, ctx)
	if st.sel >= len(rows) {
		st.sel = 0
	}
	title := i18n.T(c, "reference_title")
	switch {
	case len(st.path) > 0:
		title = label(c, st.path[len(st.path)-1])
	case st.at.marker == '/':
		title = i18n.T(c, "composer_commands")
	}
	// As wide as the composer's surface, with no header or footer: the
	// keys move, choose and go back (Backspace on an empty query).
	width := surface.LayoutBounds().W
	if width <= 0 {
		w, _ := c.Size()
		width = min(340, w-48)
	}
	ui.Overlay(c, func() {
		kit.Floating(c, ui.Column(c.Key("reference-picker"))).AttachTo(surface, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, 4, 0).
			Width(width).Padding(4).Role(ui.RoleList).Label(title).Children(func() {
			if len(st.path) > 0 {
				back := ui.ButtonBase(c.Key("back")).Label(title).FillWidth().Height(28).PaddingX(8).Gap(6).Radius(p.Radius).
					Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.MutedForeground).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Separator())
				if back.Hovered() {
					back.Background(p.Hover).TextColor(p.Foreground)
				}
				back.Children(func() {
					ui.Icon(c, icons.ChevronLeft).FontSize(12).Shrink(0)
					ui.Text(c, title).FontSize(kit.CaptionFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
				}).OnClick(func() {
					st.path = st.path[:len(st.path)-1]
					st.sel = 0
					s.focus = true
				})
			}
			h := float32(max(len(rows), 1) * 36)
			for i, r := range rows {
				if r.Group != "" && (i == 0 || rows[i-1].Group != r.Group) {
					h += 28
					if i > 0 {
						h += 9
					}
				}
			}
			list := ui.Scroll(c.Key(len(st.path))).Height(min(h, 320))
			// An edge fades while rows lie past it, so a row that happens to
			// end at the bottom does not read as the list's last.
			scroll := ui.Local(list, "scroll", func() *ui.ScrollState { return &ui.ScrollState{} })
			list.TrackScroll(*scroll)
			kit.ScrollFadeMask(list, (*scroll).Y, (*scroll).MaxY, 180, 0.1)
			list.Children(func() {
				if len(rows) == 0 {
					ui.Text(c, i18n.T(c, "reference_empty")).FontSize(kit.RowFont).Padding(12).TextColor(p.MutedForeground)
					return
				}
				for i, r := range rows {
					if r.Group != "" && (i == 0 || rows[i-1].Group != r.Group) {
						if i > 0 {
							ui.Box(c.Key(fmt.Sprintf("group-sep-%d", i))).FillWidth().Height(1).Shrink(0).Margin(4, 8).Background(p.Separator())
						}
						heading := r.Group
						if !r.GroupLiteral {
							heading = i18n.T(c, r.Group)
						}
						ui.Text(c.Key(fmt.Sprintf("group-%d-%s", i, r.Group)), heading).FontSize(kit.CaptionFont).Height(28).Padding(10, 8, 0, 8).
							SingleLine().TextColor(p.HeadingInk())
					}
					s.referenceRow(c, ctx, actions, r, i)
				}
			})
		})
	})
}

// referenceRow is the icon, the label, its muted description, a chevron for a
// page.
func (s *State) referenceRow(c *ui.Context, ctx *Context, actions Actions, r Reference, i int) {
	p := theme.Of(c)
	st := &s.ref
	selected := i == st.sel
	name := label(c, r)
	b := ui.ButtonBase(c.Key(refKey(r))).Label(name).FillWidth().Height(36).PaddingX(8).Gap(8).Radius(p.Radius).Shrink(0).
		AlignItems(ui.Center).Role(ui.RoleOption).AccessSelected(selected).TabStop(false)
	if b.Hovered() {
		x, y, _ := b.PointerPosition()
		box := b.Bounds()
		at := [2]int{int(math.Round(float64(box.X + x))), int(math.Round(float64(box.Y + y)))}
		if st.pointed && at != st.pointer {
			st.sel = i
		}
		st.pointer, st.pointed = at, true
	}
	if selected {
		b.Background(p.Hover).TextColor(p.HoverForeground).ScrollIntoView()
	}
	icon := r.Icon
	if icon == nil {
		switch r.Kind {
		case TeamReference:
			icon = icons.Users
		case ProjectReference:
			icon = icons.Folder
		default:
			icon = icons.File
		}
	}
	b.Children(func() {
		ui.Box(c.Key("lead")).Size(20, 20).Shrink(0).Center().Children(func() {
			switch {
			case r.Kind == TeamReference:
				kit.SquadAvatar(c, r.ID, r.Members, 20)
			case r.Kind == Agent:
				kit.RoleAvatar(c, r.ID, r.Avatar, 20)
			case r.DotColor.A > 0:
				ui.Box(c.Key("dot")).Size(7, 7).Shrink(0).Radius(999).Background(r.DotColor)
			default:
				ui.Icon(c, icon).FontSize(16).Shrink(0).TextColor(p.MutedForeground)
			}
		})
		ui.Text(c, name).FontSize(kit.RowFont).SingleLine().Shrink(0).MaxWidth(240).Ellipsis("…")
		if d := description(c, r); d != "" {
			ui.Text(c, d).FontSize(kit.CaptionFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0).TextColor(p.Description())
		} else {
			ui.Spacer(c)
		}
		if r.Badge != "" {
			kit.Badge(c.Key("badge"), r.Badge, kit.Neutral)
		}
		if r.Kind == Page || (r.Kind == Folder && r.Insert == "") {
			ui.Icon(c, icons.ChevronRight).FontSize(12).Shrink(0).TextColor(p.MutedForeground)
		}
	}).OnClick(func() {
		s.choose(c, ctx, actions, r)
		s.focus = true
	})
}
