//go:build mygo1

package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestProjectEditorWindowOverlay(t *testing.T) {
	const workbench Page = "example.com/project-workbench"
	const directoryTitle = "Workbench projects"
	for _, tc := range []struct {
		page   Page
		button string
	}{
		{ConversationPage, "project_add"},
		{FilesPage, "project_new"},
		{GitPage, "project_new"},
		{workbench, "project_add"},
	} {
		t.Run(string(tc.page), func(t *testing.T) {
			data := preview.Load()
			data.Projects = nil // Files and Git should show their no-project prompts.
			host := data.Hosts[0].ID
			assembly := TestHarnessAssembly()
			assembly.WorkspacePages = append(assembly.WorkspacePages, NativePage{
				Page:    workbench,
				Feature: Feature{ID: string(workbench), Label: "Workbench", Icon: icons.Folder, DefaultPinned: true},
				Render:  func(c *ui.Context, _ *App) { ui.Text("Workbench content") },
				Workspace: func(a *App) WorkspaceSlots {
					return WorkspaceSlots{Navigation: func(c *ui.Context) {
						a.Sidebar.ProjectDirectory(c, directoryTitle, host, func() { a.Sidebar.OpenEditorAtHost(host) }, func(string, bool) {})
					}}
				},
			})
			a := NewWithAssembly(data, assembly)
			a.Sidebar.Selected = ""
			a.Navigate(tc.page)
			tt := uitest.Fast(a.View, 1280, 820, "en")
			t.Cleanup(tt.Close)
			still(tt)
			if tc.page == workbench && !tt.HasText(directoryTitle) {
				t.Fatal("the workbench did not mount its own project directory")
			}
			clickButton(t, tt, i18n.In("en", tc.button))
			still(tt)
			assertNewProjectDialogs(t, tt, 1)

			if tc.page == workbench {
				browse := i18n.In("en", "directory_title")
				clickButton(t, tt, browse)
				still(tt)
				if _, ok := tt.AccessByRole(ui.RoleDialog, browse); !ok || !a.Sidebar.Picker.Showing() {
					t.Fatal("the directory picker did not open over the project editor")
				}
				// A hovered tooltip can consume Escape before the dialog.
				tt.MoveTo(ui.Point{X: 4, Y: 4})
				still(tt)
				tt.Key(0, ui.KeyEscape)
				still(tt)
				if a.Sidebar.Picker.Showing() || !a.Sidebar.Editing() {
					t.Fatalf("Escape should dismiss only the frontmost directory picker: picker=%v editor=%v", a.Sidebar.Picker.Showing(), a.Sidebar.Editing())
				}
				assertNewProjectDialogs(t, tt, 1)
			}

			clickButton(t, tt, i18n.In("en", "settings_cancel"))
			still(tt)
			assertNewProjectDialogs(t, tt, 0)
		})
	}
}

func TestEmbeddedSidebarProjectEditor(t *testing.T) {
	s := sidebar.New(preview.Load(), preview.Big)
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		sidebar.View(c, s)
	}, 1280, 820, "en")
	still(tt)
	clickButton(t, tt, i18n.In("en", "project_add"))
	still(tt)
	assertNewProjectDialogs(t, tt, 1)
}

func assertNewProjectDialogs(t *testing.T, tt *ui.Tester, want int) {
	t.Helper()
	title := i18n.In("en", "project_add")
	if _, shown := tt.AccessByRole(ui.RoleDialog, title); shown != (want > 0) {
		t.Fatalf("%q dialog visible=%v, want %d dialogs: %q", title, shown, want, tt.Texts())
	}
	// Accessibility exposes only the top modal. Count the editor-specific
	// appearance controls in the rendered tree, including behind that modal.
	label, count := i18n.In("en", "project_appearance"), 0
	for _, text := range tt.Texts() {
		if text == label {
			count++
		}
	}
	if count != want {
		t.Fatalf("got %d %q dialogs, want %d: %q", count, title, want, tt.Texts())
	}
}
