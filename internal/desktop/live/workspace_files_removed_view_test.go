package live

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func workspaceFilesWindow(t *testing.T, root *Runtime, project *workspaceProject, before func(*ui.Context)) *ui.Tester {
	return mountFixtureWindow(t, func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		sync := func() {
			drainRuntimeQueue(root, c)
			project.resourceFrame()
			root.App.Panel.Sync(project.panel)
		}
		if before != nil {
			before(c)
		}
		sync()
		current := ui.NewSignal(project.panel.Files.File())
		ui.OnFrame(func(ui.Frame) bool {
			sync()
			current.Set(project.panel.Files.File())
			project.panel.Refresh()
			return true
		})
		ui.Row().Style(style.Size(style.Fill)).Children(func() {
			ui.Column().Key("document").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				project.panel.ActionDialog(c)
				ui.DynamicOn(current.Get, func(string) {
					testassembly.FileDocument(c, project.panel)
				})
			})
		})
		kit.ToastHost(c)
	}, 1000, 700, "en", ui.TesterOptions{})
}
