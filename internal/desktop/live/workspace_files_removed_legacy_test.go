//go:build !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func workspaceFilesWindow(t *testing.T, root *Runtime, project *workspaceProject, before func(*ui.Context)) *ui.Tester {
	return mountFixtureWindow(t, func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		drainRuntimeQueue(root, c)
		if before != nil {
			before(c)
		}
		project.resourceFrame()
		root.App.Panel.Sync(project.panel)
		ui.Row(c).FillWidth().FillHeight().Children(func() {
			ui.Column(c.Key("document")).Grow(1).MinWidth(0).Children(func() {
				project.panel.ActionDialog(c)
				testassembly.FileDocument(c, project.panel)
			})
		})
		kit.ToastHost(c)
	}, 1000, 700, "en", ui.TesterOptions{})
}
