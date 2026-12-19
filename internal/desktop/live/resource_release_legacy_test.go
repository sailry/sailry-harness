//go:build !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func releaseWindow(t *testing.T, root *Runtime, width, height int, active func() *protocol.SessionID, project func() *plugins.Registry) *ui.Tester {
	return mountFixtureWindow(t, func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		drainRuntimeQueue(root, c)
		root.pluginViewsFrame(c)
		if project != nil {
			if active() != nil {
				project()
			}
		} else if root.App.Page == shell.SettingsPage {
			ui.Column(c).Fill().Children(func() { settings.Page(c, root.App.Settings, root.App.Data, settings.Look{}) })
		}
		root.pluginViewsAfterFrame()
	}, width, height, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
}
