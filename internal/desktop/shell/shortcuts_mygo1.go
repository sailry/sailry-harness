//go:build mygo1

package shell

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// shortcuts mounts once per window. Only rebinding a key, entering the
// recorder or changing the available commands replaces the registrations.
func (a *App) shortcuts(c *ui.Context) {
	a.railShortcuts(c)
	a.viewZoomShortcuts(c)
	// Kit publishes code-editor focus when the native focus change lands.
	// A click or Tab need not otherwise change the shell's model. Check
	// after that event, not on idle frames, to update the menu accelerator.
	c.Root().ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyTab {
			c.Post(func() {
				if a.localCmdD != a.yieldCmdD(c) {
					a.Notify()
				}
			})
		}
	})
	type binding struct {
		Shortcut
		kind panel.Kind
	}
	keys := ui.NewMemoFunc(func() []binding {
		a.Observe()
		a.Settings.Keys.Observe()
		if a.Settings.Keys.Recording() {
			return nil
		}
		var keys []binding
		for _, s := range Shortcuts {
			if b, ok := a.binding(s); ok {
				keys = append(keys, binding{Shortcut: b})
			}
		}
		if a.Page == ConversationPage || a.hasModulePagePanel() {
			for _, r := range a.Panel.ResourceList() {
				if mods, key := a.Panel.Shortcut(r); key != 0 && a.Panel.Offers(r.Kind) {
					keys = append(keys, binding{Shortcut{Mods: mods, Key: key}, r.Kind})
				}
			}
		}
		return keys
	}, slices.Equal[[]binding])
	ui.Dynamic(func() {
		bindings := keys.Get()
		a.syncMenuKeys()
		for _, b := range bindings {
			ui.Shortcut(b.Mods, b.Key, func() {
				if a.Settings.Keys.Recording() || c.ShortcutRepeated() && b.ID != "conversation.previous" && b.ID != "conversation.next" {
					return
				}
				if b.kind == "" {
					a.run(c, b.ID)
				} else {
					a.runPanelShortcut(b.kind)
				}
				a.Notify()
			})
		}
	})
}

func (a *App) runPanelShortcut(kind panel.Kind) {
	for _, resource := range a.Panel.ResourceList() {
		if resource.Kind != kind || !a.Panel.Offers(kind) {
			continue
		}
		if a.PanelOpen && a.Panel.Active.Kind == kind && resource.New != nil {
			a.Panel.New(kind)
		} else if a.hasModulePagePanel() {
			a.RevealPanel()
			a.Panel.Open(kind)
		} else if a.Page == ConversationPage {
			a.openPanel(kind)
		}
		return
	}
}

// Do delivers a native menu command on the UI thread, including when no
// animation or other model change is pending.
func (a *App) Do(id string) {
	a.sent = append(a.sent, id)
	// Native menu events delivered together belong to the same recording.
	// A synchronous Notify would consume the first before the next arrives.
	if len(a.sent) == 1 && a.context != nil {
		requests := a.requests
		a.context.Post(func() {
			if a.requests == requests && len(a.sent) != 0 {
				a.Notify()
			}
		})
	}
}

func (a *App) yieldCmdD(c *ui.Context) bool {
	if kit.TakeCodeFocus(c) {
		return true
	}
	t := a.panes.Active
	pane := a.workspacePane(t.Kind)
	return a.Page == ConversationPage && pane != nil && pane.Split != nil && a.panes.handle(t).FocusWithin()
}

// dispatchCommands drains only the commands received before this sync. A
// command sent by a handler owns the next notification, not this batch.
func (a *App) dispatchCommands(c *ui.Context) {
	sent := a.sent
	a.sent = nil
	a.modal = kit.TakeModal(c)
	kit.SweepMenus(c)
	a.localCmdD = a.yieldCmdD(c)
	a.syncMenuKeys()
	if a.Settings.Keys.Recording() && (a.Page != SettingsPage || a.Settings.Section != settings.Shortcuts) {
		a.Settings.Keys.Cancel()
	}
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
}

func (a *App) closeFocused(c *ui.Context) {
	switch {
	case a.workspaceDetails() && !a.pluginWorkspacePrefs().Folded && a.panelFocused(c):
		a.pluginWorkspacePrefs().Folded = true
		a.mainPane.Focus()
	case a.PanelOpen && a.panelFocused(c):
		a.closeTab(c)
	case a.workspaceSlots().Close != nil && a.workspaceHeaderPane.FocusWithin(),
		(a.workspaceSlots().Close != nil || a.documentPage()) && a.workspaceTabsPane.FocusWithin():
		a.closePageTab(c)
	case a.panes.enlarged.ID != "" && a.panes.handle(a.panes.enlarged).FocusWithin():
		a.closePane(c, a.panes.enlarged)
	case a.mainPane.FocusWithin():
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
