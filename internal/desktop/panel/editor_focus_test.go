package panel

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Explicit file editing accepts input without a registered management tree.
func TestExplicitEditorTakesFocusWithoutTree(t *testing.T) {
	const source = "import csv\n\n\ndef export_stock_csv(items, path):\n    pass\n"
	data := &viewmodel.Workspace{Files: &viewmodel.FileNode{Name: "project", Children: []*viewmodel.FileNode{{Name: "a.py", Path: "a.py"}}}}
	pr := NewLiveProject("worktree", data, &Actions{})
	pr.SetFile("a.py", source)
	pr.SetFileWritable("a.py", true)
	s := NewSample(data)
	s.Show(Tab{Kind: Files, ID: "a.py"})
	split, share := ui.NewSignal(false), ui.NewSignal(float32(0))
	var c *ui.Context
	tt := ui.NewTesterWith(func() {
		c = ui.Current()
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.Dark)
		kit.BindDiffSplit(c, split)
		BindListShare(c, share)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { View(c, s, pr, kit.KeyText) })
	}, 1000, 772, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "project"); ok {
		t.Fatalf("the explicit editor mounted a tree: %q", tt.Texts())
	}
	editor, ok := tt.AccessNamed("Code editor")
	if !ok {
		t.Fatalf("no editor: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: editor.Bounds.X + 60, Y: editor.Bounds.Y + 8})
	tt.Frame()
	tt.Frame()
	if _, caret := tt.TextCaret(); !tt.Focused("Code editor") || !caret {
		t.Fatalf("a click in the editor: focused %v, caret %v", tt.Focused("Code editor"), caret)
	}
	if !kit.TakeCodeFocus(c) {
		t.Fatal("the shell still claims code editor shortcuts")
	}
	tt.Type("X")
	tt.Frame()
	tt.Frame()
	if draft, dirty := pr.FileDraft("a.py"); !dirty || draft == source {
		t.Fatalf("typing left the draft %q, dirty %v", draft, dirty)
	}
	item := pr.Files.item("a.py")
	native := item.editor
	native.Select(1, 4)
	selection := native.Selection()
	pr.SetFileStatus("a.py", true, false)
	s.Refresh()
	tt.Resize(960, 772)
	tt.Frame()
	if item.editor != native || native.Selection() != selection || !native.Buffer.CanUndo() || !tt.Focused("Code editor") {
		t.Fatal("panel refresh or resize replaced the focused editor, selection or undo history")
	}
	if !pr.Files.item("a.py").documentState().wrap {
		t.Error("long lines do not wrap by default")
	}
	tt.SetLocale("zh-CN")
	tt.Frame()
	if item.editor != native || native.Selection() != selection || !native.Buffer.CanUndo() || !tt.Focused("Code editor") || !tt.HasExactText(i18n.In("zh-CN", "files_saving")) {
		t.Fatalf("translated editor lost selection, focus, undo or saving status: %q", tt.Texts())
	}
	uitest.CheckSignals(t, tt)
	tt.Close()
	if kit.TakeCodeFocus(c) {
		t.Fatal("unmounted editor still owns window shortcuts")
	}
}
