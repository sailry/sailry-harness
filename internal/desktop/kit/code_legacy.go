//go:build !mygo1

package kit

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// codeFont is Kit's mono text at the standard row size.
var codeFont = ui.Font{Family: "monospace", Size: RowFont}

// codeView keeps an editor of a block of code and the text it shows.
type codeView struct {
	st   *editor.State
	text string
	// version is the buffer's version Changed last heard of.
	version uint64
}

// Code is an editor of text, read-only unless Editable, as high as its
// lines, inside box:
// it highlights by Language and keeps its editor while box stays.
// Trailing line breaks are left out, so no empty last line shows.
func Code(c *ui.Context, box ui.Element, text string, o CodeOptions) ui.Element {
	if o.Changed == nil {
		text = strings.TrimRight(text, "\r\n")
	}
	v := ui.Local(box, codeView{}, func() codeView {
		st := &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: !o.Editable, FitContent: !o.Fill, NoScrollbars: !o.Fill, SoftWrap: o.Wrap,
			NoActiveLine: true, NoFolding: true, NoIndentGuides: true, Font: codeFont, LineHeight: codeLine}
		st.Buffer.SetLanguage(o.Language)
		if !o.Numbers {
			st.LineNumbers = editor.LineNumbersOff
		}
		return codeView{st: st, text: text, version: st.Buffer.Version()}
	})
	if v.text != text {
		v.text = text
		if v.st.Buffer.String() != text {
			v.st.Buffer.Set(text)
		}
		v.version = v.st.Buffer.Version()
	}
	look := lookPlain
	switch {
	case o.Editable:
		look = lookEditable
	case o.Tint:
		look = lookTint
	}
	v.st.Theme = codeTheme(c, look)
	if o.Bind != nil {
		o.Bind(v.st)
	}
	var native ui.Element
	box.Children(func() {
		native = editor.View(c, v.st).FillWidth()
		if native.FocusWithin() {
			*ui.Local(c.Root(), codeFocusKey{}, func() bool { return false }) = true
		}
		if o.Fill {
			native.Grow(1).MinHeight(0)
		}
	})
	// An edit reaches the buffer with its input event, between frames as
	// well as inside the view: Changed hears of every version once.
	if now := v.st.Buffer.Version(); now != v.version {
		v.version = now
		if edited := v.st.Buffer.String(); o.Changed != nil && edited != v.text {
			v.text = edited
			o.Changed(edited)
		}
	}
	return native
}

// CodeBlock uses the shared Markdown card with the desktop copy action.
func CodeBlock(c *ui.Context, b *markdown.CodeBlockView) {
	b.Card(c, func(c *ui.Context) ui.Element {
		btn := ui.ButtonBase(c).Disabled(b.Open)
		IconLook(c, btn, icons.Copy, i18n.T(c, "content_copy"), "", markdown.CodeCopySize, false)
		return btn.TextColor(theme.Of(c).MutedForeground).OnClick(func() {
			c.WriteClipboard(b.Code())
			Copied(c)
		})
	})
}

// diffView keeps a diff viewer and the texts it compares.
type diffView struct {
	d        *editor.DiffState
	old, new string
}

// Diff is MyGo's diff viewer of old and new inside box, unified as
// content diff view or side by side (Split), read-only, keeping its state
// while box stays: the layout changes in place, with the scroll, the lines
// expanded and the hunk actions of the same state.
func Diff(c *ui.Context, box ui.Element, old, new string, o DiffOptions) {
	v := ui.Local(box, diffView{}, func() diffView {
		d := &editor.DiffState{Old: editor.NewBuffer(old), New: editor.NewBuffer(new), Layout: editor.DiffUnified,
			Indicators: editor.DiffClassic, FitContent: o.Fit, NoScrollbars: o.Fit, NoLineNumbers: o.NoNumbers,
			Font: codeFont, LineHeight: codeLine}
		d.RenderSeparator = func(c *ui.Context, sep ui.Element, s *editor.DiffSeparator) {
			// The editor reserves its scrollbar track even when all lines fit.
			// Keep the track reachable only where there is a thumb to drag.
			if d.LineTop(editor.DiffNew, d.New.LineCount()) <= d.ViewportHeight() {
				sep.Right(0)
			}
			editor.DefaultSeparator(c, sep, s)
		}
		d.Old.SetLanguage(o.Language)
		d.New.SetLanguage(o.Language)
		return diffView{d: d, old: old, new: new}
	})
	if v.old != old || v.new != new {
		v.old, v.new = old, new
		v.d.Old.Set(old)
		v.d.New.Set(new)
	}
	v.d.Theme = codeTheme(c, lookDiff)
	v.d.Layout = editor.DiffUnified
	if o.SplitWhen != nil {
		o.Split = o.SplitWhen()
	}
	if o.Split {
		v.d.Layout = editor.DiffSplit
	}
	v.d.HunkActions = o.Actions != nil
	v.d.RenderHunkActions = nil
	if o.Actions != nil {
		v.d.RenderHunkActions = func(c *ui.Context, bar ui.Element, a *editor.DiffHunkActions) {
			beforeOld, beforeNew := v.d.Old.Version(), v.d.New.Version()
			o.Actions(c, bar, a)
			changedOld, changedNew := v.d.Old.Version() != beforeOld, v.d.New.Version() != beforeNew
			if o.HunkChanged != nil && (changedOld || changedNew) {
				if changedNew {
					v.d.New.Set(new)
				}
				o.HunkChanged(a.Index, changedOld)
			}
			if o.Changed != nil && (changedOld || changedNew) {
				o.Changed()
			}
		}
	}
	box.Children(func() {
		e := editor.DiffView(c, v.d)
		if o.Fit {
			e.FillWidth()
		} else {
			e.Grow(1).MinHeight(0)
		}
	})
}

// diffSplit is a window's choice between a unified diff and a side-by-side
// one: its owner's (BindDiffSplit) or, in a window without one, its own.
type diffSplit struct {
	bound *bool
	own   bool
}

type codeFocusKey struct{}

// TakeCodeFocus reports whether a code editor owned the focus in the last
// frame. The window leaves its local editing shortcuts to the editor.
func TakeCodeFocus(c *ui.Context) bool {
	focused := ui.Local(c.Root(), codeFocusKey{}, func() bool { return false })
	was := *focused
	*focused = false
	return was
}

type diffSplitKey struct{}

// BindDiffSplit makes split the window's diff layout, which its owner
// keeps across launches; it runs before the window's diffs are built.
func BindDiffSplit(c *ui.Context, split *bool) {
	ui.Local(c.Root(), diffSplitKey{}, func() diffSplit { return diffSplit{} }).bound = split
}

// DiffSplit is the window's diff layout: true shows the old and the new
// text side by side. Every diff of the panel follows it, and the button at
// the end of a diff's footer writes it.
func DiffSplit(c *ui.Context) *bool {
	v := ui.Local(c.Root(), diffSplitKey{}, func() diffSplit { return diffSplit{} })
	if v.bound != nil {
		return v.bound
	}
	return &v.own
}
