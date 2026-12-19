//go:build !mygo1

package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// Keys go to the innermost scope that takes them, as MyGo dispatches a key:
// the focused element and those around it first (a text input's editing
// keys, then a pane's Element.Shortcut: App.pane), then the overlays,
// the one on top first (Element.OverlayShortcut: PopoverBase and
// DialogBase close on Escape), then the window (Context.Shortcut, below),
// which a modal dialog holds. A key taken by one never reaches the next.
//
// The native menu takes its items' keys before the window does (menu.go),
// so their commands come back through Do and run here in the next frame,
// scoped as the key would have been: none while a modal dialog of the
// window shows (dialog), then Close Tab by where the focus is
// (closeFocused). This is the scoping MyGo's menus lack.

// shortcuts runs the window's shortcuts and the commands the menu sent.
// While the Shortcuts page records a key, the window takes none, so every
// key reaches the recorder, and a menu item's key is recorded instead of
// run (the menu takes its keys before the window).
func (a *App) shortcuts(c *ui.Context) {
	sent := a.sent
	a.sent = nil
	a.keyed = ""
	a.modal = kit.TakeModal(c)
	kit.SweepMenus(c)
	a.localCmdD = kit.TakeCodeFocus(c)
	if t := a.panes.Active; a.Page == ConversationPage {
		if pane := a.workspacePane(t.Kind); pane != nil && pane.Split != nil && c.FocusWithin(*a.panes.handle(t)) {
			a.localCmdD = true
		}
	}
	a.syncMenuKeys()
	if a.Settings.Keys.Recording() && (a.Page != SettingsPage || a.Settings.Section != settings.Shortcuts) {
		// The recorder is not in the window: however the page was left, the
		// recording ends with it rather than taking the window's keys.
		a.Settings.Keys.Cancel()
	}
	a.railShortcuts(c)
	if a.Settings.Keys.Recording() {
		for _, id := range sent {
			if s, ok := shortcutOf(id); ok {
				a.Settings.Keys.Take(settings.Chord{Mods: s.Mods, Key: s.Key})
			} else if id == WindowMinimize {
				a.Settings.Keys.Take(settings.Chord{Mods: ui.Super, Key: ui.KeyM})
			}
		}
		return
	}
	// The view zoom's keys are fixed (settings.Fixed), so no shortcut of the
	// registry runs on them too.
	a.viewZoomShortcuts(c)
	for _, s := range Shortcuts {
		s, ok := a.binding(s)
		if !ok || !c.Shortcut(s.Mods, s.Key) || c.ShortcutRepeated() && s.ID != "conversation.previous" && s.ID != "conversation.next" {
			continue
		}
		a.run(c, s.ID)
	}
	for _, id := range sent {
		switch {
		case id == WindowMinimize:
			a.minimize(c)
		case a.dialog():
		case id == CloseFocused.ID:
			a.closeFocused(c)
		default:
			a.run(c, id)
		}
	}
	modulePanel := a.hasModulePagePanel()
	if a.Page != ConversationPage && !modulePanel {
		return
	}
	for _, resource := range a.Panel.ResourceList() {
		if !a.Panel.Offers(resource.Kind) {
			continue
		}
		mods, key := a.Panel.Shortcut(resource)
		if key == 0 || !c.Shortcut(mods, key) || c.ShortcutRepeated() {
			continue
		}
		if a.PanelOpen && a.Panel.Active.Kind == resource.Kind && resource.New != nil {
			a.Panel.New(resource.Kind)
		} else if modulePanel {
			a.RevealPanel()
			a.Panel.Open(resource.Kind)
		} else {
			a.openPanel(resource.Kind)
		}
	}
}

// Do sends a command of the native menu, a Shortcut's ID or another of
// the menu's (menu.go), to run in the next frame. Call it on the main
// thread, where menu items' Click runs, then redraw the window.
func (a *App) Do(id string) {
	a.sent = append(a.sent, id)
}

// closeFocused is Close Tab of the menu: ⌘W of the pane the focus is in
// (App.pane), nothing outside them.
func (a *App) closeFocused(c *ui.Context) {
	switch {
	case a.workspaceDetails() && !a.pluginWorkspacePrefs().Folded && a.panelFocused(c):
		a.pluginWorkspacePrefs().Folded = true
		a.mainPane.Focus(c)
	case a.PanelOpen && a.panelFocused(c):
		a.closeTab(c)
	case a.workspaceSlots().Close != nil && c.FocusWithin(a.workspaceHeaderPane),
		(a.workspaceSlots().Close != nil || a.documentPage()) && c.FocusWithin(a.workspaceTabsPane):
		a.closePageTab(c)
	case c.FocusWithin(a.mainPane):
		switch {
		case a.Page == ConversationPage && (a.panes.Displayed() != nil || a.HasWorkspacePane(a.panes.Active.Kind)):
			a.closePane(c, a.panes.Active)
		case a.tabClosable():
			a.closeShownTab(c)
		case a.closePageTab(c):
		default:
			a.ClosePage()
		}
	}
}
