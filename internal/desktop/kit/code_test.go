package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// Editable code shows the caret; a diff's background is the opaque
// surface, so MyGo tints its changed lines over it rather than white.
func TestCodeLooks(t *testing.T) {
	uitest.Parallel(t)
	var caret, diff, surface style.Color
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Dynamic(func() {
			caret, diff = codeTheme(c, lookEditable).Cursor, codeTheme(c, lookDiff).Background
			surface = theme.Of(c).Background.Alpha(1)
		})
	}, 400, 300, "")
	t.Cleanup(tt.Close)
	tt.Frame()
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
		var th, bg, block style.Color
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			Code(c, ui.Column().Style(style.Width(style.Fill)), "a\nb\n\n", CodeOptions{})
			ui.Effect(func() {
				th, bg, block = CodeTheme(c, false).Cursor, CodeTheme(c, false).Background, CodeTheme(c, true).Background
			})
		}, 400, 300, "")
		t.Cleanup(tt.Close)
		tt.Frame()
		e, ok := tt.AccessByRole(ui.RoleTextField, "Code editor")
		if !ok {
			t.Fatal("no editor")
		}
		if e.Value != "a\nb" {
			t.Errorf("code shows %q", e.Value)
		}
		uitest.CheckSignals(t, tt)
		if th.A != 0 {
			t.Errorf("the caret shows: %+v", th)
		}
		if bg.A != 0 || block.A == 0 {
			t.Errorf("backgrounds: code %+v, message block %+v", bg, block)
		}
	})
	t.Run("CopyIsAnIcon", testNativeCodeCopy)
	// A diff is unified until its window's choice splits it, in place: the
	// same state, so what was expanded and scrolled stays.
	t.Run("DiffSplits", func(t *testing.T) {
		uitest.Parallel(t)
		var split *ui.Signal[bool]
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			split = DiffSplit(c)
			ui.Column().Style(style.Size(style.Fill)).Children(func() {
				Diff(c, ui.Column().Key("diff").Style(style.Grow(1), style.MinHeight(0)), "a\nb\n", "a\nc\n", DiffOptions{SplitWhen: split.Get})
			})
		}, 600, 300, "en")
		t.Cleanup(tt.Close)
		tt.Frame()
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
		split.Set(true)
		tt.Frame()
		tt.Frame()
		if !divided() {
			t.Fatal("the window's choice leaves the diff unified")
		}
		split.Set(false)
		tt.Frame()
		tt.Frame()
		if divided() {
			t.Fatal("the window's choice leaves the diff split")
		}
		uitest.CheckSignals(t, tt)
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
			Code(c, ui.Column().Style(style.Width(300)), line, CodeOptions{Wrap: wrap, Bind: func(s *editor.State) { st = s }})
		}, 400, 600, "")
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Frame()
		e, ok := tt.AccessByRole(ui.RoleTextField, "Code editor")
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
		Diff(c, ui.Column().Style(style.Size(style.Fill)), before, before+"plans/\n", DiffOptions{})
	}, 600, 300, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	sep, ok := tt.AccessByRole(ui.RoleGroup, "6 unmodified lines")
	if !ok || sep.Bounds.W != 600 {
		t.Fatalf("short diff reserved scrollbar space: %v, found %t", sep.Bounds, ok)
	}
	tt.Resize(600, 70)
	tt.Frame()
	tt.Frame()
	sep, ok = tt.AccessByRole(ui.RoleGroup, "6 unmodified lines")
	if !ok || sep.Bounds.W >= 600 {
		t.Fatalf("scrollable diff covered scrollbar: %v, found %t", sep.Bounds, ok)
	}
}

func TestCodeRetainsBufferAndReportsOnlyEdits(t *testing.T) {
	uitest.Parallel(t)
	source := ui.NewSignal("initial\n")
	visible := ui.NewSignal(true)
	var ctx *ui.Context
	var state *editor.State
	var changes []string
	tt := uitest.Fast(func(c *ui.Context) {
		ctx = c
		theme.Apply(c, "", theme.Light)
		ui.Show(visible.Get, func() {
			Code(c, ui.Column().Style(style.Size(style.Fill)), source, CodeOptions{
				Fill: true, Editable: true, Bind: func(st *editor.State) { state = st },
				Changed: func(s string) { changes = append(changes, s); source.Set(s) },
			})
		})
	}, 400, 300, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	buffer := state.Buffer
	if buffer.String() != "initial\n" {
		t.Fatal("editable source lost its final newline")
	}
	if err := tt.Click("Code editor"); err != nil {
		t.Fatal(err)
	}
	tt.Type("x")
	tt.Frame()
	if !TakeCodeFocus(ctx) || len(changes) != 1 || changes[0] != buffer.String() {
		t.Fatalf("focus or edit notification lost: %v, %q", TakeCodeFocus(ctx), changes)
	}
	source.Set("reloaded\n")
	tt.Frame()
	if state.Buffer != buffer || buffer.String() != source.Get() || len(changes) != 1 {
		t.Fatalf("reload reset editor or echoed change: %q, %q", buffer.String(), changes)
	}
	visible.Set(false)
	tt.Frame()
	if TakeCodeFocus(ctx) {
		t.Fatal("unmounted editor retained focus")
	}
}

func TestDiffNativeHunkActions(t *testing.T) {
	uitest.Parallel(t)
	for _, keep := range []bool{true, false} {
		newText := ui.NewSignal("after\n")
		var active *editor.DiffHunkActions
		changes := 0
		var reports []bool
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			Diff(c, ui.Column().Style(style.Size(style.Fill)), "before\n", newText, DiffOptions{
				Actions: func(_ *ui.Context, bar ui.Element, a *editor.DiffHunkActions) {
					active = a
					editor.DefaultHunkActions(bar, a)
				},
				Changed: func() { changes++ }, HunkChanged: func(index int, kept bool) {
					if index != 0 {
						t.Errorf("wrong hunk %d", index)
					}
					reports = append(reports, kept)
				},
			})
		}, 500, 240, "en")
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.MoveTo(ui.Point{X: 120, Y: 15})
		tt.Frame()
		if active == nil {
			t.Fatal("no native hunk actions")
		}
		if keep {
			active.Keep()
		} else {
			active.Revert()
		}
		tt.Frame()
		tt.Frame()
		if changes != 1 || len(reports) != 1 || reports[0] != keep {
			t.Fatalf("keep=%t: changes=%d reports=%v", keep, changes, reports)
		}
		newText.Set("authoritative\n")
		tt.Frame()
		if changes != 1 || len(reports) != 1 {
			t.Fatalf("upstream text reported an action: %d / %v", changes, reports)
		}
	}
}

func testNativeCodeCopy(t *testing.T) {
	uitest.Parallel(t)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Padding(20)).Children(func() {
			Markdown(c, "```go\nfmt.Println(1)\n```", MarkdownProps{})
		})
		ToastHost(c)
	}, 400, 300, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	name, copied := i18n.In("en", "content_copy"), i18n.In("en", "content_copied")
	b, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button named %q", name)
	}
	if b.Bounds.W != 24 || b.Bounds.H != 24 {
		t.Errorf("Copy is %vx%v, want the 24 DIP icon button", b.Bounds.W, b.Bounds.H)
	}
	// The name is the button's alone: no text beside the icon repeats it.
	named := 0
	for _, s := range tt.Texts() {
		if s == name {
			named++
		}
	}
	if named != 1 || tt.HasText(copied) {
		t.Errorf("Copy shows a text: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
	tt.Frame()
	if got := tt.Clipboard(); got != "fmt.Println(1)\n" {
		t.Errorf("Copy wrote %q", got)
	}
	if !tt.HasText(copied) {
		t.Errorf("no toast: %q", tt.Texts())
	}
}
