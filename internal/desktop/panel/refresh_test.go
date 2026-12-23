package panel

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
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
		i18n.Bind(c, i18n.New())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Row().Style(style.Height(barHeight)).Children(func() { Strip(c, s, nil, nil) })
			View(c, s, nil, nil)
		})
	}, 760, 480)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	if !tt.HasText(title) {
		t.Fatalf("missing initial tab %q", tt.Texts())
	}
	if err := tt.Focus("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("keep this")
	tt.SetLocale("zh-CN")
	tt.Frame()
	tabRect, _ := tt.Find(title)
	tt.MoveTo(tabRect.Center())
	tt.Frame()
	if _, ok := tt.Find(i18n.In("zh-CN", "close")); !ok {
		t.Errorf("missing close, texts: %v", tt.Texts())
	}
	title = "After"
	s.Refresh()
	s.Refresh()
	tt.Frame()
	if field, ok := tt.AccessNamed("Draft"); !ok || field.Value != "keep this" || !tt.Focused("Draft") || body != 1 || header != 1 || !tt.HasText(title) || tt.HasText("Before") {
		t.Fatalf("refresh: mounts=%d/%d, field=%+v, texts=%q", body, header, field, tt.Texts())
	}
}

func TestStripSkipsEquivalentModuleRegistrations(t *testing.T) {
	s := New(&viewmodel.Workspace{})
	tab := Tab{Kind: "module:sample", ID: "42"}
	module := ModuleTab{Title: "Sample"}
	s.OpenModuleTab(tab, module)
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Height(barHeight)).Children(func() { Strip(ui.Current(), s, nil, nil) })
	}, 760, barHeight)
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText(module.Title) {
		t.Fatalf("missing module tab: %q", tt.Texts())
	}
	before := len(tt.Remakes())
	for range 12 {
		if !s.UpdateModuleTab(tab, module) {
			t.Fatal("module tab was not registered")
		}
		tt.Frame()
		s.OpenModuleTab(tab, module)
		tt.Frame()
	}
	if got := tt.Remakes(); len(got) > before {
		t.Fatalf("equivalent registrations rebuilt the strip: %+v", got[before:])
	}
}

func TestModuleHeaderActionsFollowActiveRegistration(t *testing.T) {
	s := New(&viewmodel.Workspace{})
	first := Tab{Kind: "module:sample", ID: "42", Owner: "first"}
	second := Tab{Kind: first.Kind, ID: first.ID, Owner: "second"}
	mode := ui.NewSignal[theme.Mode](theme.Light)
	var palette *theme.Palette
	var clicked string
	module := func(owner string) ModuleTab {
		return ModuleTab{Title: "Sample", HeaderActions: func(c *ui.Context) {
			palette = theme.Of(c)
			ui.ButtonBase().Label("Run").Style(style.Size(48, 28), style.Background(palette.Secondary)).Children(func() {
				ui.Text("Run")
			}).OnClick(func() { clicked = owner })
		}}
	}
	s.OpenModuleTab(first, module("original"))
	s.OpenModuleTab(second, module("other"))
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Effect(func() { theme.Apply(c, "", mode.Get()) })
		ui.Row().Style(style.Height(barHeight)).Children(func() { Strip(c, s, nil, nil) })
	}, 760, barHeight)
	t.Cleanup(tt.Close)
	check := func(want string) {
		t.Helper()
		tt.Frame()
		clicked = ""
		if err := tt.Click("Run"); err != nil || clicked != want {
			t.Fatalf("action = %q, want %q: %v", clicked, want, err)
		}
	}
	check("other")
	light := palette
	mode.Set(theme.Dark)
	tt.Frame()
	if palette == light {
		t.Fatal("active action did not follow the theme change")
	}
	s.Show(first)
	check("original")
	if !s.UpdateModuleTab(first, module("replacement")) {
		t.Fatal("could not replace active actions")
	}
	check("replacement")
	s.UpdateModuleTab(first, ModuleTab{Title: "Sample"})
	tt.Frame()
	if tt.HasText("Run") {
		t.Fatal("removed action is still visible")
	}
	s.Show(second)
	check("other")
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked header reads: %v", got)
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
	share := ui.NewSignal(float32(0))
	tt := ui.NewTester(func() { c := ui.Current(); BindListShare(c, share); View(c, s, pr, nil) }, 500, 700)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	if files, ok := tt.AccessByRole(ui.RoleList, "Files"); !ok || files.Bounds.H != 700*ListShare {
		t.Fatalf("default list share: %+v", files)
	}
	first := pr.Files.item("first.txt").editor
	if first == nil {
		t.Fatal("missing initial editor")
	}
	tt.SetDark(true)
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

func TestLauncherPressUsesCurrentResourceAfterRefresh(t *testing.T) {
	state := New(&viewmodel.Workspace{})
	var opened string
	var second bool
	update := func(name string) {
		state.SetResources([]Resource{
			{Kind: "example", Label: "files", Icon: icons.File, Key: ui.KeyF, Open: func(*State) { opened = name }},
			{Kind: "other", Label: "search", Icon: icons.Search, Available: func(*State) bool { return second }},
		})
	}
	update("old")
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { View(c, state, nil, func(ui.Modifiers, ui.Key) string { return "F" }) })
	}, 700, 500, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	label := i18n.In("en", "files")
	item, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok || !tt.HasText("F") {
		t.Fatal(tt.Texts())
	}
	point := item.Bounds.Center()
	tt.Press(point, 0)
	tt.Frame()
	update("new")
	for range 4 {
		state.Refresh()
		tt.Frame()
	}
	tt.Release(point)
	tt.Frame()
	if opened != "new" {
		t.Fatalf("lost press or invoked stale opener: %q", opened)
	}
	second = true
	state.Refresh()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "search")) {
		t.Fatal(tt.Texts())
	}
}
