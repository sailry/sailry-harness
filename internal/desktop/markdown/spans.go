package markdown

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// A paragraph is the spans of its text, cut into pieces at its links,
// which are elements of their own inside it (ui.Link), with where each
// span's text is in the source, for copying.

// piece is a run of spans: a link's, when link >= 0 (an index into the
// block's inlines), else plain text.
type piece struct {
	link  int
	spans []span
	// dest is where a mention, a reference (Options.Resolve) or code
	// (Options.CodeLink) goes.
	dest string
	// iconPill is true when this link begins with a leading LinkIcon inside
	// a LinkBackground pill: the icon and trailing padding are real inline
	// objects inside the link so hit-testing and hover cover the entire pill,
	// and the paragraph paints one seamless rounded pill behind the link.
	iconPill bool
	// filePill is true when this link targets a file (file:// or path), giving
	// it the neutral bordered file-chip look with dual-tone filename/line text.
	filePill bool
}

// runMark notes that the text of a paragraph from rune comes from the
// source's bytes [src, end): exact when it is those bytes, else written
// otherwise there, as an entity or an escape.
type runMark struct {
	rune, src, end int
	exact          bool
}

// mathObject is math within a paragraph that Options.InlineMath made an
// object of: its rune, the source of the math, delimiters included, and
// how it draws. A link's icon (Options.LinkIcon) is one with no source.
type mathObject struct {
	rune, src, end int
	draw           func(p *ui.Painter, r ui.Rect)
}

// para is what a paragraph, heading or cell shows.
type para struct {
	pieces []piece
	marks  []runMark
	// objects are its math drawn by the app, in order: a slice of each
	// build's own, which the view's drawing keeps.
	objects []mathObject
	runes   int
	fading  bool // its spans fade in: build them anew next frame
	// refs are the inlines of its mentions, references and code, and
	// resolved where each went, "" for those left text, as Options.Resolve
	// and CodeLink, which resolvers says were set, answered: it builds anew
	// when they answer otherwise.
	refs      []int
	resolved  []string
	resolvers uint8
	// width is the width of its text on one line, once measured.
	width       float32
	measurement uint64 // serial of the last table measurement, zero when invalid
}

// spanStyle is the style inlines set as the builder descends.
type spanStyle struct {
	weight              int
	italic, strike      bool
	strong              bool
	underline           bool
	code                bool
	sub                 bool
	mark                bool
	color               Color
	size                float32
	font                string
	inLink, pendingLink bool
}

type spanBuilder struct {
	d      *parser.Document
	th     *Theme
	block  int
	in     []parser.Inline
	p      *para
	cur    *piece
	reveal *revealState
	fade   func(src int) float32 // the opacity of text at a source offset, while revealing
	style  spanStyle
	// html is the stack of inline HTML tags open, as <b>.
	html []string
	// notes numbers footnotes by their definitions' order.
	notes func(label string) int
	// linkIndex is the inline of the link being built.
	linkIndex int
	// linkIconPill is true while building a link that begins with a leading
	// LinkIcon inside a LinkBackground pill.
	linkIconPill bool
	// linkFilePill is true while building a file-reference link pill.
	linkFilePill bool
	// math makes math within text objects (Options.InlineMath).
	math func(tex string, size float32) (InlineObject, bool)
	// linkIcon makes the objects at the start of links (Options.LinkIcon).
	linkIcon func(dest string, size float32) (InlineObject, bool)
	// resolve makes mentions, references and code links (Options.Resolve
	// and CodeLink), and resolvers says which of those are set.
	resolve   func(in parser.Inline) (string, bool)
	resolvers uint8
}

// build makes the paragraph of block i, of base style s.
func (sb *spanBuilder) build(p *para, base spanStyle) {
	*p = para{pieces: p.pieces[:0], marks: p.marks[:0], refs: p.refs[:0], resolved: p.resolved[:0], resolvers: sb.resolvers}
	sb.p = p
	sb.in = sb.d.Inlines(sb.block)
	sb.html = sb.html[:0]
	sb.style = base
	sb.cur = nil
	sb.inlines(0, len(sb.in), base)
	// A paragraph's pieces keep their own slices: they outlive the build.
	for i := range p.pieces {
		p.pieces[i].spans = append([]span(nil), p.pieces[i].spans...)
	}
}

func (sb *spanBuilder) piece(link int) *piece {
	if sb.cur == nil || sb.cur.link != link {
		sb.p.pieces = append(sb.p.pieces, piece{link: link})
		sb.cur = &sb.p.pieces[len(sb.p.pieces)-1]
	}
	return sb.cur
}

func (sb *spanBuilder) hasPillPadding(s spanStyle) bool {
	th := sb.th
	if s.code && th.CodePaddingX > 0 && (!s.inLink || (th.LinkBackground.A == 0 && th.FileLinkBackground.A == 0)) {
		return true
	}
	if s.strong && !s.code && !s.inLink && th.StrongBackground.A > 0 && th.StrongPaddingX > 0 {
		return true
	}
	if s.inLink && !s.code && th.LinkBackground.A > 0 && !sb.linkIconPill && th.LinkPaddingX > 0 {
		return true
	}
	return false
}

// add adds text, which comes from the source's [src, end) (exact when it
// is those bytes), in style s.
func (sb *spanBuilder) add(text string, src, end int, exact bool, s spanStyle, link int) {
	if text == "" {
		return
	}
	// Never split a pill-padded span across per-character fade slices: each split
	// span would get its own PaddingX, causing the pill to inflate horizontally
	// during the fade and snap back (line-wrap jitter) when the fade completes.
	if sb.fade != nil && exact && !sb.hasPillPadding(s) {
		// Text revealed at different times fades in on its own: cut it
		// where its opacity changes.
		for len(text) > 0 {
			a := sb.fade(src)
			n := len(text)
			if sb.reveal != nil {
				// Bind to mark boundaries even when different marks currently
				// have the same quantized opacity. They can diverge next frame.
				marks := sb.reveal.marks
				if k := sb.reveal.nextMark(src); k < len(marks) {
					n = min(n, marks[k].at-src)
				}
			} else {
				for k := 1; k < len(text); k++ {
					if sb.fade(src+k) != a {
						n = k
						break
					}
				}
			}
			for n < len(text) && !utf8.RuneStart(text[n]) {
				n++
			}
			sb.addSpan(text[:n], src, src+n, exact, s, link, a)
			text, src = text[n:], src+n
		}
		return
	}
	a := float32(1)
	if sb.fade != nil {
		a = sb.fade(src)
	}
	sb.addSpan(text, src, end, exact, s, link, a)
}

// addAligned adds text that comes from the source's [src, end) written
// with escapes or entities: as many runs as are its bytes, and the rest,
// each escape or entity, of its own, so that copying maps its runes to
// the source's.
func (sb *spanBuilder) addAligned(text string, src, end int, s spanStyle, link int) {
	source := sb.d.Source()[src:end]
	i, j := 0, 0 // in source and in text
	run := 0     // where the run of the same bytes started, in text
	flush := func() {
		if j > run {
			sb.add(text[run:j], src+i-(j-run), src+i, true, s, link)
		}
	}
	for i < len(source) && j < len(text) {
		switch {
		case source[i] == '\\' && i+1 < len(source) && isEscapable(source[i+1]) && source[i+1] == text[j]:
			flush()
			sb.add(text[j:j+1], src+i, src+i+2, false, s, link)
			i, j = i+2, j+1
		case source[i] == '&' && entityAt(source, i, text[j:]) > 0:
			n, lit := parser.Entity(source[i:])
			flush()
			sb.add(lit, src+i, src+i+n, false, s, link)
			i, j = i+n, j+len(lit)
		case source[i] == text[j]:
			i++
			j++
			continue
		default:
			goto rest
		}
		run = j
	}
	flush()
	run = j
rest:
	if j < len(text) {
		if j > run {
			flush()
		}
		sb.add(text[j:], src+i, end, false, s, link)
	}
}

// entityAt returns the length of the entity at i of source that text
// starts with, decoded, or 0.
func entityAt(source string, i int, text string) int {
	n, lit := parser.Entity(source[i:])
	if n == 0 || !strings.HasPrefix(text, lit) {
		return 0
	}
	return n
}

func (sb *spanBuilder) addSpan(text string, src, end int, exact bool, s spanStyle, link int, alpha float32) {
	th := sb.th
	if s.inLink && sb.linkFilePill && text != string(linkIconJoiner) && th.FileLinkLine.A > 0 {
		if base, suffix := splitFileLinkLineSuffix(text); base != "" && suffix != "" {
			mid := end
			if exact && src+len(base) <= end {
				mid = src + len(base)
			}
			sb.addSingleSpan(base, src, mid, exact, s, link, alpha, false)
			sb.addSingleSpan(suffix, mid, end, exact, s, link, alpha, true)
			return
		}
	}
	sb.addSingleSpan(text, src, end, exact, s, link, alpha, false)
}

func (sb *spanBuilder) addSingleSpan(text string, src, end int, exact bool, s spanStyle, link int, alpha float32, fileLineSuffix bool) {
	th := sb.th
	sp := span{Text: text, Font: th.Font, Size: th.FontSize, Weight: s.weight, Italic: s.italic, Strikethrough: s.strike, Underline: s.underline}
	if s.size != 0 {
		sp.Size = s.size
	}
	if s.font != "" {
		sp.Font = s.font
	}
	if s.code {
		if !(s.inLink && sb.linkFilePill) {
			sp.Font = th.CodeFont
			sp.Size = th.em(th.CodeSize)
			if s.size != 0 {
				sp.Size = s.size * th.CodeSize
			}
		}
		// Never paint a nested inline-code pill inside a link that already has a
		// pill background (e.g. [`auth.go:31-43`](file:///...)).
		if !s.inLink || (th.LinkBackground.A == 0 && th.FileLinkBackground.A == 0) {
			sp.Background = th.CodeBackground
			sp.Radius = max(3, sp.Size/4)
			if th.CodePaddingX > 0 {
				sp.PaddingX = th.CodePaddingX
			}
			if th.CodePaddingY > 0 {
				sp.PaddingY = th.CodePaddingY
			}
		}
		if !s.inLink {
			sp.Color = th.Code
		}
	}
	if s.inLink && sb.linkFilePill && text != string(linkIconJoiner) {
		if fileLineSuffix {
			sp.Weight = 400
			sp.Color = th.FileLinkLine
		} else if sp.Weight == 0 {
			sp.Weight = 500
		}
	} else if s.inLink && th.LinkWeight > s.weight {
		sp.Weight = th.LinkWeight
	}
	if s.inLink && !s.code && text != string(linkIconJoiner) && th.LinkBackground.A > 0 && !sb.linkIconPill {
		sp.Background = th.LinkBackground
		sp.Radius = th.LinkRadius
		sp.PaddingX = th.LinkPaddingX
		sp.PaddingY = th.LinkPaddingY
	}
	if s.strong && !s.code && !s.inLink && th.StrongBackground.A > 0 {
		sp.Background = th.StrongBackground
		sp.Radius = th.StrongRadius
		sp.PaddingX = th.StrongPaddingX
		sp.PaddingY = th.StrongPaddingY
	}
	if s.sub {
		sp.Size *= 0.75
	}
	if s.mark {
		sp.Background = th.Mark
	}
	if s.color.A > 0 {
		sp.Color = s.color
	}
	if alpha < 1 {
		// Not quite transparent: a color of alpha 0 is none, the text's.
		alpha = max(alpha, 0.02)
		if sp.Color.A == 0 {
			sp.Color = th.Text
			if s.inLink {
				sp.Color = th.Link
			}
		}
		if sb.reveal != nil {
			sp.opacity = sb.reveal.opacityAt(src)
		} else {
			sp.Color = sp.Color.Alpha(alpha)
			sp.Background = sp.Background.Alpha(alpha)
		}
	}
	if sb.fade != nil {
		sb.p.fading = sb.p.fading || alpha < 1
	}
	pc := sb.piece(link)
	pc.spans = append(pc.spans, sp)
	sb.p.marks = append(sb.p.marks, runMark{rune: sb.p.runes, src: src, end: end, exact: exact})
	sb.p.runes += utf8.RuneCountInString(text)
}

// addText adds the text of inline n, exact when it is its source's
// bytes, else aligned with them, as an escape or an entity is.
func (sb *spanBuilder) addText(n *parser.Inline, exact bool, s spanStyle, link int) {
	if exact {
		sb.add(n.Text, n.Start, n.End, true, s, link)
	} else {
		sb.addAligned(n.Text, n.Start, n.End, s, link)
	}
}

func (sb *spanBuilder) inlines(from, to int, s spanStyle) {
	in := sb.in
	link := -1
	if s.inLink {
		link = sb.linkIndex
	}
	for k := from; k < to; k = in[k].Next {
		n := &in[k]
		switch n.Kind {
		case parser.Text:
			exact := n.End-n.Start == len(n.Text) && sb.d.Source()[n.Start:n.End] == n.Text
			sb.addText(n, exact, sb.htmlStyle(s), link)
		case parser.SoftBreak:
			sb.add(" ", n.Start, n.End, false, s, link)
		case parser.LineBreak:
			sb.add("\n", n.Start, n.End, false, s, link)
		case parser.Mention, parser.Reference:
			exact := n.End-n.Start == len(n.Text) && sb.d.Source()[n.Start:n.End] == n.Text
			dest, ok := "", false
			if sb.resolve != nil {
				dest, ok = sb.resolve(*n)
				if !ok {
					dest = ""
				}
			}
			sb.p.refs = append(sb.p.refs, k)
			sb.p.resolved = append(sb.p.resolved, dest)
			if dest == "" || s.inLink {
				sb.addText(n, exact, sb.htmlStyle(s), link)
				continue
			}
			cs := sb.htmlStyle(s)
			cs.inLink, cs.color = true, Color{}
			if n.Kind == parser.Mention {
				// As GitHub shows them.
				cs.weight = sb.th.StrongWeight
			}
			sb.addText(n, exact, cs, k)
			sb.cur.dest = dest
		case parser.Code:
			cs := sb.htmlStyle(s)
			cs.code = true
			// The code's text is its source's bytes but for the spaces
			// stripped at its ends and line endings as spaces.
			a, z := codeStart(sb.d.Source(), n), n.End-(codeStart(sb.d.Source(), n)-n.Start)
			if z-a == len(n.Text)+2 && sb.d.Source()[a] == ' ' {
				a++
			}
			dest := ""
			if sb.resolve != nil && sb.resolvers&2 != 0 {
				if d, ok := sb.resolve(*n); ok {
					dest = d
				}
				sb.p.refs = append(sb.p.refs, k)
				sb.p.resolved = append(sb.p.resolved, dest)
			}
			if dest == "" || s.inLink {
				if !s.inLink && sb.th.CodeMarginX > 0 && sb.needsLeadingLinkMargin() {
					sb.addLinkSpacer(n.Start, s, sb.th.CodeMarginX)
				}
				sb.add(n.Text, a, min(a+len(n.Text), z), z-a == len(n.Text), cs, link)
				if !s.inLink && sb.th.CodeMarginX > 0 && sb.needsTrailingLinkMargin(n.Next) {
					sb.addLinkSpacer(n.End, s, sb.th.CodeMarginX)
				}
				continue
			}
			// A link of its own that keeps the code's look.
			if sb.th.LinkMarginX > 0 && sb.needsLeadingLinkMargin() {
				sb.addLinkSpacer(n.Start, s, sb.th.LinkMarginX)
			}
			cs.inLink = true
			sb.add(n.Text, a, min(a+len(n.Text), z), z-a == len(n.Text), cs, k)
			sb.cur.dest = dest
			if sb.th.LinkMarginX > 0 && sb.needsTrailingLinkMargin(n.Next) {
				sb.addLinkSpacer(n.End, s, sb.th.LinkMarginX)
			}
		case parser.Emphasis:
			cs := s
			cs.italic = true
			sb.inlines(k+1, n.Next, cs)
		case parser.Strong:
			if !s.inLink && !s.code && sb.th.StrongMarginX > 0 && sb.th.StrongBackground.A > 0 && sb.needsLeadingLinkMargin() {
				sb.addLinkSpacer(n.Start, s, sb.th.StrongMarginX)
			}
			cs := s
			cs.strong = true
			cs.weight = sb.th.StrongWeight
			if cs.color.A == 0 && !cs.inLink && sb.th.Strong != sb.th.Text {
				cs.color = sb.th.Strong
			}
			sb.inlines(k+1, n.Next, cs)
			if !s.inLink && !s.code && sb.th.StrongMarginX > 0 && sb.th.StrongBackground.A > 0 && sb.needsTrailingLinkMargin(n.Next) {
				sb.addLinkSpacer(n.End, s, sb.th.StrongMarginX)
			}
		case parser.Strikethrough:
			cs := s
			cs.strike = true
			sb.inlines(k+1, n.Next, cs)
		case parser.Link:
			if s.inLink {
				sb.inlines(k+1, n.Next, s)
				continue
			}
			if sb.th.LinkMarginX > 0 && sb.needsLeadingLinkMargin() {
				sb.addLinkSpacer(n.Start, s, sb.th.LinkMarginX)
			}
			cs := s
			cs.inLink, cs.pendingLink = true, n.Pending
			cs.color = Color{} // the link's
			save := sb.linkIndex
			sb.linkIndex = k
			sb.linkIconPill = false
			sb.linkFilePill = !n.Pending && IsFileLink(n.Dest) && (sb.th.FileLinkBackground.A > 0 || sb.th.FileLinkLine.A > 0)
			sb.addLinkIcon(n, cs, k)
			if sb.linkFilePill && sb.cur != nil && sb.cur.link == k {
				sb.cur.filePill = true
			}
			sb.inlines(k+1, n.Next, cs)
			if sb.linkFilePill && sb.cur != nil && sb.cur.link == k {
				sb.cur.filePill = true
			}
			if sb.linkIconPill && sb.th.LinkPaddingX > 0 {
				sb.addLinkTailPad(n.End, cs, k, sb.th.LinkPaddingX)
			}
			sb.linkIconPill = false
			sb.linkFilePill = false
			sb.linkIndex = save
			if sb.th.LinkMarginX > 0 && sb.needsTrailingLinkMargin(n.Next) {
				sb.addLinkSpacer(n.End, s, sb.th.LinkMarginX)
			}
		case parser.Image:
			// Images within text show their description; a paragraph of
			// images alone shows the images (see imagesOnly).
			cs := s
			cs.color = sb.th.Muted
			alt := parser.PlainText(in[k+1 : n.Next])
			if alt == "" {
				alt = "image"
			}
			sb.add("["+alt+"]", n.Start, n.End, false, cs, link)
		case parser.HTML:
			if !sb.inlineHTML(n.Text) {
				sb.add(n.Text, n.Start, n.End, true, s, link)
			}
		case parser.Math:
			if sb.mathObject(n, sb.htmlStyle(s), link) {
				continue
			}
			cs := s
			cs.font = sb.th.CodeFont
			cs.color = sb.th.Muted
			if !cs.italic {
				cs.size = sb.th.em(sb.th.CodeSize)
			}
			sb.add(n.Text, mathStart(sb.d.Source(), n), n.End, false, cs, link)
		case parser.FootnoteRef:
			cs := s
			cs.sub = true
			cs.color = sb.th.Link
			num := 0
			if sb.notes != nil {
				num = sb.notes(n.Text)
			}
			label := n.Text
			if num > 0 {
				label = itoa(num)
			}
			sb.add("["+label+"]", n.Start, n.End, false, cs, -2-k)
		}
	}
}

// linkIconJoiner, a word joiner, keeps a link's icon on the line of its
// first word: lines break around an object. It copies as nothing, as the
// icon does.
const linkIconJoiner = '\u2060'

// addLinkIcon adds the object Options.LinkIcon makes for link n, the
// inline k of its block, in style s. It comes from no source, so that it
// copies as nothing.
func (sb *spanBuilder) addLinkIcon(n *parser.Inline, s spanStyle, k int) {
	if sb.linkIcon == nil || n.Pending {
		return
	}
	size := sb.th.FontSize
	if s.size != 0 {
		size = s.size
	}
	if s.sub {
		size *= 0.75
	}
	o, ok := sb.linkIcon(n.Dest, size)
	if !ok || !(o.Width > 0) {
		return
	}
	p := sb.p
	draw := o.Draw
	objWidth := o.Width
	isIconPill := false
	if sb.th.LinkBackground.A > 0 || (sb.linkFilePill && sb.th.FileLinkBackground.A > 0) {
		// Give the leading icon object full hit-testable width (left padding +
		// icon + gap) so hover and clicks over the icon hit the link directly.
		padX := sb.th.LinkPaddingX
		objWidth = padX + o.Width
		isIconPill = true
		sb.linkIconPill = true
		if draw != nil {
			origDraw := draw
			origW := o.Width
			draw = func(pa *ui.Painter, r ui.Rect) {
				origDraw(pa, ui.Rect{X: r.X + padX, Y: r.Y, W: origW, H: r.H})
			}
		}
	}
	p.objects = append(p.objects, mathObject{rune: p.runes, src: n.Start, end: n.Start, draw: draw})
	sp := span{Text: "\uFFFC", Size: size, ObjectWidth: objWidth, ObjectHeight: max(o.Height, 0), ObjectDescent: max(o.Depth, 0)}
	if sb.fade != nil {
		p.fading = p.fading || sb.fade(n.Start) < 1
	}
	pc := sb.piece(k)
	if isIconPill {
		pc.iconPill = true
	}
	pc.spans = append(pc.spans, sp)
	p.marks = append(p.marks, runMark{rune: p.runes, src: n.Start, end: n.Start})
	p.runes++
	sb.addSpan(string(linkIconJoiner), n.Start, n.Start, false, s, k, 1)
}

func (sb *spanBuilder) addLinkTailPad(at int, s spanStyle, link int, width float32) {
	if width <= 0 {
		return
	}
	size := sb.th.FontSize
	if s.size != 0 {
		size = s.size
	}
	if s.sub {
		size *= 0.75
	}
	sb.addSpan(string(linkIconJoiner), at, at, false, s, link, 1)
	p := sb.p
	p.objects = append(p.objects, mathObject{rune: p.runes, src: at, end: at})
	sp := span{Text: "\uFFFC", Size: size, ObjectWidth: width}
	pc := sb.piece(link)
	pc.spans = append(pc.spans, sp)
	p.marks = append(p.marks, runMark{rune: p.runes, src: at, end: at})
	p.runes++
}

// splitFileLinkLineSuffix splits a trailing line/column reference such as
// "#L540-567", " #L1-L22", ":31-43", or ":42:10" from a file link label so the
// filename renders bright while the line reference renders muted.
func splitFileLinkLineSuffix(text string) (base, suffix string) {
	if idx := strings.LastIndex(text, "#L"); idx > 0 {
		rest := text[idx+2:]
		if isLineRangeSpec(rest) {
			splitAt := idx
			for splitAt > 0 && text[splitAt-1] == ' ' {
				splitAt--
			}
			if splitAt > 0 {
				return text[:splitAt], text[splitAt:]
			}
		}
	}
	if idx := strings.LastIndexByte(text, ':'); idx > 0 {
		rest := text[idx+1:]
		// Handle :line:col by stepping back one more colon when the preceding
		// token is also digits.
		if isLineRangeSpec(rest) {
			splitAt := idx
			if prev := strings.LastIndexByte(text[:idx], ':'); prev > 0 && isDigitsOnly(text[prev+1:idx]) {
				splitAt = prev
			}
			for splitAt > 0 && text[splitAt-1] == ' ' {
				splitAt--
			}
			if splitAt > 0 {
				return text[:splitAt], text[splitAt:]
			}
		}
	}
	return text, ""
}

func isLineRangeSpec(s string) bool {
	if s == "" {
		return false
	}
	hasDigit := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch >= '0' && ch <= '9':
			hasDigit = true
		case ch == '-' || ch == 'L' || ch == 'l':
		default:
			return false
		}
	}
	return hasDigit
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (sb *spanBuilder) addLinkSpacer(at int, s spanStyle, width float32) {
	if width <= 0 {
		return
	}
	size := sb.th.FontSize
	if s.size != 0 {
		size = s.size
	}
	p := sb.p
	p.objects = append(p.objects, mathObject{rune: p.runes, src: at, end: at})
	sp := span{Text: "\uFFFC", Size: size, ObjectWidth: width}
	pc := sb.piece(-1)
	pc.spans = append(pc.spans, sp)
	p.marks = append(p.marks, runMark{rune: p.runes, src: at, end: at})
	p.runes++
}

func (sb *spanBuilder) needsLeadingLinkMargin() bool {
	if sb.p.runes == 0 || len(sb.p.pieces) == 0 {
		return false
	}
	for i := len(sb.p.pieces) - 1; i >= 0; i-- {
		spans := sb.p.pieces[i].spans
		for j := len(spans) - 1; j >= 0; j-- {
			txt := spans[j].Text
			if txt == "" || txt == "\uFFFC" || txt == string(linkIconJoiner) {
				continue
			}
			r, _ := utf8.DecodeLastRuneInString(txt)
			switch r {
			case ' ', '\t', '\n', '(', '（', '[', '【', '{', '「', '《', '"', '\'', '“':
				return false
			default:
				return true
			}
		}
	}
	return false
}

func (sb *spanBuilder) needsTrailingLinkMargin(nextIdx int) bool {
	for i := nextIdx; i < len(sb.in); i++ {
		n := sb.in[i]
		switch n.Kind {
		case parser.Text, parser.Code:
			if n.Text == "" {
				continue
			}
			r, _ := utf8.DecodeRuneInString(n.Text)
			switch r {
			case ' ', '\t', '\n', '。', '，', '、', '；', '：', '！', '？', '.', ',', ';', ':', '!', '?', ')', '）', ']', '】', '}', '」', '》', '"', '\'', '”':
				return false
			default:
				return true
			}
		case parser.SoftBreak, parser.LineBreak:
			return false
		case parser.Link, parser.Image, parser.Math, parser.FootnoteRef:
			return true
		}
	}
	return false
}

// mathObject adds math n, within text of style s, as the object
// Options.InlineMath makes of it, and reports whether it made one.
func (sb *spanBuilder) mathObject(n *parser.Inline, s spanStyle, link int) bool {
	if sb.math == nil {
		return false
	}
	size := sb.th.FontSize
	if s.size != 0 {
		size = s.size
	}
	if s.sub {
		size *= 0.75
	}
	o, ok := sb.math(n.Text, size)
	if !ok || !(o.Width > 0) {
		return false
	}
	p := sb.p
	p.objects = append(p.objects, mathObject{rune: p.runes, src: n.Start, end: n.End, draw: o.Draw})
	sp := span{Text: "\uFFFC", Size: size, ObjectWidth: o.Width, ObjectHeight: max(o.Height, 0), ObjectDescent: max(o.Depth, 0)}
	if sb.fade != nil {
		sb.p.fading = sb.p.fading || sb.fade(n.Start) < 1
	}
	pc := sb.piece(link)
	pc.spans = append(pc.spans, sp)
	p.marks = append(p.marks, runMark{rune: p.runes, src: n.Start, end: n.End})
	p.runes++
	return true
}

// codeStart returns where a code span's text starts in the source.
func codeStart(src string, n *parser.Inline) int {
	i := n.Start
	for i < n.End && src[i] == '`' {
		i++
	}
	return i
}

func mathStart(src string, n *parser.Inline) int {
	i := n.Start
	for i < n.End && (src[i] == '$' || src[i] == '\\' || src[i] == '(' || src[i] == '[') && i-n.Start < 2 {
		i++
	}
	return i
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// inlineHTML applies the inline HTML tags of formatting language models
// write, <b>, <i>, <code>, <br> and the like, and reports whether tag was
// one: others show as text.
func (sb *spanBuilder) inlineHTML(tag string) bool {
	t := strings.ToLower(strings.Trim(tag, "<>/ \t\n"))
	if i := strings.IndexAny(t, " \t\n"); i >= 0 {
		t = t[:i]
	}
	closing := strings.HasPrefix(tag, "</")
	switch t {
	case "br":
		sb.add("\n", 0, 0, false, sb.style, -1)
		return true
	case "b", "strong", "i", "em", "u", "ins", "s", "del", "strike", "code", "kbd", "samp", "mark", "sub", "sup", "small":
	default:
		return false
	}
	if closing {
		for i := len(sb.html) - 1; i >= 0; i-- {
			if sb.html[i] == t {
				sb.html = append(sb.html[:i], sb.html[i+1:]...)
				break
			}
		}
	} else if !strings.HasSuffix(tag, "/>") {
		sb.html = append(sb.html, t)
	}
	return true
}

// htmlStyle returns s with the inline HTML tags open applied.
func (sb *spanBuilder) htmlStyle(s spanStyle) spanStyle {
	for _, t := range sb.html {
		switch t {
		case "b", "strong":
			s.weight = sb.th.StrongWeight
		case "i", "em":
			s.italic = true
		case "u", "ins":
			s.underline = true
		case "s", "del", "strike":
			s.strike = true
		case "code", "kbd", "samp":
			s.code = true
		case "mark":
			s.mark = true
		case "sub", "sup", "small":
			s.sub = true
		}
	}
	return s
}

// imagesOnly reports whether the inlines are images, and the spaces
// between them, alone: a paragraph showing them as images.
func imagesOnly(in []parser.Inline) bool {
	n := 0
	for k := 0; k < len(in); k = in[k].Next {
		switch in[k].Kind {
		case parser.Image:
			n++
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(in[k].Text) != "" {
				return false
			}
		default:
			return false
		}
	}
	return n > 0
}

// sourceAt returns the source offset of rune r of the paragraph's text:
// for the end of a selection (end), that of the text before it, so that
// what follows, as an emphasis's opening *, stays out.
func (p *para) sourceAt(src string, r int, end bool) int {
	if len(p.marks) == 0 {
		return 0
	}
	lo, hi := 0, len(p.marks)
	for lo < hi {
		m := (lo + hi) / 2
		if p.marks[m].rune <= r {
			lo = m + 1
		} else {
			hi = m
		}
	}
	k := max(lo-1, 0)
	m := p.marks[k]
	if r <= m.rune {
		if end && k > 0 {
			return p.marks[k-1].end
		}
		return m.src
	}
	if !m.exact {
		return m.end
	}
	off := m.src
	for n := m.rune; n < r && off < m.end; n++ {
		_, w := utf8.DecodeRuneInString(src[off:])
		off += w
	}
	return off
}
