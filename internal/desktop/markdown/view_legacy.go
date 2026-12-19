//go:build !mygo1

package markdown

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type viewRuntime struct {
	uiTh             ui.Theme
	def              *Theme
	hovered, wrapped map[uint64]bool
}

func (st *viewState) resetRows() { clear(st.wrapped); clear(st.hovered) }

// View shows src, finished Markdown, as it reads: CommonMark and what
// Options.Extensions add, parsed again only where src changed since the
// last frame. Its text is selectable, copied as text, as HTML, which
// keeps its formatting where it is pasted (a rich text editor, mail, a
// word processor), and as Markdown (transfer.Markdown), or, with the
// context menu's Copy as Markdown (Shift+Cmd+C, Shift+Ctrl+C on Linux and
// Windows), as Markdown's text. o may be nil.
//
//	markdown.View(c, app.readme, &app.md)
func View(c *ui.Context, src string, o *Options) ui.Element {
	return build(c, src, o, false)
}

// Stream shows src, Markdown still being written, as a language model's
// reply: text appended to src since the last frame is parsed alone, the
// end shows what its half-written syntax will most likely become (see
// Document.SetStreaming), and text comes in as Options.Reveal says,
// smoothly, fading in. Show the message with View once it is complete,
// in the same place, so that its parse carries on; what is still being
// revealed then still comes in.
//
//	if msg.done {
//		markdown.View(c, msg.text, &app.md)
//	} else {
//		markdown.Stream(c, msg.text, &app.md)
//	}
func Stream(c *ui.Context, src string, o *Options) ui.Element {
	return build(c, src, o, true)
}

// Revealed reports whether el, a view View or Stream returned this frame,
// shows all of its source, done fading in. A chat shows a reply's time
// and actions once its reply is complete and Revealed, not as its last
// bytes arrive, while words still come in:
//
//	var md ui.Element
//	if msg.done {
//		md = markdown.View(c, msg.text, &app.md)
//	} else {
//		md = markdown.Stream(c, msg.text, &app.md)
//	}
//	if msg.done && markdown.Revealed(md) {
//		ui.Text(c, msg.time)
//	}
//
// It tells what this frame shows, so call it after View or Stream, and
// build what it decides after them. The view asks for a frame each
// refresh while it reveals or fades, so a caller that reads it every
// frame sees it turn true without other input, once the last unit shows
// and its fade ends. Text that shows at once (AtOnce, a View given text
// no Stream left to reveal, an edit) is revealed in the frame it comes;
// without a fade (Reveal.Fade negative, or the desktop's Reduce Motion),
// text is revealed once its last unit shows. It turns false again when
// more text comes. Of a Stream, it tells only that the text that came so
// far shows: whether more is coming is the caller's to know, and text
// held back for a sentence, a line or a paragraph to end keeps it false
// until View shows it. It is false for an element neither returned.
func Revealed(el ui.Element) bool {
	st := ui.Local(el, stateKey{}, func() *viewState { return nil })
	return st != nil && *st != nil && (*st).reveal.revealed()
}

// stateKey keys a view's state among its root's.
type stateKey struct{}

func build(c *ui.Context, src string, o *Options, streaming bool) ui.Element {
	if o == nil {
		o = &defaultOptions
	}
	root := ui.Column(c)
	st := *ui.Local(root, stateKey{}, newState)
	st.o = o
	animating := st.prepare(c, src, streaming)
	th := &st.th
	root.FontSize(th.FontSize).LineHeight(th.LineHeight).TextColor(th.Text)
	if th.Font != "" {
		root.Font(th.Font)
	}
	if o.ShareSelection {
		if outer := outerView(c); outer != nil {
			outer.nested = append(outer.nested, nestedView{st, outer.cur})
		}
	} else {
		root.Selectable()
		root.CopyData(st.copyData)
		root.ContextMenu(func(m *ui.Menu) {
			m.EditItems()
			if m.Item(localized(c.Locale()).copyAsMarkdown).Chosen() {
				c.Services().WriteClipboardData(markdownData(st.copyMarkdown(root.SelectedTexts())))
			}
		})
		if root.FocusWithin() && root.Shortcut(ui.Cmd|ui.Shift, ui.KeyC) {
			c.Services().WriteClipboardData(markdownData(st.copyMarkdown(root.SelectedTexts())))
		}
	}
	st.elems = st.elems[:0]
	clear(st.nested)
	st.nested, st.cur = st.nested[:0], 0
	st.beginBlocks()
	root.Children(func() {
		prev := outerView(c)
		setBuilding(c, st)
		defer setBuilding(c, prev)
		st.blocks(c, 0, false, spanStyle{})
		st.footnotes(c)
	})
	st.endBlocks()
	if animating {
		c.AnimationFrame()
	}
	return root
}

func (st *viewState) theme(c *ui.Context) {
	t := c.Theme()
	if st.def == nil || st.uiTh != *t {
		st.uiTh = *t
		st.def = DefaultTheme(t)
	}
	st.setTheme(st.def)
}

func (st *viewState) note(id uint64, block, line int) {
	st.elems = append(st.elems, elemInfo{id, block, line})
}

// blocks builds the children of block parent, spaced; tight tells the
// items of a tight list.
func (st *viewState) blocks(c *ui.Context, parent int, tight bool, base spanStyle) {
	st.eachBlock(parent, tight, func(j int, top float32) {
		b := st.doc.Block(j)
		el := st.block(c, j, tight, base)
		st.fadeIn(el, b)
		if top > 0 {
			el.Margin(top, 0, 0, 0)
		}
		if st.scrollTo == j {
			el.ScrollIntoView()
			st.scrollTo = -1
		}
	})
}

// block builds block i.
func (st *viewState) block(c *ui.Context, i int, tight bool, base spanStyle) ui.Element {
	d := st.doc
	o := st.o
	th := &st.th
	b := d.Block(i)
	defer func(prev int) { st.cur = prev }(st.cur)
	st.cur = i
	if o.Block != nil {
		box := ui.Column(c)
		done := false
		box.Children(func() { done = o.Block(c, d, i) })
		if done {
			return box
		}
		return box.Children(func() { st.defaultBlock(c, i, tight, base) })
	}
	_ = b
	_ = th
	return st.defaultBlock(c, i, tight, base)
}

func (st *viewState) defaultBlock(c *ui.Context, i int, tight bool, base spanStyle) ui.Element {
	d := st.doc
	th := &st.th
	b := d.Block(i)
	switch b.Kind {
	case parser.Paragraph:
		if imagesOnly(d.Inlines(i)) {
			return st.images(c, i)
		}
		return st.paragraph(c, i, base)
	case parser.Heading:
		h := th.Headings[b.Level-1]
		s := base
		s.weight, s.size, s.color = h.Weight, th.em(h.Size), h.Color
		el := st.paragraph(c, i, s).Role(ui.RoleHeading).Level(b.Level)
		if h.Rule {
			el.BorderWidth(0, 0, 1, 0).BorderColor(th.Rule).Padding(0, 0, th.em(0.3), 0)
		}
		return el
	case parser.ThematicBreak:
		return ui.Box(c).Height(1).Background(th.Rule).AlignSelf(ui.Stretch).Margin(th.em(0.25), 0)
	case parser.CodeBlock:
		return st.codeBlock(c, i)
	case parser.HTMLBlock:
		html := strings.TrimRight(d.Lines(i), "\n")
		if st.o.HTML != nil {
			box := ui.Column(c)
			return box.Children(func() { st.o.HTML(c, html) })
		}
		el := ui.Text(c, html).Font(th.CodeFont).FontSize(th.em(th.CodeSize)).TextColor(th.Muted)
		st.note(el.ID(), i, 0)
		return el
	case parser.MathBlock:
		tex := strings.TrimRight(d.Lines(i), "\n")
		if st.o.Math != nil {
			box := ui.Column(c)
			return box.Children(func() { st.o.Math(c, tex) })
		}
		box := ui.ScrollHorizontal(c).AlignSelf(ui.Stretch)
		return box.Children(func() {
			el := ui.Text(c, tex).Font(th.CodeFont).FontSize(th.em(th.CodeSize)).TextColor(th.Muted).NoWrap().Margin(0, ui.Auto)
			st.note(el.ID(), i, 0)
		})
	case parser.Quote:
		if b.Alert != parser.NoAlert {
			return st.alert(c, i, b.Alert, base)
		}
		s := base
		s.color = th.QuoteText
		// The bar on the side lines start: the right right to left.
		q := ui.Column(c).BorderStartWidth(th.QuoteBarWidth).BorderColor(th.QuoteBar).PaddingStart(th.em(0.85)).TextColor(th.QuoteText)
		return q.Children(func() { st.blocks(c, i, false, s) })
	case parser.List:
		return st.list(c, i, base)
	case parser.Table:
		return st.table(c, i, base)
	}
	return ui.Box(c)
}

// alert builds a GitHub alert: a quote whose bar, icon and title take
// its kind's color, its text the color of text.
func (st *viewState) alert(c *ui.Context, i int, a parser.Alert, base spanStyle) ui.Element {
	th := &st.th
	color := th.Alerts[a-1]
	q := ui.Column(c).BorderStartWidth(th.QuoteBarWidth).BorderColor(color).PaddingStart(th.em(0.85))
	return q.Children(func() {
		title := ui.Row(c).AlignItems(ui.Center).Gap(th.em(0.5)).TextColor(color).Margin(0, 0, th.em(th.ItemSpacing*2), 0)
		title.Children(func() {
			if icon := alertIcon(a); icon != nil {
				ui.Icon(c, icon)
			}
			ui.Text(c, a.String()).FontWeight(th.StrongWeight)
		})
		st.blocks(c, i, false, base)
	})
}

// fadeIn fades in a block revealed a moment ago: text fades by its
// spans, and the rest of blocks, as a code block's box or a table's
// lines, by their opacity.
func (st *viewState) fadeIn(el ui.Element, b *parser.Block) {
	if st.fade == nil {
		return
	}
	switch b.Kind {
	case parser.Paragraph, parser.Heading, parser.List:
		return
	}
	if a := st.fade(b.Start); a < 1 {
		el.Opacity(a)
	}
}

type linkPill struct {
	el     ui.Element
	bounds ui.Rect
	bg     ui.Color
	border ui.Color
	radius float32
	size   float32
	padY   float32
	lineH  float32
}

// paragraph builds the text of block i: a paragraph, a heading or a cell.
func (st *viewState) paragraph(c *ui.Context, i int, base spanStyle) ui.Element {
	p := st.para(i, base)
	ps := p.pieces
	var el ui.Element
	switch {
	case len(ps) == 0:
		el = ui.Text(c, "")
	case ps[0].link == -1:
		el = ui.RichText(c, ps[0].spans...)
		ps = ps[1:]
	default:
		el = ui.RichText(c)
	}
	var pills []linkPill
	if len(ps) > 0 {
		el.Children(func() {
			for k := range ps {
				st.piece(c, i, &ps[k], &pills)
			}
		})
	}
	if len(pills) > 0 {
		// Exit transitions repaint a copy after the build pass expires. Keep
		// only paragraph-relative geometry once the layout has committed.
		paragraph := el
		el.Draw(func(pa *ui.Painter, box ui.Rect) {
			if paragraph.Valid() {
				eb := paragraph.LayoutBounds()
				for i := range pills {
					pill := &pills[i]
					if pill.el.Valid() {
						pill.bounds = pill.el.LayoutBounds()
						pill.bounds.X -= eb.X
						pill.bounds.Y -= eb.Y
					}
					pill.el = ui.Element{}
				}
				paragraph = ui.Element{}
			}
			for _, pill := range pills {
				lb := pill.bounds
				if lb.W <= 0 || lb.H <= 0 || lb.H > pill.lineH*1.45 {
					continue
				}
				pillH := pill.size*1.32 + 2*pill.padY
				rx := box.X + lb.X
				ry := box.Y + lb.Y
				pillY := ry + (lb.H-pillH)/2
				rect := ui.Rect{X: rx, Y: pillY, W: lb.W, H: pillH}
				pa.Fill(rect, pill.bg, pill.radius)
				if pill.border.A > 0 {
					pa.Stroke(rect, pill.border, pill.radius, 1)
				}
			}
		})
	}
	if objects := p.objects; len(objects) > 0 {
		el.DrawObjects(func(pa *ui.Painter, at int, r ui.Rect) {
			if k, ok := slices.BinarySearchFunc(objects, at, func(o mathObject, at int) int { return o.rune - at }); ok && objects[k].draw != nil {
				objects[k].draw(pa, r)
			}
		})
	}
	st.note(el.ID(), i, -1)
	return el
}

// piece builds a link, or text after one, within a paragraph.
func (st *viewState) piece(c *ui.Context, block int, pc *piece, pills *[]linkPill) {
	switch {
	case pc.link == -1:
		ui.RichText(c, pc.spans...)
	case pc.link < -1:
		// A footnote reference: it scrolls to the footnote.
		in := st.doc.Inlines(block)[-2-pc.link]
		l := ui.Link(c, "", "")
		l.Children(func() { ui.RichText(c, pc.spans...) })
		if l.Clicked() {
			if i, ok := st.doc.Footnote(in.Text); ok {
				st.scrollTo = i
			}
		}
	default:
		in := st.doc.Inlines(block)[pc.link]
		if pc.dest != "" {
			// A mention or a reference, which Options.Resolve made a link,
			// or code, which Options.CodeLink did.
			in.Dest, in.Auto = pc.dest, true
		}
		st.link(c, block, pc.link, &in, linkPlainLabel(pc.spans), pc.spans, pc.iconPill, pc.filePill, pills)
	}
}

// link builds a link to in.Dest whose text spans render without hover
// underlines, brightening text and chip background on hover instead.
func (st *viewState) link(c *ui.Context, block, inlineIdx int, in *parser.Inline, label string, spans []ui.Span, iconPill, filePill bool, pills *[]linkPill) {
	dest := in.Dest
	interactive := true
	if st.o.LinkInteractive != nil && !in.Pending && dest != "" {
		interactive = st.o.LinkInteractive(dest)
	}
	hoverKey := (uint64(uint32(block)) << 32) | uint64(uint32(inlineIdx))
	hovered := interactive && !in.Pending && st.hovered[hoverKey]
	wrapped := iconPill && st.wrapped[hoverKey]
	look := st.linkLook(spans, filePill)
	baseBg, hoverBg, baseBorder, hoverBorder := look.bg, look.hoverBG, look.border, look.hoverBorder
	pillSize, lineH := look.size, look.lineHeight
	rendered := st.linkSpans(spans, iconPill, wrapped, hovered, look)
	l := ui.RichText(c, rendered...)
	nowHovered := false
	if interactive {
		l.Role(ui.RoleLink).Focusable().Cursor(ui.CursorPointer)
		nowHovered = !in.Pending && (l.Hovered() || l.FocusVisible())
		if nowHovered != hovered {
			if st.hovered == nil {
				st.hovered = make(map[uint64]bool)
			}
			if nowHovered {
				st.hovered[hoverKey] = true
			} else {
				delete(st.hovered, hoverKey)
			}
			c.Invalidate()
		}
	}
	if iconPill && baseBg.A > 0 {
		lb := l.LayoutBounds()
		nowWrapped := lb.H > lineH*1.45
		if nowWrapped != wrapped {
			if st.wrapped == nil {
				st.wrapped = make(map[uint64]bool)
			}
			if nowWrapped {
				st.wrapped[hoverKey] = true
			} else {
				delete(st.wrapped, hoverKey)
			}
			c.Invalidate()
		}
		if !wrapped && !nowWrapped && pills != nil {
			bg, border := baseBg, baseBorder
			if nowHovered {
				if hoverBg.A > 0 {
					bg = hoverBg
				}
				if hoverBorder.A > 0 {
					border = hoverBorder
				}
			}
			*pills = append(*pills, linkPill{
				el:     l,
				bg:     bg,
				border: border,
				radius: st.th.LinkRadius,
				size:   pillSize,
				padY:   st.th.LinkPaddingY,
				lineH:  lineH,
			})
		}
	}
	if interactive && !in.Pending {
		switch {
		case st.o.OnLink != nil:
			l.OnClick(func() { st.o.OnLink(dest) })
		case strings.HasPrefix(dest, "#"):
			l.OnClick(func() { st.scrollTo = st.anchorNamed(dest[1:]) })
		case linkAllowed(dest, st.o.Router != nil || c.Router() != nil):
			l.OnClick(func() {
				r := st.o.Router
				if r == nil {
					r = c.Router()
				}
				if r != nil && !strings.Contains(dest, ":") {
					r.Push(dest)
				} else {
					c.OpenURL(dest)
				}
			})
		}
	}
	if interactive && st.o.LinkMenu != nil && !in.Pending && dest != "" && !strings.HasPrefix(dest, "#") {
		l.ContextMenu(func(m *ui.Menu) { st.o.LinkMenu(m, dest) })
	}
	ink := look.ink
	if nowHovered && look.hoverInk.A > 0 {
		ink = look.hoverInk
	}
	l.TextColor(ink)
	if label != "" {
		l.Label(label)
	}
	tip := st.linkTooltip(in, interactive)
	if st.o.Preview != nil && !in.Pending && dest != "" {
		if fill := st.o.Preview(c, dest); fill != nil {
			if tip != "" {
				l.Description(tip)
			}
			ui.TooltipBase(c, l, fill)
			return
		}
	}
	if tip != "" {
		l.Tooltip(tip)
	}
}

// list builds a list.
func (st *viewState) list(c *ui.Context, i int, base spanStyle) ui.Element {
	d := st.doc
	th := &st.th
	b := d.Block(i)
	depth, width := st.listMetrics(c, i)
	col := ui.Column(c).Role(ui.RoleList)
	return col.Children(func() {
		n := b.Number
		first := true
		for j := i + 1; j < d.Block(i).Next; j = d.Block(j).Next {
			row := ui.Row(c).AlignItems(ui.Start).Role(ui.RoleListItem)
			if !first {
				gap := th.BlockSpacing
				if b.Tight {
					gap = th.ItemSpacing
				}
				row.Margin(th.em(gap), 0, 0, 0)
			}
			if st.scrollTo == j {
				// An item an anchor named (Options.AnchorBlock).
				row.ScrollIntoView()
				st.scrollTo = -1
			}
			num := n
			row.Children(func() {
				st.marker(c, b, j, num, depth, width)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() { st.blocks(c, j, b.Tight, base) })
			})
			n++
			first = false
		}
	})
}

// marker builds the marker of item j of list: a bullet, its number, or its
// check box.
func (st *viewState) marker(c *ui.Context, list *parser.Block, j, n, depth int, width float32) {
	th := &st.th
	item := st.doc.Block(j)
	box := ui.Row(c).Width(width).Shrink(0).Unselectable()
	if st.fade != nil {
		if a := st.fade(item.Start); a < 1 {
			box.Opacity(a)
		}
	}
	box.Children(func() {
		switch {
		case item.Task != parser.NoTask:
			size := th.em(0.95)
			lineH := th.FontSize * th.LineHeight * 1.2
			checked := item.Task == parser.Checked
			cb := ui.Box(c).Size(size, size).Radius(max(3, size/5)).Margin(max(0, (lineH-size)/2-1), 0, 0, 0).Role(ui.RoleCheckBox).Checked(checked)
			if onTask := st.o.OnTask; onTask != nil {
				// A control, named by its task, which asks the app for
				// the other state: the source decides what it shows.
				cb.Focusable().Label(st.taskName(j))
				if cb.Clicked() {
					onTask(lineAt(st.doc.Source(), item.Start), !checked)
				}
			} else {
				cb.ReadOnly(true)
			}
			if checked {
				cb.Background(th.Checkbox).Draw(func(p *ui.Painter, r ui.Rect) {
					path := &ui.Path{}
					path.MoveTo(r.X+r.W*0.25, r.Y+r.H*0.52)
					path.LineTo(r.X+r.W*0.43, r.Y+r.H*0.7)
					path.LineTo(r.X+r.W*0.76, r.Y+r.H*0.32)
					p.StrokePath(path, max(1.5, r.W/9), ui.RGB(255, 255, 255))
				})
			} else {
				cb.Border(1.5, th.Muted)
			}
		case list.Ordered:
			ui.Text(c, itoa(n)+string(list.Marker)).TextColor(th.Muted).Width(width - th.em(0.4)).TextAlign(ui.End).FontFeatures("tnum")
		default:
			bullets := [...]string{"•", "◦", "▪"}
			ui.Text(c, bullets[min(depth, 2)]).TextColor(th.Muted).Width(width - th.em(0.5)).TextAlign(ui.Center)
		}
	})
}

// footnotes builds the footnotes, below a rule, in order.
func (st *viewState) footnotes(c *ui.Context) {
	if len(st.notes) == 0 {
		return
	}
	d := st.doc
	th := &st.th
	ui.Box(c).Height(1).Background(th.Rule).AlignSelf(ui.Stretch).Margin(th.em(1.2), 0, th.em(0.6), 0)
	base := spanStyle{color: th.Muted, size: th.em(0.875)}
	for i := 1; i < d.Len(); i++ {
		b := d.Block(i)
		if b.Kind != parser.FootnoteDefinition {
			continue
		}
		num := st.notes[parser.NormalizeLabel(b.Label())]
		row := ui.Row(c).AlignItems(ui.Start).Margin(th.em(0.25), 0, 0, 0)
		if st.scrollTo == i {
			row.ScrollIntoView()
			st.scrollTo = -1
		}
		row.Children(func() {
			ui.Text(c, itoa(num)+".").TextColor(th.Muted).FontSize(th.FontSize).Width(th.em(1.6)).Shrink(0).Unselectable()
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).TextColor(th.Muted).Children(func() { st.blocks(c, i, false, base) })
		})
	}
}

func selectedID(p ui.SelectedText) uint64 { return p.ID }
