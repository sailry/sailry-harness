package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

func (a *App) focusedConversationPane(c *ui.Context) (panes.Target, bool) {
	t := a.panes.Active
	if a.Page != ConversationPage || t.Kind != panes.Session || a.paneSession(t) == nil {
		return panes.Target{}, false
	}
	return t, a.panes.handle(t).FocusWithin() || a.panes.Displayed() == nil && a.mainPane.FocusWithin()
}

func (a *App) paneKeys(c *ui.Context, e ui.Element, t panes.Target) {
	kit.OnShortcutOnce(e, ui.Cmd, ui.KeyT, func() {
		a.newConversationTab(t)
		a.Notify()
	})
	e.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != ui.Cmd || k.Key != ui.KeyM || a.panes.Group(t) < 0 {
			return false
		}
		if !k.Repeat {
			a.toggleEnlarged(c, t)
		}
		return true
	})
	a.splitShortcut(c, e, t)
}

func (a *App) toggleEnlarged(c *ui.Context, t panes.Target) {
	w := &a.panes
	if w.Group(t) < 0 {
		return
	}
	if w.enlarged == t {
		w.enlarged = panes.Target{}
	} else {
		w.enlarged = t
	}
	if w.Active != t {
		a.focusPane(t)
		a.Notify()
	}
	if a.splitZoom != nil {
		a.splitZoom.Set(w.enlarged)
	}
	if t.Kind == panes.Session {
		a.Composer(t.ID).Focus()
	} else {
		w.handle(t).Focus()
	}
}

func (a *App) paneSizeButton(c *ui.Context, t panes.Target, enlarged bool) {
	icon, label := icons.Maximize, "shortcut_pane_enlarge"
	if enlarged {
		icon, label = icons.Minimize, "pane_restore"
	}
	kit.IconButton(c, icon, i18n.T(c, label), 28, false).Key("pane-size").OnClick(func() { a.toggleEnlarged(c, t) })
}
