package composer

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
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
// color, rounded background) and deleted whole by Backspace; commands put their
// prompt in the draft or choose the mode, the model or the effort.

// refState is the pickers' state.
type refState struct {
	shown     bool
	at        trigger
	dismissed trigger
	path      []Reference // the pages entered, innermost last
	sel       int
	selection *ui.Signal[int] // Current picker mount, shared by pointer and keyboard navigation.
	pointer   ui.Point
	pointed   bool
	keyMoved  bool
}

func (st *refState) selectRow(i int) {
	st.sel = i
	if st.selection != nil {
		st.selection.Set(i)
	}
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

// Native ranges share the editor's rune offsets, wrapping and horizontal
// padding, so a chip is drawn and hit-tested with the text even while scrolling.
func (s *State) chips(c *ui.Context, area *ui.TextAreaElement, selection *ui.Signal[[2]int], settled *ui.Signal[uint64]) {
	// MyGo reapplies and repaints ranges on every publication, even nil.
	area.TextRanges(ui.NewMemoFunc(func() []ui.TextRange {
		settled.Get()
		sel := selection.Get()
		if len(s.References) == 0 {
			return nil
		}
		link := theme.Of(c).LinkInk()
		var ranges []ui.TextRange
		s.chipRanges(func(start, end int) {
			fill, stroke := float32(.12), float32(.22)
			if sel == [2]int{start, end} {
				fill, stroke = .24, .55
			}
			ranges = append(ranges, ui.TextRange{Start: start, End: end, Color: link, Background: link.Alpha(fill), BorderColor: link.Alpha(stroke), BorderWidth: 1, Radius: 6, PaddingX: 3})
		})
		return ranges
	}, slices.Equal[[]ui.TextRange]))
	area.Style(style.Dynamic(func() style.Attr {
		sel := selection.Get()
		settled.Get()
		if sel[0] < sel[1] && s.hasExactChipSpan(sel[0], sel[1]) {
			return style.SelectionColor(style.Transparent)
		}
		return style.Of()
	}))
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
			selected, ok := page, true
			if page.Source == "files" && ctx.FolderReference != nil {
				selected, ok = ctx.FolderReference(page.ID)
			}
			if ok {
				list = append(list, Reference{ID: selected.ID, Kind: Folder, Label: "reference_select_current", Key: true,
					Description: label(c, page), Icon: icons.Folder, Insert: selected.Label})
			}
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
		st.path, st.sel, st.pointed, st.keyMoved = nil, 0, false, false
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
func (s *State) trackTrigger(area *ui.TextAreaElement) {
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
		kit.Toast(c, kit.Failed, i18n.T(c, "reference_stale"))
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
		s.replace(i18n.T(c, r.Insert))
		s.ref.shown, s.ref.at = false, trigger{}
	case ModeCommand:
		if !ctx.modeHidden() {
			for i, m := range Modes {
				if m.label == r.Insert {
					s.selectMode(ctx, Mode(i))
					s.Refresh(ToolbarPart)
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
			s.Refresh(ToolbarPart)
		}
		s.replace("")
	case EffortCommand:
		model := s.Chosen(ctx.Models)
		if i := slices.Index(efforts(model), r.Insert); i >= 0 && !s.nativeLongTask(ctx, model) {
			s.Effort = float64(i)
			s.Refresh(ToolbarPart)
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
	defer s.Refresh(DraftPart)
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
				kit.Toast(c, kit.Failed, i18n.T(c, "reference_one_recipient"))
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
	defer s.Refresh(DraftPart)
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
	case k.Key == ui.KeyDown || k.Key == ui.KeyUp:
		st.keyMoved = true
		st.selectRow(next(len(rows), st.sel, k.Key == ui.KeyUp))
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

// A row keeps only visible data. The command payload and a page's children
// can change independently and are read from the current listing on click.
type pickerItem struct {
	rowKey
	index                                     int
	name, description, heading, badge, avatar string
	icon                                      *ui.SVG
	dot                                       style.Color
	next                                      bool
}

type pickerRow struct {
	pickerItem
	members []string
}

// Catalog deliveries can replace the entire command slice just because a
// session title changed. Do not case-fold and filter every skill description
// again when the searchable and visible fields are unchanged. Keep a private
// copy since a host may also edit the same slice in place.
func (s *State) pickerChanges(ctx *Context) func() uint64 {
	type filter struct {
		query                            string
		hideMode, hideModels, persistent bool
	}
	var last filter
	var commands []Reference
	var changed uint64
	return ui.NewMemo(func() uint64 {
		s.observe(ReferencesPart)
		s.observe(PickerCatalogPart)
		if s.ref.at.marker != '/' || len(s.ref.path) != 0 {
			commands = nil
			changed++
			return changed
		}
		current := filter{s.ref.at.query, ctx.modeHidden(), ctx.HideModelPicker, s.nativeLongTask(ctx, s.Chosen(ctx.Models))}
		same := commands != nil && slices.EqualFunc(commands, ctx.Commands, func(a, b Reference) bool {
			return refKey(a) == refKey(b) && a.Label == b.Label && a.Key == b.Key && a.Description == b.Description &&
				a.Icon == b.Icon && a.Avatar == b.Avatar && a.Alias == b.Alias && a.Badge == b.Badge && a.DotColor == b.DotColor &&
				a.Group == b.Group && a.GroupLiteral == b.GroupLiteral && a.Insert == b.Insert && slices.Equal(a.Members, b.Members)
		})
		if !same {
			// A non-nil empty snapshot distinguishes a loaded empty root
			// from returning to the root after navigating to a child.
			commands = append([]Reference{}, ctx.Commands...)
			for i := range commands {
				commands[i].Children = nil
				commands[i].chipStarts = nil
				commands[i].Members = slices.Clone(commands[i].Members)
			}
		}
		if !same || current != last {
			last = current
			changed++
		}
		return changed
	}).Get
}

func (s *State) pickerRows(c *ui.Context, ctx *Context) []pickerRow {
	rows := s.rows(c, ctx)
	items := make([]pickerRow, len(rows))
	for i, r := range rows {
		item := pickerItem{rowKey: refKey(r), index: i, name: label(c, r), description: description(c, r),
			badge: r.Badge, avatar: r.Avatar, icon: r.Icon, dot: r.DotColor,
			next: r.Kind == Page || r.Kind == Folder && r.Insert == ""}
		if r.Group != "" && (i == 0 || rows[i-1].Group != r.Group) {
			item.heading = r.Group
			if !r.GroupLiteral {
				item.heading = i18n.T(c, r.Group)
			}
		}
		items[i] = pickerRow{item, slices.Clone(r.Members)}
	}
	return items
}

// Mount one layer and scroll owner for the lifetime of the open picker.
// General deliveries also publish ReferencesPart, including during a stream.
func (s *State) referencePicker(c *ui.Context, ctx *Context, actions Actions, surface ui.Element, p *theme.Palette) {
	st := &s.ref
	s.referenceVisible = true
	if s.referencePickerOpen != nil {
		s.referencePickerOpen()
	}
	selection := ui.NewSignal(st.sel)
	st.selection = selection
	ui.OnCleanup(func() {
		s.referenceVisible = false
		if st.selection == selection {
			st.selection = nil
		}
	})
	selected := ui.NewSelector(selection)
	title := ui.NewMemo(func() string {
		s.observe(ReferencesPart)
		if len(st.path) > 0 {
			return label(c, st.path[len(st.path)-1])
		}
		if st.at.marker == '/' {
			return i18n.T(c, "composer_commands")
		}
		return i18n.T(c, "reference_title")
	})
	changes := s.pickerChanges(ctx)
	rows := ui.NewMemoFunc(func() []pickerRow {
		changes()
		return s.pickerRows(c, ctx)
	}, func(a, b []pickerRow) bool {
		return slices.EqualFunc(a, b, func(x, y pickerRow) bool {
			return x.pickerItem == y.pickerItem && slices.Equal(x.members, y.members)
		})
	})
	// A query edit can reset selection even when the matching rows stay
	// identical. Keyboard and pointer moves publish directly through selectRow.
	type listing struct {
		revision uint64
		count    int
	}
	ui.Watch(func() listing {
		return listing{s.observe(ReferencesPart), len(rows.Get())}
	}, func(v, _ listing) {
		st.selection = selection
		if st.sel >= v.count {
			st.sel = 0
		}
		selection.Set(st.sel)
	})
	ui.AttachTo(surface, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 4, MatchWidth: true}, func(panel ui.Element) {
		kit.Floating(c, panel).Style(style.Padding(4)).Role(ui.RoleList).Label(title.Get).Children(func() {
			ui.Show(func() bool { s.observe(ReferencesPart); return len(st.path) > 0 }, func() {
				back := ui.ButtonBase().Label(title.Get).Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 8, 0, 8), style.Gap(6), style.Radius(p.Radius), style.Justify(style.Start), style.Align(style.Center), style.Cursor(style.CursorPointer), style.TextColor(p.MutedForeground), style.BorderColor(p.Separator()), style.BorderWidth(0, 0, 1, 0))
				back.Style(style.Hover(style.Background(p.Hover), style.TextColor(p.Foreground)))
				back.Children(func() {
					ui.Icon(icons.ChevronLeft).Style(style.FontSize(12), style.NoShrink(true))
					ui.Text(title.Get).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
				}).OnClick(func() {
					if len(st.path) == 0 {
						return
					}
					st.path = st.path[:len(st.path)-1]
					st.sel = 0
					s.Focus()
					s.Refresh(ReferencesPart)
				})
			})
			list := ui.ScrollView().Style(style.Height(func() float32 {
				items := rows.Get()
				h := float32(max(len(items), 1) * 36)
				for i, r := range items {
					if r.heading != "" {
						h += 28
						if i > 0 {
							h += 9
						}
					}
				}
				return min(h, 320)
			}))
			scroll := ui.NewScrollState()
			list.TrackScroll(scroll)
			ui.Effect(func() {
				if scroll.MaxY() <= .5 {
					list.Mask()
					return
				}
				kit.ScrollFadeMask(list, scroll.Y(), scroll.MaxY(), 180, .1)
			})
			type location struct {
				at    trigger
				depth int
			}
			ui.Watch(func() location {
				s.observe(ReferencesPart)
				return location{st.at, len(st.path)}
			}, func(_, _ location) { scroll.ScrollTo(0, 0) })
			list.Children(func() {
				ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
					ui.Text(func() string { return i18n.T(c, "reference_empty") }).Style(style.FontSize(kit.RowFont), style.Padding(12), style.TextColor(p.MutedForeground))
				})
				ui.For(rows.Get, func(r pickerRow) int { return r.index }, func(r pickerRow) {
					if r.heading != "" {
						if r.index > 0 {
							ui.Box().Style(style.Width(style.Fill), style.Height(1), style.NoShrink(true), style.Margin(4, 8), style.Background(p.Separator()))
						}
						ui.Text(r.heading).Style(style.FontSize(kit.CaptionFont), style.Height(28), style.Padding(10, 8, 0, 8), style.SingleLine(true), style.TextColor(p.HeadingInk()))
					}
					s.referenceRow(c, ctx, actions, r, selected, p)
				})
			})
		})
	})
}

// referenceRow is the icon, the label, its muted description, a chevron for a
// page.
func (s *State) referenceRow(c *ui.Context, ctx *Context, actions Actions, r pickerRow, rows *ui.Selector[int], p *theme.Palette) {
	selected := func() bool { return rows.Is(r.index) }
	name := r.name
	b := ui.ButtonBase().Label(name).Style(style.Width(style.Fill), style.Height(36), style.Padding(0, 8, 0, 8), style.Gap(8), style.Radius(p.Radius), style.NoShrink(true), style.Align(style.Center)).Role(ui.RoleOption).AccessSelected(selected).TabStop(false)
	b.OnPointerMove(func(x, y float32) {
		// A newly opened or scrolled picker can move a row under a stationary
		// pointer. Only a change in window coordinates takes over from keys.
		wx, wy := b.LocalToWindow(x, y)
		at := ui.Point{X: wx, Y: wy}
		if s.ref.pointed && s.ref.pointer != at || !s.ref.pointed && s.ref.keyMoved {
			s.ref.selectRow(r.index)
		}
		s.ref.pointer, s.ref.pointed = at, true
	})
	b.Style(style.Dynamic(func() style.Attr {
		if selected() {
			return style.Of(style.Background(p.Hover), style.TextColor(p.HoverForeground))
		}
		return style.Of()
	}))
	ui.Watch(selected, func(active, _ bool) {
		if active {
			b.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
	icon := r.icon
	if icon == nil {
		switch r.kind {
		case TeamReference:
			icon = icons.Users
		case ProjectReference:
			icon = icons.Folder
		default:
			icon = icons.File
		}
	}
	b.Children(func() {
		ui.Box().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			switch {
			case r.kind == TeamReference:
				kit.SquadAvatar(c, r.id, r.members, 20)
			case r.kind == Agent:
				kit.RoleAvatar(c, r.id, r.avatar, 20)
			case r.dot.A > 0:
				ui.Box().Style(style.Width(7), style.Height(7), style.NoShrink(true), style.Radius(999), style.Background(r.dot))
			default:
				ui.Icon(icon).Style(style.FontSize(16), style.NoShrink(true), style.TextColor(p.MutedForeground))
			}
		})
		ui.Text(name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(240), style.Ellipsis("…"))
		if d := r.description; d != "" {
			ui.Text(d).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Description()))
		} else {
			ui.Spacer()
		}
		if r.badge != "" {
			kit.Badge(c, r.badge, kit.Neutral)
		}
		if r.next {
			ui.Icon(icons.ChevronRight).Style(style.FontSize(12), style.NoShrink(true), style.TextColor(p.MutedForeground))
		}
	}).OnClick(func() {
		current := s.rows(c, ctx)
		if r.index >= len(current) || refKey(current[r.index]) != r.rowKey || ctx.Readonly || !s.ref.shown {
			return
		}
		s.choose(c, ctx, actions, current[r.index])
		s.Focus()
		s.Refresh(ReferencesPart)
	})
}
