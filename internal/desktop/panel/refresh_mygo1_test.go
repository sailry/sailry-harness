//go:build mygo1

package panel

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestRefreshUpdatesOnlyChangedTabChrome(t *testing.T) {
	s := New(&viewmodel.Workspace{})
	title := "Before"
	body, header := 0, 0
	tab := Tab{Kind: "module:sample", ID: "42"}
	s.OpenModuleTab(tab, ModuleTab{
		TitleFunc:     func() string { return title },
		HeaderActions: func(*ui.Context) { header++; ui.Text("Actions") },
		Render:        func(*ui.Context) { body++; ui.TextInput(ui.NewSignal("")).Label("Draft") },
	})
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Row().Style(style.Height(barHeight)).Children(func() { Strip(c, s, nil, nil) })
			View(c, s, nil, nil)
		})
	}, 760, 480)
	if !tt.HasText(title) {
		t.Fatalf("missing initial tab %q", tt.Texts())
	}
	if err := tt.Focus("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("keep this")
	title = "After"
	s.Refresh()
	s.Refresh()
	tt.Frame()
	if field, ok := tt.AccessNamed("Draft"); !ok || field.Value != "keep this" || !tt.Focused("Draft") || body != 1 || header != 1 || !tt.HasText(title) || tt.HasText("Before") {
		t.Fatalf("refresh: mounts=%d/%d, field=%+v, texts=%q", body, header, field, tt.Texts())
	}
}

func TestRefreshKeepsFileListAndEditor(t *testing.T) {
	pr := editorFixture("first.txt", "first")
	pr.SetFile("second.txt", "second")
	s := New(pr.Data)
	trees := 0
	s.SetResources([]Resource{{Kind: Files, Render: func(c *ui.Context, s *State, tab Tab) {
		RenderFilePanelResource(c, s, tab, func(*Project, *ui.Context, bool, func(string)) {
			trees++
			ui.Box().Style(style.Grow(1)).Role(ui.RoleList).Label("Files")
		})
	}}})
	s.Show(Tab{Kind: Files, ID: "first.txt"})
	share := ui.NewSignal(float32(.4))
	tt := ui.NewTester(func() { c := ui.Current(); BindListShare(c, share); View(c, s, pr, nil) }, 500, 700)
	first := pr.Files.item("first.txt").editor
	if first == nil {
		t.Fatal("missing initial editor")
	}
	share.Set(.5)
	s.Refresh()
	tt.Frame()
	if files, ok := tt.AccessByRole(ui.RoleList, "Files"); !ok || files.Bounds.H != 350 || pr.Files.item("first.txt").editor != first {
		t.Fatalf("share update: %+v", files)
	}
	s.Show(Tab{Kind: Files, ID: "second.txt"})
	tt.Frame()
	if second := pr.Files.item("second.txt").editor; trees != 1 || second == nil || second == first || second.Buffer.String() != "second" {
		t.Fatalf("file switch: trees=%d editor=%p", trees, second)
	}
}

func TestRefreshCheckpointContentWithSameCount(t *testing.T) {
	s := New(&viewmodel.Workspace{Checkpoints: []viewmodel.Checkpoint{{ID: "turn", Turn: "Before"}}})
	s.Show(Tab{Kind: History})
	tt := ui.NewTester(func() { View(ui.Current(), s, nil, nil) }, 560, 500)
	if !tt.HasText("Before") {
		t.Fatal("missing checkpoint")
	}
	s.Data.Checkpoints[0].Turn = "After"
	s.Refresh()
	tt.Frame()
	if tt.HasText("Before") || !tt.HasText("After") {
		t.Fatalf("stale checkpoint: %q", tt.Texts())
	}
}
