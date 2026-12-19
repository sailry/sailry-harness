//go:build mygo1

package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

type workspaceTranscript = conversation.TranscriptPosition

const workspaceStart = style.Start
const workspaceCenter = style.Center

func notifyWorkspaceSession(app *shell.App, id string) { app.NotifySession(id) }
func scrollWorkspace(tt *ui.Tester, x, y, dy float32)  { tt.Scroll(ui.Point{X: x, Y: y}, 0, dy) }
func worktreeMenuContext(c *ui.Context) *ui.Context    { return c }
func worktreeSessionMenu(_ *ui.Context, build func(*ui.Menu)) {
	ui.ButtonBase().Key("session-menu").Label("Session menu").Style(style.Size(160, 28)).ContextMenu(build)
}
