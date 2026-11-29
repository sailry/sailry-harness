package live

import (
	"slices"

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
	if owner == nil || app.DemoOn() || !app.Settings.HasNativePage(settings.Teams) ||
		!slices.ContainsFunc(root.settingsPages, func(p liveSettingsPage) bool {
			return p.section == settings.Teams && p.window.Mount != nil && p.status(owner) == ""
		}) || !rosterEditorAvailable(owner.snapshot(), kind, id) {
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

// Check the destination Node before switching the shared settings model and releasing its drafts.
func rosterEditorAvailable(snapshot protocol.Snapshot, kind, id string) bool {
	switch kind {
	case "templates":
		return id == ""
	case "bot", "memory":
		if id == "" {
			return kind == "bot"
		}
		return slices.ContainsFunc(snapshot.Roles, func(role protocol.RoleProfile) bool {
			return role.ID.String() == id && (kind == "memory" || role.Source == nil)
		})
	case "squad":
		return id == "" || slices.ContainsFunc(snapshot.Teams, func(team protocol.TeamProfile) bool {
			return team.ID.String() == id && team.Source == nil
		})
	default:
		return false
	}
}
