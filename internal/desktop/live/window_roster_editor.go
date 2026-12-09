package live

import (
	"context"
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
	if kind == "market-bots" && id == "" {
		if owner != root || app.DemoOn() {
			return false
		}
		app.Settings.CloseFloatingEditor()
		app.Settings.ManagedNode = owner.controller.Target().String()
		app.Settings.MarketKind = 3
		app.Navigate(shell.MarketPage)
		root.wake()
		return true
	}
	i := slices.IndexFunc(root.settingsPages, func(p liveSettingsPage) bool { return p.section == settings.Teams })
	if owner != root || app.DemoOn() || !app.Settings.HasNativePage(settings.Teams) || i < 0 ||
		!rosterEditorAvailable(owner.snapshot(), kind, id) {
		return false
	}
	page := &root.settingsPages[i]
	if page.window.Mount == nil || page.status(owner) != "" {
		return false
	}
	nodeID := owner.controller.Target().String()
	showingRoster := root.settingsSectionVisible(settings.Teams) && root.runtimeFor(app.Settings.ManagedNode) == owner
	if kind == "templates" || showingRoster {
		if kind == "templates" {
			// The chooser is the Templates menu on the Teams page.
			app.Settings.ManagedNode = nodeID
			app.Navigate(shell.SettingsPage)
			app.Settings.Open(settings.Teams)
		}
		root.syncSettingsPages()
		opened := owner.currentSettingsPage(settings.Teams) != nil && app.Settings.OpenNativeEditor(settings.Teams, kind, id)
		if opened {
			app.Settings.CloseFloatingEditor()
		}
		root.wake()
		return opened
	}
	if editor := owner.activeRosterEditor(); editor != nil {
		if editor.Follow != nil {
			editor.Follow()
		}
		opened := app.Settings.OpenFloatingEditor(editor, kind, id)
		root.wake()
		return opened
	}

	// The window may already be showing another Node's settings. Bind the
	// dialog to a separate model and leave that page's drafts and reads live.
	origin, section, managed := app.Page, app.Settings.Section, app.Settings.ManagedNode
	user := settingsTargetUser(owner)
	ctx, cancel := context.WithCancel(owner.ctx)
	editor := &settings.FloatingEditor{Section: settings.Teams}
	editor.PageTarget = settings.PageTarget{
		Node: nodeID, Model: &settings.Model{Live: true, ManagedNode: nodeID, ModelPickerHooks: app.ModelPickerHooks}, Context: ctx,
		Current: func() bool {
			return ctx.Err() == nil && h.open() && app.Settings.Floating == editor && !app.DemoOn() &&
				app.Page == origin && (origin != shell.SettingsPage || app.Settings.Section == section && app.Settings.ManagedNode == managed) &&
				root.runtimeFor(nodeID) == owner && settingsTargetUser(owner) == user && page.status(owner) == ""
		},
	}
	binding := page.window.Mount(editor.PageTarget)
	editor.PageBinding = binding
	editor.Close = func() {
		cancel()
		if binding.Close != nil {
			binding.Close()
		}
	}
	if binding.Follow != nil {
		binding.Follow()
	}
	opened := app.Settings.OpenFloatingEditor(editor, kind, id)
	if !opened {
		editor.Close()
	}
	root.wake()
	return opened
}

// Check the destination before replacing a window's existing draft.
func rosterEditorAvailable(snapshot protocol.Snapshot, kind, id string) bool {
	switch kind {
	case "templates":
		return id == ""
	case "bot":
		if id == "" {
			return true
		}
		return slices.ContainsFunc(snapshot.Roles, func(role protocol.RoleProfile) bool {
			return role.ID.String() == id && role.Source == nil
		})
	case "squad", "group":
		return id == "" || slices.ContainsFunc(snapshot.Teams, func(team protocol.TeamProfile) bool {
			return team.ID.String() == id && team.Source == nil
		})
	case "delete-bot":
		return id != "" && slices.ContainsFunc(snapshot.Roles, func(role protocol.RoleProfile) bool {
			return role.ID.String() == id && role.Source == nil
		})
	case "delete-squad", "delete-group":
		return id != "" && slices.ContainsFunc(snapshot.Teams, func(team protocol.TeamProfile) bool {
			return team.ID.String() == id && team.Source == nil
		})
	default:
		return false
	}
}
