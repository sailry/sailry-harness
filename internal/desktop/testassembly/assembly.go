// Package testassembly supplies native contribution fixtures for core Desktop tests.
// These pages exercise shell routing and settings binding, not a shipped product's UI.
package testassembly

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	harness "github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
	knowledgedesktop "github.com/sailry/sailry-harness/modules/knowledge/desktop"
	projects "github.com/sailry/sailry-harness/modules/projects/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func Full() shell.Assembly {
	assembly := harness.Harness()
	// Full exercises the viewer even when the product omits knowledge.
	if assembly.CitationRenderer == nil {
		knowledgedesktop.Register(&assembly)
	} else {
		knowledgedesktop.Settings()(&assembly)
	}
	projects.Register(&assembly)
	assembly.DefaultPage = shell.ConversationPage
	basePages := assembly.WorkspacePages
	assembly.WorkspacePages = nil
	RegisterFilesFixture(&assembly)
	RegisterExecutionFixture(&assembly)
	RegisterWorktreeFixture(&assembly)
	RegisterTerminalFixture(&assembly)
	Register(&assembly)
	assembly.RegisterComposerReference(native.ComposerReferenceDatabases)
	assembly.RegisterComposerReference(native.ComposerReferenceSSH)
	assembly.WorkspacePages = append(assembly.WorkspacePages, basePages...)
	assembly.SettingsPages = append(assembly.SettingsPages, settings.NativePage{
		Section: settings.Terminal, Group: "settings_group_tools", Icon: icons.Terminal, Order: 100, Render: terminal,
	})
	assembly.Locales = append(assembly.Locales, Locales)
	return assembly
}

// RegisterLegacyTerminal registers the terminal pane and panel resource without plugin control replacements.
func RegisterLegacyTerminal(assembly *shell.Assembly) {
	registerTerminalResource(assembly)
}

func RegisterTerminalFixture(assembly *shell.Assembly) {
	registerTerminalResource(assembly)
	assembly.PluginControlReplacements = append(assembly.PluginControlReplacements,
		shell.PluginControlReplacement{Package: "commands", Slot: protocol.PluginUiSlotProject, ID: "terminal-cli"},
		shell.PluginControlReplacement{Package: "commands", Slot: protocol.PluginUiSlotProjectMenu, ID: "terminal-menu-new"},
		shell.PluginControlReplacement{Package: "commands", Slot: protocol.PluginUiSlotProjectMenu, ID: "terminal-menu-cli"},
	)
}

func registerTerminalResource(assembly *shell.Assembly) {
	assembly.RegisterWorkspacePane(native.TerminalWorkspacePane())
	assembly.RegisterPanelResource(panel.Resource{
		Kind: panel.Terminal, Label: "terminal", Icon: icons.Terminal, Order: 20,
		Mods: ui.Ctrl, Key: ui.KeyBackquote, Numbered: true,
		Available: func(state *panel.State) bool {
			return !state.Live || state.Worktree && state.TerminalActions != nil && state.TerminalActions.Create != nil
		},
		Open: panel.OpenTerminalTab, Render: panel.RenderTerminalTab, Find: panel.FindTerminalTab,
		Release: panel.ReleaseTerminalTab,
		ConfirmClose: func(state *panel.State, tab panel.Tab) panel.CloseConfirmation {
			if actions := state.TerminalActions; actions != nil && actions.Close != nil {
				return panel.CloseConfirmation{Title: "workspace_close_terminal", Close: func() { actions.Close(tab.ID) }}
			}
			return panel.CloseConfirmation{}
		},
	}, func(host native.PanelResourceHost) {
		if host.BindTerminal != nil {
			host.App.RegisterProjectResourceAction(native.ProjectResourceAction{
				Label: "workspace_new_terminal", Icon: icons.Terminal, Order: 10, Open: host.BindTerminal(),
			})
		}
	})
}

// Register contributes a change-resource probe with both central and details surfaces.
func Register(assembly *shell.Assembly) {
	assembly.RegisterPanelResource(panel.Resource{
		Kind: panel.Changes, Label: "git", Icon: icons.Network, Order: 40,
		Mods: ui.Ctrl | ui.Shift, Key: ui.KeyG, Render: panel.RenderProjectResource,
	})
	assembly.WorkspacePages = append(assembly.WorkspacePages, shell.NativePage{
		Page: shell.GitPage, Feature: shell.Feature{ID: "page:git", Icon: icons.Network, Label: "git", DefaultPinned: true},
		Usage: protocol.FeatureUsePageGit, Resource: panel.Changes, CheckpointHistory: true,
		Render: func(c *ui.Context, app *shell.App) {
			app.RenderResource(c, func(project *panel.Project) {
				column := ui.Column().Key(panel.Changes).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
				size := column.Size()
				column.Children(func() {
					project.ActionDialog(c)
					type selection struct {
						path  string
						width float32
					}
					ui.DynamicOn(func() selection {
						app.Observe()
						return selection{project.Git.Change(), size.Get().Width}
					}, func(v selection) { project.GitDiff(c, v.path, v.width) })
					project.GitDialogs(c)
				})
			})
		},
		RenderDetails: func(c *ui.Context, app *shell.App, project *panel.Project) {
			ui.Column().Key(panel.Changes).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
				project.GitRepository(c, true, false, func(path string) { project.Git.Show(path); app.Notify() }, app.RevealResourceFile())
			})
		},
		BindKeys: func(c *ui.Context, project *panel.Project, scope ui.Element) { project.GitKeys(c, scope) },
	})
}
