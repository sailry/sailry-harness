package kit

import (
	"reflect"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var codeFont = editor.Font{Family: "monospace", Size: RowFont}

// textSource returns the reader and whether it needs a binding, as in ui.Text.
func textSource[V ui.StringValue](v V) (func() string, bool) {
	switch x := any(v).(type) {
	case func() string:
		return x, true
	case interface{ Get() string }:
		return x.Get, true
	}
	text := reflect.ValueOf(v).String()
	return func() string { return text }, false
}

// Code mounts one native editor. A new source updates the existing buffer;
// echoes of user edits do not reset the selection or undo history.
func Code[V ui.StringValue](c *ui.Context, box ui.Element, text V, o CodeOptions) ui.Element {
	read, reactive := textSource(text)
	value := func() string {
		t := read()
		if o.Changed == nil {
			t = strings.TrimRight(t, "\r\n")
		}
		return t
	}
	shown := ui.Untrack(value)
	st := &editor.State{Buffer: editor.NewBuffer(shown), ReadOnly: !o.Editable, FitContent: !o.Fill, NoScrollbars: !o.Fill, SoftWrap: o.Wrap,
		NoActiveLine: true, NoFolding: true, NoIndentGuides: true, Font: codeFont, LineHeight: codeLine}
	st.Buffer.SetLanguage(o.Language)
	if !o.Numbers {
		st.LineNumbers = editor.LineNumbersOff
	}
	look := lookPlain
	switch {
	case o.Editable:
		look = lookEditable
	case o.Tint:
		look = lookTint
	}
	ui.Watch(func() *editor.Theme { return codeTheme(c, look) }, func(t, prev *editor.Theme) {
		st.Theme = t
		if prev != nil {
			st.Refresh()
		}
	})
	if o.Bind != nil {
		o.Bind(st)
	}
	var native ui.Element
	box.Children(func() {
		native = editor.View(st).Style(s.Width(s.Fill))
		if o.Fill {
			native.Style(s.Grow(1), s.MinHeight(0))
		}
	})
	BindCodeFocus(c, native)
	if reactive {
		ui.Watch(value, func(next, _ string) {
			if next != shown {
				shown = next
				st.Buffer.Set(next)
			}
		})
	}
	if o.Changed != nil {
		ui.Watch(st.Version, func(_, _ uint64) {
			if edited := st.Buffer.String(); edited != shown {
				shown = edited
				o.Changed(edited)
			}
		})
	}
	return native
}

// The focus binding belongs to the editor, including its find bar.
var codeFocus = make(map[*ui.Context]ui.Element)

// BindCodeFocus keeps shell keyboard shortcuts out of an editor that owns
// its native buffer, including while its find bar has keyboard focus.
func BindCodeFocus(c *ui.Context, native ui.Element) {
	clear := func() {
		if codeFocus[c] == native {
			delete(codeFocus, c)
		}
	}
	ui.Watch(native.FocusWithin, func(focused, _ bool) {
		if focused {
			codeFocus[c] = native
		} else {
			clear()
		}
	})
	ui.OnCleanup(clear)
}

func TakeCodeFocus(c *ui.Context) bool { return codeFocus[c].Valid() }

// CodeBlock leaves syntax, selection, scrolling and hover to the Markdown card.
func CodeBlock(c *ui.Context, b *markdown.CodeBlockView) {
	b.Card(c, func(c *ui.Context) ui.Element {
		p := theme.Of(c)
		label := i18n.T(c, "content_copy")
		return ui.ButtonBase().Disabled(b.Open).Label(label).Tooltip(label).Style(
			s.Size(markdown.CodeCopySize), s.Align(s.Center), s.Justify(s.Center), s.Radius(p.Radius),
			s.TextColor(p.MutedForeground), s.Cursor(s.CursorPointer), s.Disabled(s.Cursor(s.CursorDefault)),
			s.Hover(s.Background(p.Hover)), s.Pressed(s.Background(p.Active)),
		).Children(func() { ui.Icon(icons.Copy).Style(s.Size(RowFont)) }).OnClick(func() {
			c.WriteClipboard(b.Code())
			Copied(c)
		})
	})
}

// Diff keeps the buffers, expanded lines and scroll in the same DiffState
// when the window switches between unified and split layouts.
func Diff[A, B ui.StringValue](c *ui.Context, box ui.Element, old A, new B, o DiffOptions) {
	before, watchOld := textSource(old)
	after, watchNew := textSource(new)
	d := &editor.DiffState{Old: editor.NewBuffer(ui.Untrack(before)), New: editor.NewBuffer(ui.Untrack(after)),
		Indicators: editor.DiffClassic, FitContent: o.Fit, NoScrollbars: o.Fit, NoLineNumbers: o.NoNumbers,
		Font: codeFont, LineHeight: codeLine, HunkActions: o.Actions != nil}
	d.Old.SetLanguage(o.Language)
	d.New.SetLanguage(o.Language)
	ui.Watch(func() *editor.Theme { return codeTheme(c, lookDiff) }, func(t, prev *editor.Theme) {
		d.Theme = t
		if prev != nil {
			d.Refresh()
		}
	})
	type versions struct{ old, new uint64 }
	current := func() versions { return versions{d.Old.Version(), d.New.Version()} }
	seen := current()
	if watchOld || watchNew {
		type sources struct{ old, new string }
		ui.Watch(func() sources { return sources{before(), after()} }, func(next, prev sources) {
			if next == prev || next.old == d.Old.String() && next.new == d.New.String() {
				return
			}
			d.Old.Set(next.old)
			d.New.Set(next.new)
			seen = current()
			d.Refresh()
		})
	}
	if o.Actions != nil {
		// Native actions run on activation, not while the bar is built. The
		// viewer exposes one active hunk and notifies Stats bindings on edits.
		index := -1
		d.RenderHunkActions = func(bar ui.Element, a *editor.DiffHunkActions) {
			index = a.Index
			o.Actions(c, bar, a)
		}
		ui.Watch(func() versions { d.Stats(); return current() }, func(now, _ versions) {
			if now == seen || index < 0 {
				return
			}
			keep := now.old != seen.old
			seen = now
			if o.HunkChanged != nil {
				if !keep {
					d.New.Set(after())
					seen = current()
				}
				o.HunkChanged(index, keep)
			}
			if o.Changed != nil {
				o.Changed()
			}
		})
	}
	box.Children(func() {
		ui.Dynamic(func() {
			split := o.Split
			if o.SplitWhen != nil {
				split = o.SplitWhen()
			}
			d.Layout = editor.DiffUnified
			if split {
				d.Layout = editor.DiffSplit
			}
			view := editor.DiffView(d)
			if o.Fit {
				view.Style(s.Width(s.Fill))
			} else {
				view.Style(s.Grow(1), s.MinHeight(0))
				// The native placer subtracts a scrollbar track even for short
				// diffs. Reclaim it only if neither axis needs a scrollbar.
				bounds := view.Size()
				ui.Watch(func() bool {
					bounds.Get()
					d.Expanded()
					return d.ViewportHeight() > 0 && d.LineTop(editor.DiffNew, d.New.LineCount()) <= d.ViewportHeight() &&
						d.MaxScrollX(editor.DiffNew) == 0 && d.MaxScrollX(editor.DiffOld) == 0
				}, func(fits, _ bool) {
					if d.NoScrollbars != fits {
						d.NoScrollbars = fits
						d.Refresh()
					}
				})
			}
		})
	})
}

var splitChoices = make(map[*ui.Context]*ui.Signal[bool])

// BindDiffSplit installs the window owner's persisted choice before its views.
func BindDiffSplit(c *ui.Context, split *ui.Signal[bool]) {
	splitChoices[c] = split
	ui.OnCleanup(func() {
		if splitChoices[c] == split {
			delete(splitChoices, c)
		}
	})
}

// DiffSplit returns the window's shared native layout signal.
func DiffSplit(c *ui.Context) *ui.Signal[bool] {
	if split := splitChoices[c]; split != nil {
		return split
	}
	split := ui.NewSignal(false)
	BindDiffSplit(c, split)
	return split
}
