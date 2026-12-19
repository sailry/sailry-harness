//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

type workspaceTranscript = ui.ListState

const workspaceStart = ui.Start
const workspaceCenter = ui.Center

func notifyWorkspaceSession(*shell.App, string)       {}
func scrollWorkspace(tt *ui.Tester, x, y, dy float32) { tt.Scroll(x, y, 0, dy) }
func worktreeMenuContext(c *ui.Context) *ui.Context   { return c.Key("more") }
func worktreeSessionMenu(c *ui.Context, build func(*ui.Menu)) {
	ui.ButtonBase(c.Key("session-menu")).Label("Session menu").Size(160, 28).ContextMenu(build)
}
