package markdown

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func (p *para) dataOnly() bool {
	return len(p.pieces) == 1 && p.pieces[0].link == -1 && len(p.objects) == 0
}

// Keep the selectable element outside the dynamic block. A new chunk or fade
// frame changes its runs, not the element holding the selection endpoints.
func (st *viewState) streamParagraph(c *ui.Context, i int, base spanStyle, version *ui.Signal[int]) {
	box := ui.Column().Style(s.MinWidth(0))
	st.target(i, box)
	box.Children(func() {
		runs := ui.NewSignalFunc([]span(nil), slices.Equal).OwnedWrite()
		build := func() []span {
			if version != nil {
				version.Get()
			}
			prev, outer := st.cur, outerView(c)
			st.cur = i
			setBuilding(c, st)
			defer func() {
				st.cur = prev
				setBuilding(c, outer)
			}()
			// Embeds can replace a paragraph as the syntax or policy changes.
			if f := st.o.Block; f != nil && f(c, st.doc, i) {
				return nil
			}
			if imagesOnly(st.doc.Inlines(i)) {
				st.images(c, i)
				return nil
			}
			p := st.para(i, base)
			if p.dataOnly() {
				return p.pieces[0].spans
			}
			st.richParagraph(c, i, p)
			return nil
		}
		ui.Dynamic(func() { runs.Set(build()) })
		ui.Show(func() bool { return len(runs.Get()) > 0 }, func() {
			el := ui.Spans(func() []ui.Span { return nativeSpans(runs.Get()) })
			st.note(el.ID(), i, -1)
		})
	})
}

// Inline objects are real children of RichText in MyGo 1. Keeping the joiners
// and objects in their original order also keeps selection offsets exact.
func (st *viewState) paragraph(c *ui.Context, i int, base spanStyle) ui.Element {
	return st.renderParagraph(c, i, st.para(i, base))
}

func (st *viewState) renderParagraph(c *ui.Context, i int, p *para) ui.Element {
	// Data-only runs need no inline child nodes or second composition at layout.
	// Keep the same paragraph as the selection and copy target.
	if p.dataOnly() {
		el := paragraphSpans(p.pieces[0].spans, p.fading)
		st.note(el.ID(), i, -1)
		return el
	}
	return st.richParagraph(c, i, p)
}

func paragraphSpans(runs []span, fading bool) ui.Element {
	if fading {
		return ui.Spans(func() []ui.Span { return nativeSpans(runs) })
	}
	return ui.Spans(nativeSpans(runs))
}

func (st *viewState) richParagraph(c *ui.Context, i int, p *para) ui.Element {
	var pills []*nativePill
	el := ui.RichText(func() {
		obj := 0
		for _, pc := range p.pieces {
			var link *nativePill
			if pc.link != -1 {
				link = st.pill(i, pc)
				if pc.iconPill {
					pills = append(pills, link)
				}
			}
			spans := pc.spans
			for len(spans) > 0 {
				sp := spans[0]
				var run ui.Element
				if sp.ObjectWidth > 0 {
					draw := p.objects[obj].draw
					obj++
					spans = spans[1:]
					height := sp.ObjectHeight + sp.ObjectDescent
					if height <= 0 {
						height = sp.Size
					}
					run = ui.Box().Style(s.Width(sp.ObjectWidth), s.Height(height), s.NoShrink(true), s.BaselineShift(-sp.ObjectDescent)).AccessHidden(true)
					if draw != nil {
						run.Draw(draw)
					}
					if link != nil && pc.iconPill {
						if !link.icon.Valid() {
							link.icon = run
						} else {
							link.tail = run
						}
					}
				} else {
					end := 1
					for end < len(spans) && spans[end].ObjectWidth == 0 {
						end++
					}
					runs := spans[:end]
					spans = spans[end:]
					if link != nil && pc.iconPill {
						run = ui.Spans(func() []ui.Span {
							return nativeSpans(st.linkSpans(runs, true, link.wrapped.Get(), false, link.linkLook))
						})
					} else {
						run = paragraphSpans(runs, p.fading)
					}
					if link != nil {
						link.text = run
					}
				}
				if link != nil {
					st.bindLink(c, run, link)
				}
			}
		}
	})
	if len(pills) > 0 {
		// A link spanning lines needs per-run backgrounds rather than a
		// rectangle covering unrelated words. Follow the paragraph's layout.
		ui.Watch(el.Size().Get, func(_, _ ui.Size) {
			for _, pill := range pills {
				pill.wrapped.Set(pill.text.LayoutBounds().H > pill.lineHeight*1.45)
			}
		})
		el.Draw(func(pa *ui.Painter, box ui.Rect) {
			for _, p := range pills {
				p.paint(pa, el, box)
			}
		})
		el.OnPointerMove(func(x, y float32) {
			for _, p := range pills {
				p.hover(el, p.bounds.Contains(ui.Point{X: x, Y: y}))
			}
		}).OnHover(func(in bool) {
			if !in {
				for _, p := range pills {
					p.hover(el, false)
				}
			}
		})
	}
	st.note(el.ID(), i, -1)
	return el
}

type nativePill struct {
	in               parser.Inline
	note, label      string
	interactive, hot bool
	icon, text, tail ui.Element
	bounds           ui.Rect
	linkLook
	height  float32
	wrapped *ui.Signal[bool]
}

func (st *viewState) pill(block int, pc piece) *nativePill {
	d, th := st.doc, &st.th
	p := &nativePill{interactive: true, label: linkPlainLabel(pc.spans), linkLook: st.linkLook(pc.spans, pc.filePill)}
	if pc.link < -1 {
		p.note = d.Inlines(block)[-2-pc.link].Text
		return p
	}
	p.in = d.Inlines(block)[pc.link]
	if pc.dest != "" {
		p.in.Dest, p.in.Auto = pc.dest, true
	}
	if f := st.o.LinkInteractive; f != nil && !p.in.Pending && p.in.Dest != "" {
		p.interactive = f(p.in.Dest)
	}
	p.height = p.size*1.32 + 2*th.LinkPaddingY
	if pc.iconPill {
		p.wrapped = ui.NewSignal(false).OwnedWrite()
	}
	return p
}

func (p *nativePill) hover(el ui.Element, hot bool) {
	if p.interactive && !p.in.Pending && hot != p.hot {
		p.hot = hot
		el.Repaint()
	}
}

func (p *nativePill) paint(pa *ui.Painter, el ui.Element, box ui.Rect) {
	if p.icon.Valid() && p.text.Valid() && el.Valid() {
		parent, icon, text := el.LayoutBounds(), p.icon.LayoutBounds(), p.text.LayoutBounds()
		x, end := min(icon.X, text.X), max(icon.X+icon.W, text.X+text.W)
		if p.tail.Valid() {
			tail := p.tail.LayoutBounds()
			x, end = min(x, tail.X), max(end, tail.X+tail.W)
		}
		p.bounds = ui.Rect{X: x - parent.X, Y: text.Y - parent.Y, W: end - x, H: text.H}
	}
	r := p.bounds
	if r.W <= 0 || r.H <= 0 || r.H > 1.45*p.lineHeight {
		return
	}
	r.X += box.X
	r.Y += box.Y + (r.H-p.height)/2
	r.H = p.height
	bg, border := p.bg, p.border
	if p.hot {
		if p.hoverBG.A > 0 {
			bg = p.hoverBG
		}
		if p.hoverBorder.A > 0 {
			border = p.hoverBorder
		}
	}
	pa.Fill(r, bg, p.radius)
	if border.A > 0 {
		pa.Border(r, border, 1, p.radius)
	}
}

func (st *viewState) bindLink(c *ui.Context, el ui.Element, p *nativePill) {
	o := st.o
	dest := p.in.Dest
	el.Style(s.TextColor(p.ink))
	if p.label != "" {
		el.Label(p.label)
	}
	if p.interactive && !p.in.Pending {
		el.Style(s.Cursor(s.CursorPointer))
		hover := s.Underline(false)
		if p.hoverInk.A > 0 {
			hover = s.Of(hover, s.TextColor(p.hoverInk))
		}
		if p.wrapped == nil && p.bg.A > 0 && p.hoverBG.A > 0 {
			hover = s.Of(hover, s.Background(p.hoverBG))
		}
		el.Style(s.Hover(hover))
		el.OnClick(func() {
			switch {
			case p.note != "":
				if i, ok := st.doc.Footnote(p.note); ok {
					st.scroll(i)
				}
			case o.OnLink != nil:
				o.OnLink(dest)
			case strings.HasPrefix(dest, "#"):
				st.scroll(st.anchorNamed(dest[1:]))
			case o.Router != nil && !strings.Contains(dest, ":") && linkAllowed(dest, true):
				o.Router.Push(dest)
			case linkAllowed(dest, false):
				c.OpenURL(dest)
			}
		})
		if o.LinkMenu != nil && dest != "" && !strings.HasPrefix(dest, "#") {
			el.ContextMenu(func(m *ui.Menu) { o.LinkMenu(m, dest) })
		}
	}
	tip := st.linkTooltip(&p.in, p.interactive)
	if o.Preview != nil && !p.in.Pending && dest != "" {
		ui.TooltipBase(el, tip, func(t ui.Element) {
			if f := o.Preview(c, dest); f != nil {
				f(t)
			}
		})
	} else if tip != "" {
		el.Tooltip(tip)
	}
}
