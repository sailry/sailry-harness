package live

import (
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h *windowViewHost) openRosterEditor(node protocol.NodeID, kind, id string) bool {
	if !h.open() {
		return false
	}
	root := h.runtime.localRuntime()
	owner := root
	if node != (protocol.NodeID{}) {
		owner = root.runtimeFor(node.String())
	}
	app := root.App
	if owner == nil || !owner.controller.Connected() || app.DemoOn() || !app.Settings.HasNativePage(settings.Teams) {
		return false
	}
	app.Settings.ManagedNode = owner.controller.Target().String()
	app.Navigate(shell.SettingsPage)
	app.Settings.Open(settings.Teams)
	root.syncSettingsPages()
	if owner.currentSettingsPage(settings.Teams) == nil {
		return false
	}
	opened := app.Settings.OpenNativeEditor(settings.Teams, kind, id)
	root.wake()
	return opened
}
