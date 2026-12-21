package testassembly

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func RegisterFilesFixture(assembly *shell.Assembly) {
	RegisterFilePanelFixture(assembly)
	assembly.WorkspacePages = append(assembly.WorkspacePages, FileResourcePage())
}

func RegisterFilePanelFixture(assembly *shell.Assembly) {
	assembly.RegisterPanelResource(panel.Resource{
		Kind: panel.Files, Label: "files", Icon: icons.Folder, Order: 30, Mods: ui.Cmd, Key: ui.KeyP,
		Render: func(c *ui.Context, state *panel.State, tab panel.Tab) {
			panel.RenderFilePanelResource(c, state, tab, fileResourceChoices)
		},
	})
}

func FileResourcePage() shell.NativePage {
	return shell.NativePage{
		Page: shell.FilesPage, Resource: panel.Files, Usage: protocol.FeatureUsePageFiles,
		Feature: shell.Feature{ID: string(shell.FilesPage), Icon: icons.Folder, Label: "files", DefaultPinned: true},
		Render: func(c *ui.Context, app *shell.App) {
			app.RenderResource(c, func(project *panel.Project) {
				if selectInitialFile(project) {
					ui.OnCleanup(c.After(0, app.Notify))
				}
				ui.DynamicOn(func() string { app.Observe(); return project.Files.File() }, func(path string) { project.FileEditor(c, path, true) })
			})
		},
		RenderDetails: func(c *ui.Context, app *shell.App, project *panel.Project) {
			ui.Column().Key("file-resource-fixture").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
				fileResourceChoices(project, c, true, func(path string) { project.Files.Show(path); app.Notify() })
			})
		},
	}
}

func FileDocument(c *ui.Context, project *panel.Project) {
	selectInitialFile(project)
	project.FileEditor(c, project.Files.File(), true)
}

func selectInitialFile(project *panel.Project) bool {
	if project.Actions == nil && len(project.Files.Open()) == 0 && project.Data.Files != nil {
		path := project.Files.File()
		if path == "" {
			path = "sailry-go/README.md"
		}
		project.Files.Show(path)
		return true
	}
	return false
}

func fileResourceChoices(project *panel.Project, c *ui.Context, _ bool, open func(string)) {
	if project.Actions != nil {
		// A narrow live panel shows only its tree root until a file opens.
		ui.Text(project.FileDirectory.Name)
		return
	}
	if project.Data.Files == nil {
		return
	}
	for _, name := range []string{"README.md", "go.mod"} {
		ui.Button("Open fixture " + name).Key(name).OnClick(func() { open("sailry-go/" + name) })
	}
}
