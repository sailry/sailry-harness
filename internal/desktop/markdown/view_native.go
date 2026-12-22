package markdown

import (
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// ViewElement stays mounted as the source changes, including when a stream finishes.
type ViewElement struct {
	ui.Element
	st *viewState
}

func (v *ViewElement) Revealed() ui.Reader[bool] { return v.st.revealed }

// Revealed reads the view's current reveal state in a reactive binding.
func Revealed(v *ViewElement) bool { return v != nil && v.Revealed().Get() }

// ScrollToAnchor also remembers a heading still to arrive in a stream.
func (v *ViewElement) ScrollToAnchor(name string) bool {
	v.st.pendingAnchor = strings.TrimPrefix(name, "#")
	return v.st.followAnchor()
}

func (st *viewState) followAnchor() bool {
	if st.pendingAnchor == "" || st.doc == nil || !st.scroll(st.anchorNamed(st.pendingAnchor)) {
		return false
	}
	st.pendingAnchor = ""
	return true
}

// View follows finished Markdown, as a constant or a reactive source.
func View[V ui.StringValue](src V, o *Options) *ViewElement { return Stream(src, true, o) }

func readValue[T string | bool](v any) func() T {
	switch x := v.(type) {
	case func() T:
		return x
	case interface{ Get() T }:
		return x.Get
	}
	value := reflect.ValueOf(v).Convert(reflect.TypeFor[T]()).Interface().(T)
	return func() T { return value }
}

// Stream follows both the text and completion state without replacing the view.
func Stream[V ui.StringValue, D ui.BoolValue](src V, done D, o *Options) *ViewElement {
	if o == nil {
		o = &defaultOptions
	}
	c := ui.Current()
	st := newState()
	st.o = o
	st.pendingAnchor = strings.TrimPrefix(o.Anchor, "#")
	st.revealed = ui.NewSignal(false)
	st.targets = make(map[int]ui.Element)
	st.rows = ui.NewSignalFunc([]*blockRow(nil), slices.Equal)
	root := ui.Column()
	// Palette colors follow the window at paint time. Only a change in
	// metrics needs new spans, column measurements and block spacing.
	ui.Watch(c.Theme, func(t, prev *ui.Theme) {
		if prev != nil && t.Font == prev.Font && t.FontSize == prev.FontSize && t.Radius == prev.Radius {
			return
		}
		st.def = DefaultTheme(t)
		st.setTheme(st.def)
		th := &st.th
		root.BaseStyle(style.FontSize(th.FontSize), style.LineHeight(th.LineHeight), style.TextColor(th.Text), style.Font(th.Font), style.MinWidth(0))
		if st.doc != nil {
			st.resetRows()
			st.syncRows(c)
		}
	})
	if !o.ShareSelection {
		copyMD := func() { c.Clipboard().SetData(markdownData(st.copyMarkdown(root.SelectedTexts()))) }
		root.Selectable().CopyData(st.copyData).ContextMenu(func(m *ui.Menu) {
			m.EditItems()
			m.Item(localized(c.Locale()).copyAsMarkdown).OnClick(copyMD)
		}).OnKey(func(k ui.KeyEvent) bool {
			if k.Mods == ui.Cmd|ui.Shift && k.Key == ui.KeyC {
				copyMD()
				return true
			}
			return false
		})
	} else if outer := outerView(c); outer != nil {
		n := nestedView{st, outer.cur}
		outer.nested = append(outer.nested, n)
		ui.OnCleanup(func() { outer.nested = slices.DeleteFunc(outer.nested, func(v nestedView) bool { return v == n }) })
	}
	root.Children(func() { st.streamRows(c, st.rows, spanStyle{}) })
	text, finished := readValue[string](src), readValue[bool](done)
	tick := ui.NewSignal(0).OwnedWrite()
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	type input struct {
		text string
		done bool
		tick int
	}
	ui.Watch(func() input { return input{text(), finished(), tick.Get()} }, func(in, _ input) {
		animating := st.prepare(c, in.text, !in.done)
		st.syncRows(c)
		st.revealed.Set(st.reveal.revealed())
		if animating && cancel == nil {
			cancel = c.After(16*time.Millisecond, func() { cancel = nil; tick.Set(tick.Peek() + 1) })
		}
		if !st.followAnchor() && st.scrollTo >= 0 {
			st.scroll(st.scrollTo)
		}
	})
	return &ViewElement{root, st}
}

func (st *viewState) streamRows(c *ui.Context, rows *ui.Signal[[]*blockRow], base spanStyle) {
	ui.For(rows, func(r *blockRow) *blockRow { return r }, func(r *blockRow) {
		ui.Column().Style(style.PaddingTop(r.top)).Children(func() {
			if r.kind == parser.Paragraph {
				st.streamParagraph(c, r.index, base, r.version)
				return
			}
			if r.kind == parser.Table || r.kind == parser.List || r.kind == parser.Quote {
				st.streamContainer(c, r, base)
				return
			}
			ui.Dynamic(func() {
				r.version.Get()
				prev := outerView(c)
				setBuilding(c, st)
				defer setBuilding(c, prev)
				if r.kind == parser.FootnoteDefinition {
					st.footnote(c, r.index, r.firstNote)
				} else {
					st.block(c, r.index, base, r.opacity)
				}
			})
		})
	})
}

type viewRuntime struct {
	def           *Theme
	rows          *ui.Signal[[]*blockRow]
	revealed      *ui.Signal[bool]
	targets       map[int]ui.Element
	generation    int
	pendingAnchor string
}

func (st *viewState) theme(*ui.Context)   { st.setTheme(st.def) }
func (st *viewState) resetRows()          { st.generation++ }
func selectedID(p ui.SelectedText) uint64 { return p.Element.ID() }
func (st *viewState) note(id uint64, block, line int) {
	st.elems = append(st.elems, elemInfo{id, block, line})
	ui.OnCleanup(func() {
		for k := len(st.elems) - 1; k >= 0; k-- {
			if st.elems[k].id == id {
				last := len(st.elems) - 1
				st.elems[k] = st.elems[last]
				st.elems = st.elems[:last]
				break
			}
		}
	})
}

func (st *viewState) scroll(i int) bool {
	if i < 0 {
		return false
	}
	if target := st.targets[i]; target.Valid() {
		target.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start})
		st.scrollTo = -1
	} else {
		st.scrollTo = i
	}
	return true
}

func (st *viewState) target(i int, el ui.Element) {
	st.targets[i] = el
	ui.OnCleanup(func() {
		if st.targets[i] == el {
			delete(st.targets, i)
		}
	})
	if st.scrollTo == i {
		st.scroll(i)
	}
}

// A row owns one block of the document or a quote. An append leaves the
// preceding elements and their focus alone.
type blockRow struct {
	index, start    int
	kind            parser.Kind
	top             float32
	firstNote       bool
	version         *ui.Signal[int]
	generation, end int
	open, fading    bool
	revisions       []uint32
	children        *ui.Signal[[]*blockRow]
	alert           parser.Alert
	items           *ui.Signal[[]listItem]
	listWidth       *ui.Signal[float32]
	listGap         *ui.Signal[float32]
	tight           bool
	align           []parser.Align
	frame           *ui.Signal[int] // table measurements also follow opacity-only frames
	opacity         *ui.Signal[float32]
}

// An appended list shares one parser block, but only its changing items need
// new elements. Reconcile on item identity, including late inline revisions.
type listItem struct {
	index, number, start, end, next int
	revision                        uint32
	open, fading                    bool
}

func (st *viewState) syncList(c *ui.Context, r *blockRow, b *parser.Block) bool {
	_, width := st.listMetrics(c, r.index)
	gap := st.th.BlockSpacing
	if b.Tight {
		gap = st.th.ItemSpacing
	}
	reset := r.items == nil
	if reset {
		r.items = ui.NewSignalFunc([]listItem(nil), slices.Equal)
		r.listWidth = ui.NewSignal(width)
		r.listGap = ui.NewSignal(st.th.em(gap))
	} else {
		r.listWidth.Set(width)
		r.listGap.Set(st.th.em(gap))
	}
	old := r.items.Peek()
	items := make([]listItem, 0, len(old))
	for j := r.index + 1; j < b.Next; j = st.doc.Block(j).Next {
		item := st.doc.Block(j)
		k := len(items)
		row := listItem{index: j, number: b.Number + k, start: item.Start, end: item.End, next: item.Next, open: item.Open}
		// Only nested tables still measure their cells on fade frames.
		if st.fade != nil && st.fade(max(item.Start, item.End-1)) < 1 {
			for n := j + 1; n < item.Next; n++ {
				if st.doc.Block(n).Kind == parser.Table {
					row.fading = true
					break
				}
			}
		}
		if k < len(old) {
			row.revision = old[k].revision
			// Only multi-block items have internal gaps affected by tightness.
			spacingChanged := r.tight != b.Tight && j+1 < item.Next && st.doc.Block(j+1).Next < item.Next
			if row.fading && old[k].fading || spacingChanged {
				row.revision++
			}
		}
		for n := j; n < item.Next; n++ {
			sub := st.doc.Block(n)
			if n-r.index >= len(r.revisions) || r.revisions[n-r.index] != sub.Revision() {
				row.revision++
				break
			}
		}
		items = append(items, row)
	}
	r.tight = b.Tight
	r.items.Set(items)
	return reset
}

func (st *viewState) syncRows(c *ui.Context) {
	st.beginBlocks()
	st.syncBlockRows(c, 0, st.rows)
	st.endBlocks()
}

// The quote owns a stable frame and reconciles its children just like the
// document. Report syntax changes to parent block overrides without
// rechecking descendants at every nesting level or on opacity-only frames.
func (st *viewState) syncBlockRows(c *ui.Context, parent int, target *ui.Signal[[]*blockRow]) bool {
	d := st.doc
	sourceChanged := false
	old := target.Peek()
	rows := make([]*blockRow, 0, len(old))
	add := func(i int, top float32, firstNote bool) {
		b := d.Block(i)
		var r *blockRow
		if len(rows) < len(old) {
			r = old[len(rows)]
		}
		// Retained elements cannot carry their selection into a replacement
		// document, or a table's bindings into a different column layout.
		container := b.Kind == parser.Table || b.Kind == parser.List || b.Kind == parser.Quote
		if r == nil || r.index != i || r.start != b.Start || r.kind != b.Kind || r.top != top || r.firstNote != firstNote ||
			(b.Kind == parser.Paragraph || container) && r.generation != st.generation ||
			b.Kind == parser.Quote && r.alert != b.Alert ||
			b.Kind == parser.Table && !slices.Equal(r.align, b.Align) {
			sourceChanged = true
			r = &blockRow{index: i, start: b.Start, kind: b.Kind, top: top, firstNote: firstNote, version: ui.NewSignal(0)}
			switch b.Kind {
			case parser.Quote:
				r.alert = b.Alert
				r.children = ui.NewSignalFunc([]*blockRow(nil), slices.Equal)
				r.opacity = ui.NewSignal(float32(1))
			case parser.Table:
				r.align, r.frame = slices.Clone(b.Align), ui.NewSignal(0)
			case parser.CodeBlock, parser.HTMLBlock, parser.MathBlock, parser.ThematicBreak:
				// Only the outer box fades. Keep highlighted text and any
				// controls mounted until the source or renderer changes.
				r.opacity = ui.NewSignal(float32(1))
			}
		}
		next := b.Next
		if r.children != nil {
			next = i + 1
		}
		changed := r.generation != st.generation || r.end != b.End || r.open != b.Open || len(r.revisions) != next-i
		if r.children != nil {
			changed = st.syncBlockRows(c, i, r.children) || changed
		}
		sourceChanged = sourceChanged || changed
		fading := st.fade != nil && st.fade(max(b.Start, b.End-1)) < 1
		fadeFrame := r.fading || fading
		if r.opacity != nil {
			opacity := float32(1)
			if st.fade != nil {
				opacity = st.fade(r.start)
			}
			r.opacity.Set(opacity)
		} else if !container && b.Kind != parser.Paragraph && b.Kind != parser.Heading && fadeFrame {
			changed = true
		}
		retain := b.Kind == parser.List && (st.o.Block == nil || st.o.DefaultLists)
		for j := i; j < next; j++ {
			sub := d.Block(j)
			switch sub.Kind {
			case parser.CodeBlock:
				if cs := st.codes[sub.Start]; cs != nil {
					cs.seen = true
				}
			case parser.Table:
				if ts := st.tables[sub.Start]; ts != nil {
					ts.seen = true
				}
			case parser.Paragraph, parser.Heading, parser.TableCell:
				d.Inlines(j)
			}
		}
		if b.Kind == parser.List {
			reset := st.syncList(c, r, b)
			if retain {
				changed = reset
			}
		}
		r.generation, r.end, r.open, r.fading = st.generation, b.End, b.Open, fading
		for j := i; j < next; j++ {
			sub := d.Block(j)
			if j-i >= len(r.revisions) {
				r.revisions = append(r.revisions, 0)
			}
			revised := r.revisions[j-i] != sub.Revision()
			sourceChanged = sourceChanged || revised
			// Healed tail inlines also get a fresh revision when reparsed.
			if !retain && revised {
				changed = true
			}
			r.revisions[j-i] = sub.Revision()
		}
		r.revisions = r.revisions[:next-i]
		if changed {
			r.version.Set(r.version.Peek() + 1)
		}
		if r.frame != nil && (changed || fadeFrame) {
			r.frame.Set(r.frame.Peek() + 1)
		}
		rows = append(rows, r)
	}
	st.eachBlock(parent, false, func(j int, top float32) { add(j, top, false) })
	if parent == 0 && len(st.notes) > 0 {
		first := true
		for i := 1; i < d.Len(); i++ {
			if d.Block(i).Kind == parser.FootnoteDefinition {
				add(i, 0, first)
				first = false
			}
		}
	}
	target.Set(rows)
	return sourceChanged || len(old) != len(rows)
}
