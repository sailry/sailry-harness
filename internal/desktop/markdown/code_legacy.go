//go:build !mygo1

package markdown

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// codeBlock builds code block i, through the hooks of the options.
func (st *viewState) codeBlock(c *ui.Context, i int) ui.Element {
	cb, f := st.codeView(i)
	if f != nil {
		return ui.Column(c).Children(func() { f(c, cb) })
	}
	return DefaultCodeBlock(c, cb)
}

// Card keeps the action outside the horizontal scroller. Reserving its space
// even while hidden keeps long lines visible and wrapping stable on hover.
func (b *CodeBlockView) Card(c *ui.Context, copyButton func(*ui.Context) ui.Element) ui.Element {
	th := &b.st.th
	const inset = 8
	box := ui.Column(c).Direction(ui.LeftToRight).AlignSelf(ui.Stretch).MinWidth(0).
		Background(th.CodeBlockBackground).Border(1, th.CodeBlockBorder).Radius(th.CodeBlockRadius).Clip().
		MinHeight(2*inset + CodeCopySize).Role(ui.RoleGroup).Label(codeLabel(b.Language))
	return box.Children(func() {
		b.Body(c).MarginRight(inset + CodeCopySize)
		btn := copyButton(c.Key("copy")).Absolute().Top(inset).Right(inset)
		if !box.Hovered() && !btn.FocusVisible() {
			btn.Opacity(0)
		}
	})
}

// CopyButton builds a button copying the block's code, which shows that
// it did for two seconds, and waits for a block being written to close.
func (b *CodeBlockView) CopyButton(c *ui.Context) ui.Element {
	st := b.st
	th := &st.th
	cs := st.codeState(b.Index)
	copied := !cs.copiedAt.IsZero() && c.Now().Sub(cs.copiedAt) < 2*time.Second
	tx := localized(c.Locale())
	btn := ui.ButtonBase(c).Size(CodeCopySize, CodeCopySize).Radius(5).Center().Label(tx.copyCode).Disabled(b.Open)
	if btn.Hovered() {
		btn.Background(th.Text.Alpha(0.08))
	}
	icon := copyIcon
	if copied {
		icon = checkIcon
		btn.Label(tx.copied)
	}
	btn.Children(func() {
		size := th.em(0.95)
		ui.Icon(c, icon).Size(size, size).TextColor(th.Muted)
	})
	if btn.Clicked() {
		c.WriteClipboard(b.Code())
		cs.copiedAt = c.Now()
		c.After(2 * time.Second)
	}
	return btn
}

// Body builds the block's code, highlighted, selectable with the view's
// text, scrolling sideways unless Options.WrapCode.
func (b *CodeBlockView) Body(c *ui.Context) ui.Element {
	st := b.st
	th := &st.th
	cs := st.codeState(b.Index)
	st.highlight(cs, b.Index)
	pad := th.em(th.CodeBlockPadding)
	var outer ui.Element
	if st.o.WrapCode {
		outer = ui.Column(c)
	} else {
		outer = ui.ScrollHorizontal(c)
	}
	// Code reads left to right in a right-to-left interface too, as in
	// editors.
	outer.Direction(ui.LeftToRight).AlignSelf(ui.Stretch).Font(th.CodeFont).FontSize(th.em(th.CodeSize)).LineHeight(th.CodeLineHeight)
	return outer.Children(func() {
		col := ui.Column(c).Padding(pad)
		if !st.o.WrapCode {
			col.Shrink(0)
		}
		col.Children(func() {
			for k := range cs.chunks {
				ch := &cs.chunks[k]
				el := ui.RichText(c, ch.spans...)
				if !st.o.WrapCode {
					el.NoWrap()
				}
				st.note(el.ID(), b.Index, k*chunkLines)
			}
		})
	})
}
