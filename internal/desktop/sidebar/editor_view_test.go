package sidebar

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func renderEditorDialog(t *testing.T, s *State) *ui.Tester {
	t.Helper()
	tester := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Width(st.Fill), st.Height(st.Fill)).Children(func() {
			Dialogs(c, s)
		})
	}, 720, 640)
	tester.SetLocale("en")
	tester.Frame()
	return tester
}

func TestProjectAppearanceSurvivesThemeChanges(t *testing.T) {
	s := New(preview.Load(), preview.Big)
	s.OpenEditor(nil)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.System)
		Dialogs(c, s)
	}, 800, 760)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Advance(time.Second)
	for _, key := range []string{"project_appearance", "project_color_blue", "project_icon_terminal"} {
		if err := tt.Click(i18n.In("en", key)); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		tt.Advance(time.Second)
		if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "project_icon_terminal")); !ok {
			t.Fatal("theme change dismissed the appearance picker")
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if draft := s.Draft(); !draft.Open || draft.Icon != "terminal" || draft.Color != "blue" {
		t.Fatal("Escape should dismiss only the picker and retain the draft")
	}
}

func TestProjectEditorDirectoryCard(t *testing.T) {
	s := New(preview.Load(), preview.Big)
	s.OpenEditor(nil)
	tt := renderEditorDialog(t, s)
	en := func(key string) string { return i18n.In("en", key) }
	card, ok := tt.AccessByRole(ui.RoleButton, en("directory_title"))
	if !ok || card.Bounds.W < 400 || card.Bounds.H < 60 || !tt.HasText(en("project_path_drop")) {
		t.Fatalf("missing directory card: %+v, %q", card, tt.Texts())
	}
	x, y := card.Bounds.X+8, card.Bounds.Y+8
	if !tt.DragFiles(ui.Point{X: x, Y: y}) {
		t.Fatal("the edge of the card did not accept a drag")
	}
	tt.Frame()
	if !tt.HasText(en("project_path_release")) || s.Draft().Path != "" {
		t.Fatal("drag preview should prompt without selecting a directory")
	}
	drop := func(paths ...string) {
		t.Helper()
		if !tt.DropFiles(ui.Point{X: x, Y: y}, paths...) {
			t.Fatalf("card missed drop: %q", paths)
		}
		tt.Frame()
		tt.Frame()
	}
	root := t.TempDir()
	folder := filepath.Join(root, "new project")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	drop(root)
	drop(folder)
	if d := s.Draft(); d.Path != folder || d.Name != "new project" || !tt.HasText(folder) || !tt.HasText(en("project_path_change")) {
		t.Fatalf("selection did not follow the replacement: %+v, %q", d, tt.Texts())
	}
	s.editor.Name = "Custom"
	for _, paths := range [][]string{{file}, {root, folder}, {filepath.Join(root, "missing")}, {"."}} {
		drop(paths...)
		if d := s.Draft(); d.Path != folder || d.Name != "Custom" {
			t.Fatalf("invalid drop %q changed draft: %+v", paths, d)
		}
	}
	drop(root)
	if d := s.Draft(); d.Path != root || d.Name != "Custom" {
		t.Fatalf("replacement lost the edited name: %+v", d)
	}
	tt.ClickAt(ui.Point{X: card.Bounds.X + card.Bounds.W - 8, Y: y})
	tt.Frame()
	if !s.Picker.Showing() {
		t.Fatal("clicking the edge of the selected card did not open the picker")
	}
}

func TestProjectEditorDirectoryDropGuards(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(*State)
	}{
		{"remote", func(s *State) { s.OpenEditorAtHost("remote") }},
		{"unknown", func(s *State) { s.OpenEditorAtHost("gone") }},
		{"clone", (*State).OpenCloneEditor},
		{"pending", func(s *State) { s.OpenEditor(nil); s.editor.Pending = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(preview.Load(), preview.Big)
			tc.open(s)
			tt := renderEditorDialog(t, s)
			browse, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "directory_title"))
			if !ok || tt.DropFiles(ui.Point{X: browse.Bounds.X + 8, Y: browse.Bounds.Y + 8}, t.TempDir()) {
				t.Fatalf("expected a picker without system drops: %+v", browse)
			}
			tt.Frame()
			if d := s.Draft(); d.Path != "" || d.Name != "" {
				t.Fatalf("local path reached another target: %+v", d)
			}
		})
	}
}

func TestProjectEditorCloneGating(t *testing.T) {
	cloneLabel := i18n.In("en", "project_clone")
	repoLabel := i18n.In("en", "project_repository")
	hostFieldLabel := i18n.In("en", "project_host")

	for _, tc := range []struct {
		name      string
		host      viewmodel.Host
		wantClone bool
	}{
		{
			name: "harness host hides clone even with git",
			host: viewmodel.Host{
				ID:             "harness",
				Name:           "local_host_name",
				Local:          true,
				ProjectSources: []string{"local"},
				Tools:          []protocol.HostTool{{Name: "git", Available: true}},
				CanClone:       false,
			},
			wantClone: false,
		},
		{
			name: "code host with git shows clone",
			host: viewmodel.Host{
				ID:             "code-git",
				Name:           "local_host_name",
				Local:          true,
				ProjectSources: []string{"local", "clone"},
				Tools:          []protocol.HostTool{{Name: "git", Available: true}},
				CanClone:       true,
			},
			wantClone: true,
		},
		{
			name: "code host without git hides clone",
			host: viewmodel.Host{
				ID:             "code-no-git",
				Name:           "local_host_name",
				Local:          true,
				ProjectSources: []string{"local", "clone"},
				Tools:          []protocol.HostTool{{Name: "git", Available: false}},
				CanClone:       false,
			},
			wantClone: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{tc.host}}}
			s := New(data, "")
			s.Actions = &Actions{}
			s.OpenEditor(nil)
			tester := renderEditorDialog(t, s)
			if got := tester.HasText(cloneLabel); got != tc.wantClone {
				t.Fatalf("HasText(%q) = %v, want %v; texts=%q", cloneLabel, got, tc.wantClone, tester.Texts())
			}
			if got := s.Draft(); got.Clone != 0 {
				t.Fatalf("initial Clone = %d, want 0", got.Clone)
			}

			// OpenCloneEditor selects Clone only when the host supports it.
			s.OpenCloneEditor()
			tester.Frame()
			if tc.wantClone {
				if got := s.Draft(); got.Clone != 1 || !tester.HasText(repoLabel) {
					t.Fatalf("OpenCloneEditor on clone-capable host: draft=%+v texts=%q", got, tester.Texts())
				}
			} else {
				if got := s.Draft(); got.Clone != 0 || tester.HasText(cloneLabel) || tester.HasText(repoLabel) {
					t.Fatalf("OpenCloneEditor on non-clone host did not stay local: draft=%+v texts=%q", got, tester.Texts())
				}
			}
		})
	}

	t.Run("OpenCloneEditor picks first clone-capable host", func(t *testing.T) {
		data := &viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{
			{ID: "local", Name: "local_host_name", Local: true, ProjectSources: []string{"local"}, CanClone: false},
			{ID: "remote-code", Name: "Build Box", Local: false, ProjectSources: []string{"local", "clone"}, Tools: []protocol.HostTool{{Name: "git", Available: true}}, CanClone: true},
		}}}
		s := New(data, "")
		s.Actions = &Actions{}
		s.SelectedHost = "local"
		s.OpenCloneEditor()
		tester := renderEditorDialog(t, s)
		if got := s.Draft(); got.Clone != 1 || got.host != "remote-code" || !tester.HasText(cloneLabel) || !tester.HasText(repoLabel) {
			t.Fatalf("OpenCloneEditor draft = %+v, texts = %q", got, tester.Texts())
		}
	})

	t.Run("switching host resets clone draft to local", func(t *testing.T) {
		data := &viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{
			{ID: "code-host", Name: "Code Box", Local: false, ProjectSources: []string{"local", "clone"}, Tools: []protocol.HostTool{{Name: "git", Available: true}}, CanClone: true},
			{ID: "harness-host", Name: "Harness Box", Local: false, ProjectSources: []string{"local"}, Tools: []protocol.HostTool{{Name: "git", Available: true}}, CanClone: false},
		}}}
		s := New(data, "")
		s.Actions = &Actions{}
		s.OpenCloneEditor()
		s.editor.Repo = "https://github.com/org/tool.git"
		s.editor.Branch = "release"
		s.editor.Path = "/srv/src"
		tester := renderEditorDialog(t, s)
		if got := s.Draft(); got.Clone != 1 || got.Name != "tool" || !tester.HasText(cloneLabel) || !tester.HasText(repoLabel) {
			t.Fatalf("before switch: draft=%+v texts=%q", got, tester.Texts())
		}

		// Switch Host select from Code Box to Harness Box.
		trigger, ok := tester.AccessByRole(ui.RoleMenuButton, hostFieldLabel)
		if !ok {
			t.Fatalf("no host select trigger %q: %+v", hostFieldLabel, tester.AccessAll())
		}
		tester.ClickAt(ui.Point{X: trigger.Bounds.X + trigger.Bounds.W/2, Y: trigger.Bounds.Y + trigger.Bounds.H/2})
		tester.Frame()
		if err := tester.Click("Harness Box"); err != nil {
			t.Fatalf("click Harness Box: %v; texts=%q", err, tester.Texts())
		}
		tester.Frame()
		tester.Frame()

		if got := s.Draft(); got.host != "harness-host" || got.Clone != 0 || got.mode != 0 || got.Repo != "" || got.Branch != "" || got.Path != "" || got.Name != "" {
			t.Fatalf("after switch to non-clone host: draft=%+v", got)
		}
		if tester.HasText(cloneLabel) || tester.HasText(repoLabel) {
			t.Fatalf("clone UI still visible after switching to non-clone host: %q", tester.Texts())
		}
	})
}

func TestProjectEditorDuplicateHostNames(t *testing.T) {
	data := &viewmodel.Data{Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{
		{ID: "local", Name: "local_host_name", Local: true},
		{ID: "01234567abcd", Name: "debian"},
		{ID: "98765432dcba", Name: "debian"},
	}}}
	s := New(data, "")
	s.Actions = &Actions{}
	s.HostConnection = func(id string) (bool, bool) { return id != "01234567abcd", true }
	s.OpenEditor(nil)
	tt := renderEditorDialog(t, s)
	trigger, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.In("en", "project_host"))
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(ui.Point{X: trigger.Bounds.X + trigger.Bounds.W/2, Y: trigger.Bounds.Y + trigger.Bounds.H/2})
	tt.Frame()
	if item, ok := tt.AccessByRole(ui.RoleMenuItem, "debian (01234567)  Offline"); !ok || !item.Disabled {
		t.Fatalf("offline duplicate was selectable: %q", tt.Texts())
	}
	if err := tt.Click("debian (98765432)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	data.Hosts[2].Name = "Build lab"
	s.Refresh()
	tt.Frame()
	if d := s.Draft(); d.host != "98765432dcba" || d.Host != "Build lab" {
		t.Fatalf("selected host after rename: %+v", d)
	}
}

func TestOpenEditorFollowsLanguage(t *testing.T) {
	s := New(preview.Load(), preview.Big)
	s.OpenEditor(nil)
	tt := renderEditorDialog(t, s)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Advance(time.Second)
	for _, locale := range []string{"en", "zh-CN", "en"} {
		tt.SetLocale(locale)
		tt.Advance(time.Second)
		if !tt.HasText(i18n.In(locale, "project_add")) {
			t.Fatalf("editor title did not follow %s: %q", locale, tt.Texts())
		}
	}
}
