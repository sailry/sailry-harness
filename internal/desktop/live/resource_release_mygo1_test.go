//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func releaseWindow(t *testing.T, root *Runtime, width, height int, active func() *protocol.SessionID, project func() *plugins.Registry) *ui.Tester {
	bindPluginWindow(root, nil)
	if project != nil {
		root.App.Hooks.PackageDialogs = func(c *ui.Context) {
			ui.DynamicOn(func() *protocol.SessionID { root.App.Observe(); return active() }, func(id *protocol.SessionID) {
				if id == nil {
					return
				}
				root.holdPluginRegistry(project())
			})
		}
	}
	return mountFixtureWindow(t, root.App.View, width, height, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
}
