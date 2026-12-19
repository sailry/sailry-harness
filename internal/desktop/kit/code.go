package kit

import (
	"runtime"
	"sync"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Code and diffs are MyGo's editor: editor.View for code and text
// (read-only but in file tabs), editor.DiffView for changes. Their look comes only from the
// editor's Theme, editor.DefaultTheme with the app theme's slots.

// codeLine is Kit's code line height, a multiple of the size: 1.6
// (content diff view).
const codeLine = 1.6

type codeThemeKey struct {
	p    weak.Pointer[theme.Palette]
	look codeLook
}

var codeThemes sync.Map // codeThemeKey -> *editor.Theme

// codeLook is which view a code theme is for.
type codeLook int

const (
	lookPlain    codeLook = iota // read-only code on the surface
	lookTint                     // read-only code in messages
	lookEditable                 // editable code: the caret shows
	lookDiff                     // diffs: an opaque surface to tint over
)

// CodeTheme is the editor's theme for the app theme: DefaultTheme with
// the text, gutter, selection and change colors from the palette, on no
// background. tint gives the background of code blocks in messages, the
// foreground at 3.5% over the background.
func CodeTheme(c *ui.Context, tint bool) *editor.Theme {
	if tint {
		return codeTheme(c, lookTint)
	}
	return codeTheme(c, lookPlain)
}

func codeTheme(c *ui.Context, look codeLook) *editor.Theme {
	return codeThemeForPalette(theme.Of(c), look, func() *editor.Theme {
		return editor.DefaultTheme(c.Theme())
	})
}

func codeThemeForPalette(p *theme.Palette, look codeLook, defaultTheme func() *editor.Theme) *editor.Theme {
	key := codeThemeKey{weak.Make(p), look}
	if t, ok := codeThemes.Load(key); ok {
		runtime.KeepAlive(p)
		return t.(*editor.Theme)
	}
	t := defaultTheme()
	// Transparent: file tabs and sources show the surface they sit on,
	// with no block ending at the last line, and no current-line band
	// (as the reference's views).
	t.Background = p.Background.Alpha(0)
	t.ActiveLine = p.Background.Alpha(0)
	switch look {
	case lookTint:
		t.Background = p.Background.Mix(p.Foreground, 0.035)
	case lookDiff:
		// MyGo mixes a diff's change tints into its background, and into
		// white when that is transparent: the opaque surface the diff
		// sits on keeps them dark-tinted in dark mode and still reads as
		// no background.
		t.Background = p.Background.Alpha(1)
	}
	t.Text = p.Foreground
	t.LineNumber = p.MutedForeground.Alpha(0.6)
	t.ActiveLineNumber = p.MutedForeground
	t.Selection = p.Selection
	t.InactiveSelection = p.Selection.Alpha(0.55)
	// Read-only views hide the caret, as MyGo's editor has no option to
	// draw none (it keeps the keyboard's selection and Copy): the color
	// is the only switch. Editable views show it.
	t.Cursor = p.Caret.Alpha(0)
	if look == lookEditable {
		t.Cursor = p.Caret
	}
	t.Added, t.Deleted = p.Success, p.Danger
	actual, loaded := codeThemes.LoadOrStore(key, t)
	if !loaded && p != nil {
		runtime.AddCleanup(p, func(k codeThemeKey) { codeThemes.Delete(k) }, key)
	}
	runtime.KeepAlive(p)
	return actual.(*editor.Theme)
}

// CodeOptions are how Code shows its text.
type CodeOptions struct {
	// Changed receives edited display text on the UI thread.
	Changed func(string)
	// Bind exposes the existing native editor state to its owning controls.
	Bind func(*editor.State)
	// Language highlights the text; nil leaves it plain.
	Language *editor.Language
	// Numbers shows line numbers, as file tabs do.
	Numbers bool
	// Tint is the background of code in messages.
	Tint bool
	// Editable lets the text be edited, with the caret showing, as file
	// tabs; the edits stay in the view.
	Editable bool
	// Wrap breaks long lines at the view's width instead of past it, from
	// the view's first frame: a file tab's own wrap toggle keeps its choice.
	Wrap bool
	// Fill makes the view as high as box and scroll its own lines, so the
	// editor's find bar stays at its top: a file's preview.
	Fill bool
}

// DiffOptions are how Diff shows a change.
type DiffOptions struct {
	// Language highlights both sides.
	Language *editor.Language
	// Fit makes the viewer as high as its lines, inside a list or
	// scroll, rather than scrolling them itself.
	Fit bool
	// NoNumbers leaves the gutter without numbers, as transcript
	// previews.
	NoNumbers bool
	// Split shows the old text on the left and the new on the right, their
	// lines aligned, in place of the unified text; the panel's diffs pass
	// the window's choice (DiffSplit) where they have the width for it.
	Split bool
	// SplitWhen follows a reactive layout choice in a retained view.
	SplitWhen func() bool
	// Actions builds the actions of the change under the pointer, around
	// editor.DefaultHunkActions; nil shows none. Changed is called after
	// Revert or Keep changed a text.
	Actions func(c *ui.Context, bar ui.Element, a *editor.DiffHunkActions)
	Changed func()
	// HunkChanged observes the native controls; Revert waits for authoritative data.
	HunkChanged func(index int, keep bool)
}
