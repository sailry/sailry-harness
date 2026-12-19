//go:build mygo1

package markdown

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Card reserves the action's width outside the horizontal scroll area.
func (b *CodeBlockView) Card(c *ui.Context, copyButton func(*ui.Context) ui.Element) ui.Element {
	th := &b.st.th
	const inset = 8
	hovered := ui.NewSignal(false)
	box := ui.Column().Direction(ui.LeftToRight).Style(
		s.MinWidth(0), s.Background(th.CodeBlockBackground), s.BorderWidth(1), s.BorderColor(th.CodeBlockBorder),
		s.Radius(th.CodeBlockRadius), s.Overflow(s.Clip), s.MinHeight(2*inset+CodeCopySize),
	).Role(ui.RoleGroup).Label(codeLabel(b.Language)).OnHover(hovered.Set)
	return box.Children(func() {
		b.Body(c).Style(s.MarginRight(inset + CodeCopySize))
		copyButton(c).Key("copy").Style(
			s.Position(s.Absolute), s.Top(inset), s.Right(inset),
			s.When(func() bool { return !hovered.Get() }, s.Opacity(0)), s.FocusVisible(s.Opacity(1)),
		)
	})
}

func (b *CodeBlockView) CopyButton(c *ui.Context) ui.Element {
	th := &b.st.th
	tx := localized(c.Locale())
	copied := ui.NewSignal(false)
	btn := ui.Row().Role(ui.RoleButton).Focusable().Disabled(b.Open).Style(
		s.Width(CodeCopySize), s.Height(CodeCopySize), s.Radius(5), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(th.Text.Alpha(.08))),
	)
	btn.Label(func() string {
		if copied.Get() {
			return tx.copied
		}
		return tx.copyCode
	})
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	btn.OnClick(func() {
		c.WriteClipboard(b.Code())
		copied.Set(true)
		if cancel != nil {
			cancel()
		}
		cancel = c.After(2*time.Second, func() { copied.Set(false) })
	})
	return btn.Children(func() {
		ui.Dynamic(func() {
			icon := copyIcon
			if copied.Get() {
				icon = checkIcon
			}
			size := th.em(.95)
			ui.Icon(icon).Style(s.Width(size), s.Height(size), s.TextColor(th.Muted))
		})
	})
}

func (b *CodeBlockView) Body(c *ui.Context) ui.Element {
	st := b.st
	th := &st.th
	cs := st.codeState(b.Index)
	st.highlight(cs, b.Index)
	outer := ui.Column().Direction(ui.LeftToRight).Style(s.MinWidth(0), s.Font(th.CodeFont), s.FontSize(th.em(th.CodeSize)), s.LineHeight(th.CodeLineHeight))
	if !st.o.WrapCode {
		outer.Style(s.Overflow(s.ScrollX))
	}
	return outer.Children(func() {
		ui.Column().Style(s.Padding(th.em(th.CodeBlockPadding)), s.NoShrink(!st.o.WrapCode)).Children(func() {
			for k, ch := range cs.chunks {
				el := ui.Spans(nativeSpans(ch.spans)).Style(s.NoWrap(!st.o.WrapCode))
				st.note(el.ID(), b.Index, k*chunkLines)
			}
		})
	})
}
