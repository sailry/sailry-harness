package markdown

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func (st *viewState) blocks(c *ui.Context, i int, tight bool, base spanStyle) {
	st.eachBlock(i, tight, func(j int, top float32) {
		ui.Column().Style(s.PaddingTop(top)).Children(func() {
			// A reactive embed policy belongs to the paragraph, not the
			// retained list item containing it.
			if st.o.Block != nil && st.doc.Block(j).Kind == parser.Paragraph {
				st.streamParagraph(c, j, base, nil)
				return
			}
			st.block(c, j, base, nil)
		})
	})
}

func (st *viewState) block(c *ui.Context, i int, base spanStyle, opacity *ui.Signal[float32]) {
	prev := st.cur
	st.cur = i
	defer func() { st.cur = prev }()
	b, th, o := st.doc.Block(i), &st.th, st.o
	box := ui.Column().Style(s.MinWidth(0))
	st.target(i, box)
	if opacity != nil {
		box.Style(s.Opacity(opacity.Get))
	} else if mark := st.reveal.opacityAt(b.Start); mark != nil && b.Kind != parser.Paragraph && b.Kind != parser.Heading && b.Kind != parser.List {
		box.Style(s.Opacity(mark.Get))
	}
	box.Children(func() {
		if o.Block != nil && o.Block(c, st.doc, i) {
			return
		}
		switch b.Kind {
		case parser.Paragraph:
			if imagesOnly(st.doc.Inlines(i)) {
				st.images(c, i)
			} else {
				st.paragraph(c, i, base)
			}
		case parser.Heading:
			h := th.Headings[b.Level-1]
			base.weight, base.size, base.color = h.Weight, th.em(h.Size), h.Color
			st.paragraph(c, i, base).Role(ui.RoleHeading).Level(b.Level)
			if h.Rule {
				ui.Box().Style(s.MarginTop(th.em(.3)), s.Height(1), s.Background(th.Rule))
			}
		case parser.ThematicBreak:
			ui.Box().Style(s.Height(1), s.Background(th.Rule), s.MarginY(th.em(.25)))
		case parser.CodeBlock:
			cb, f := st.codeView(i)
			if f != nil {
				f(c, cb)
			} else {
				DefaultCodeBlock(c, cb)
			}
		case parser.HTMLBlock, parser.MathBlock:
			text := strings.TrimRight(st.doc.Lines(i), "\n")
			math := b.Kind == parser.MathBlock
			f := o.HTML
			if math {
				f = o.Math
			}
			if f != nil {
				f(c, text)
				return
			}
			if math {
				box.Style(s.Overflow(s.ScrollX), s.Align(s.Center))
			}
			el := ui.Text(text).Style(s.Font(th.CodeFont), s.FontSize(th.em(th.CodeSize)), s.TextColor(th.Muted), s.NoWrap(math))
			st.note(el.ID(), i, 0)
		case parser.Quote:
			st.blocks(c, i, false, st.quote(c, box, b.Alert, base))
		case parser.List:
			st.list(c, i, base, box, nil)
		case parser.Table:
			st.table(c, i, base)
		}
	})
}

func (st *viewState) quote(c *ui.Context, box ui.Element, alert parser.Alert, base spanStyle) spanStyle {
	th := &st.th
	color := th.QuoteBar
	if alert != parser.NoAlert {
		color = th.Alerts[alert-1]
		ui.Row().Style(s.Align(s.Center), s.Gap(th.em(.5)), s.TextColor(color), s.MarginBottom(th.em(th.ItemSpacing*2))).Children(func() {
			if icon := alertIcon(alert); icon != nil {
				ui.Icon(icon)
			}
			ui.Text(alert.String()).Style(s.FontWeight(s.Weight(th.StrongWeight)))
		})
	} else {
		base.color = th.QuoteText
		box.Style(s.TextColor(base.color))
	}
	bar := s.Dynamic(func() s.Attr {
		if c.Direction() == ui.RightToLeft {
			return s.BorderWidth(0, th.QuoteBarWidth, 0, 0)
		}
		return s.BorderWidth(0, 0, 0, th.QuoteBarWidth)
	})
	box.Style(bar, s.BorderColor(color), s.PaddingStart(th.em(.85)))
	return base
}

// Separate the override from the default container. A hook that falls through
// on every append must not replace a retained list, table, or quote.
func (st *viewState) streamContainer(c *ui.Context, r *blockRow, base spanStyle) {
	box := ui.Column().Style(s.MinWidth(0))
	st.target(r.index, box)
	if r.opacity != nil {
		box.Style(s.Opacity(r.opacity.Get))
	} else if r.kind == parser.Table {
		box.Style(s.Opacity(func() float32 {
			r.frame.Get()
			if st.fade != nil {
				return st.fade(r.start)
			}
			return 1
		}))
	}
	box.Children(func() {
		standard := func() {
			if r.kind == parser.Quote {
				quote := ui.Column().Style(s.MinWidth(0))
				quote.Children(func() {
					st.streamRows(c, r.children, st.quote(c, quote, r.alert, base))
				})
				return
			}
			if r.kind == parser.Table {
				st.streamTable(c, r, base)
				return
			}
			list := ui.Column().Style(s.MinWidth(0))
			list.Children(func() { st.list(c, r.index, base, list, r) })
		}
		if st.o.Block == nil {
			standard()
			return
		}
		fallback := ui.NewSignal(false).OwnedWrite()
		ui.Dynamic(func() {
			r.version.Get()
			prev, outer := st.cur, outerView(c)
			st.cur = r.index
			setBuilding(c, st)
			defer func() {
				st.cur = prev
				setBuilding(c, outer)
			}()
			fallback.Set(!st.o.Block(c, st.doc, r.index))
		})
		ui.Show(fallback, standard)
	})
}

func (st *viewState) list(c *ui.Context, i int, base spanStyle, box ui.Element, retained *blockRow) {
	b, th := st.doc.Block(i), &st.th
	box.Role(ui.RoleList)
	var items *ui.Signal[[]listItem]
	var depth int
	var width func() float32
	if retained != nil && retained.items != nil {
		items = retained.items
		width = retained.listWidth.Get
		box.Style(s.Gap(retained.listGap.Get))
	} else {
		d, w := st.listMetrics(c, i)
		depth, width = d, func() float32 { return w }
		gap := th.BlockSpacing
		if b.Tight {
			gap = th.ItemSpacing
		}
		box.Style(s.Gap(th.em(gap)))
	}
	build := func(j, n int) {
		// The parser may have moved its block storage since mount.
		b := st.doc.Block(i)
		row := ui.Row().Style(s.Align(s.Start)).Role(ui.RoleListItem)
		st.target(j, row)
		row.Children(func() {
			st.marker(b, j, n, depth, width)
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { st.blocks(c, j, b.Tight, base) })
		})
	}
	if items != nil {
		ui.For(items, func(it listItem) int { return it.index }, func(it listItem) {
			render := func() {
				prev := outerView(c)
				setBuilding(c, st)
				defer setBuilding(c, prev)
				build(it.index, it.number)
			}
			// For mounts items outside the parent block's binding. Track
			// custom block dependencies on the retained item itself.
			if st.o.Block != nil {
				ui.Dynamic(render)
			} else {
				render()
			}
		})
		return
	}
	n := b.Number
	for j := i + 1; j < b.Next; j = st.doc.Block(j).Next {
		build(j, n)
		n++
	}
}

func (st *viewState) marker(list *parser.Block, j, n, depth int, width func() float32) {
	th, item := &st.th, st.doc.Block(j)
	box := ui.Row().Style(s.Width(width), s.NoShrink(true)).Unselectable()
	if mark := st.reveal.opacityAt(item.Start); mark != nil {
		box.Style(s.Opacity(mark.Get))
	}
	box.Children(func() {
		switch {
		case item.Task != parser.NoTask:
			size := th.em(.95)
			checked := item.Task == parser.Checked
			cb := ui.Box().Style(s.Width(size), s.Height(size), s.Radius(max(3, size/5)), s.MarginTop(max(0, (th.FontSize*th.LineHeight*1.2-size)/2-1))).Role(ui.RoleCheckBox).Checked(checked)
			if onTask := st.o.OnTask; onTask != nil {
				line := lineAt(st.doc.Source(), item.Start)
				cb.Focusable().Label(st.taskName(j)).OnClick(func() { onTask(line, !checked) })
			} else {
				cb.ReadOnly(true)
			}
			if checked {
				cb.Style(s.Background(th.Checkbox)).Draw(func(p *ui.Painter, r ui.Rect) {
					path := &ui.Path{}
					path.MoveTo(r.X+r.W*.25, r.Y+r.H*.52)
					path.LineTo(r.X+r.W*.43, r.Y+r.H*.7)
					path.LineTo(r.X+r.W*.76, r.Y+r.H*.32)
					p.StrokePath(path, max(1.5, r.W/9), s.RGB(255, 255, 255))
				})
			} else {
				cb.Style(s.BorderWidth(1.5), s.BorderColor(th.Muted))
			}
		case list.Ordered:
			ui.Text(itoa(n)+string(list.Marker)).Style(s.TextColor(th.Muted), s.Width(func() float32 { return width() - th.em(.4) }), s.TextAlign(s.End), s.FontFeatures("tnum"))
		default:
			ui.Text([...]string{"•", "◦", "▪"}[min(depth, 2)]).Style(s.TextColor(th.Muted), s.Width(func() float32 { return width() - th.em(.5) }), s.TextAlign(s.Center))
		}
	})
}

func (st *viewState) footnote(c *ui.Context, i int, first bool) {
	th := &st.th
	if first {
		ui.Box().Style(s.Height(1), s.Background(th.Rule), s.Margin(th.em(1.2), 0, th.em(.6), 0))
	}
	row := ui.Row().Style(s.Align(s.Start), s.MarginTop(th.em(.25)))
	st.target(i, row)
	row.Children(func() {
		ui.Text(itoa(st.noteNumber(st.doc.Block(i).Label()))+".").Style(s.TextColor(th.Muted), s.Width(th.em(1.6)), s.NoShrink(true)).Unselectable()
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.TextColor(th.Muted)).Children(func() { st.blocks(c, i, false, spanStyle{color: th.Muted, size: th.em(.875)}) })
	})
}
