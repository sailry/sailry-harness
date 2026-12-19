//go:build !mygo1

package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// Editable code shows the caret; a diff's background is the opaque
// surface, so MyGo tints its changed lines over it rather than white.
func TestCodeLooks(t *testing.T) {
	uitest.Parallel(t)
	var caret, diff, surface ui.Color
	_ = uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		caret, diff = codeTheme(c, lookEditable).Cursor, codeTheme(c, lookDiff).Background
		surface = theme.Of(c).Background.Alpha(1)
	}, 400, 300, "")
	if caret.A == 0 {
		t.Error("an editable view hides the caret")
	}
	if diff != surface {
		t.Errorf("diff background %+v, surface %+v", diff, surface)
	}
	// Code leaves out trailing line breaks, so no empty last line shows, and
	// its theme draws no caret and no background but in messages' blocks.
	t.Run("TrimsAndHidesCaret", func(t *testing.T) {
		uitest.Parallel(t)
		var th, bg, block ui.Color
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			Code(c, ui.Column(c).FillWidth(), "a\nb\n\n", CodeOptions{})
			th, bg, block = CodeTheme(c, false).Cursor, CodeTheme(c, false).Background, CodeTheme(c, true).Background
		}, 400, 300, "")
		e, ok := tt.Access("Code editor")
		if !ok {
			t.Fatal("no editor")
		}
		if e.Value != "a\nb" {
			t.Errorf("code shows %q", e.Value)
		}
		if th.A != 0 {
			t.Errorf("the caret shows: %+v", th)
		}
		if bg.A != 0 || block.A == 0 {
			t.Errorf("backgrounds: code %+v, message block %+v", bg, block)
		}
	})
	t.Run("CopyIsAnIcon", testCodeCopy)
	// A diff is unified until its window's choice splits it, in place: the
	// same state, so what was expanded and scrolled stays.
	t.Run("DiffSplits", func(t *testing.T) {
		uitest.Parallel(t)
		var split *bool
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			split = DiffSplit(c)
			ui.Column(c).Fill().Children(func() {
				Diff(c, ui.Column(c.Key("diff")).Grow(1).MinHeight(0), "a\nb\n", "a\nc\n", DiffOptions{Split: *split})
			})
		}, 600, 300, "en")
		divided := func() bool {
			for _, e := range tt.AccessAll() {
				if e.Role == ui.RoleSplitter {
					return true
				}
			}
			return false
		}
		if divided() {
			t.Fatal("a diff starts split")
		}
		*split = true
		tt.Frame()
		tt.Frame()
		if !divided() {
			t.Fatal("the window's choice leaves the diff unified")
		}
		*split = false
		tt.Frame()
		tt.Frame()
		if divided() {
			t.Fatal("the window's choice leaves the diff split")
		}
	})
}

// A long line stays inside a wrapping code view, as high as its rows, and
// runs past a plain one.
func TestCodeWrap(t *testing.T) {
	uitest.Parallel(t)
	line := strings.Repeat("wrap me ", 80)
	for _, wrap := range []bool{false, true} {
		var st *editor.State
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			Code(c, ui.Column(c).Width(300), line, CodeOptions{Wrap: wrap, Bind: func(s *editor.State) { st = s }})
		}, 400, 600, "")
		tt.Frame()
		e, ok := tt.Access("Code editor")
		if !ok || st == nil {
			t.Fatal("no editor")
		}
		if st.SoftWrap != wrap {
			t.Errorf("wrap=%v: soft wrap %v", wrap, st.SoftWrap)
		}
		if tall := e.Bounds.H > 2*codeLine*14; tall != wrap {
			t.Errorf("wrap=%v: height %v", wrap, e.Bounds.H)
		}
	}
}

func TestDiffSeparatorUsesAvailableWidth(t *testing.T) {
	uitest.Parallel(t)
	before := strings.Repeat("unchanged\n", 6) + "*.test\n/app-desktop\n/app-desktop.exe\n"
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		Diff(c, ui.Column(c).Fill(), before, before+"plans/\n", DiffOptions{})
	}, 600, 300, "en")
	tt.Frame()
	sep, ok := tt.AccessByRole(ui.RoleGroup, "6 unmodified lines")
	if !ok || sep.Bounds.W != 600 {
		t.Fatalf("short diff reserved scrollbar space: %v, found %t", sep.Bounds, ok)
	}
	tt.SetSize(600, 70)
	tt.Frame()
	tt.Frame()
	sep, ok = tt.AccessByRole(ui.RoleGroup, "6 unmodified lines")
	if !ok || sep.Bounds.W >= 600 {
		t.Fatalf("scrollable diff covered scrollbar: %v, found %t", sep.Bounds, ok)
	}
}
