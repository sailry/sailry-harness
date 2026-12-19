//go:build !mygo1

package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// focusedConversationPane is the conversation pane the keyboard focus is in,
// false when it is anywhere else or nowhere.
func (a *App) focusedConversationPane(c *ui.Context) (panes.Target, bool) {
	w := &a.panes
	t := w.Active
	if a.Page != ConversationPage || t.Kind != panes.Session || a.Data.Find(t.ID) == nil {
		return panes.Target{}, false
	}
	if c.FocusWithin(*w.handle(t)) {
		return t, true
	}
	return t, w.Displayed() == nil && c.FocusWithin(a.mainPane)
}

// paneKeys has conversation pane e, showing t, take the focused
// conversation's keys while the focus is inside it.
func (a *App) paneKeys(c *ui.Context, e ui.Element, t panes.Target) {
	if e.Shortcut(ui.Cmd, ui.KeyT) && !c.ShortcutRepeated() {
		a.newConversationTab(t)
	}
	if a.panes.Group(t) >= 0 && e.Shortcut(ui.Cmd, ui.KeyM) && !c.ShortcutRepeated() {
		a.toggleEnlarged(c, t)
	}
	a.splitShortcut(c, e, t)
}

// toggleEnlarged floats pane t over the window's body, or puts it back. The
// layout under it stays as it was, so its shares, subscriptions and the
// sessions' tasks go on; the composer keeps the focus.
func (a *App) toggleEnlarged(c *ui.Context, t panes.Target) {
	w := &a.panes
	if w.enlarged == t {
		w.enlarged = panes.Target{}
	} else {
		if w.Active != t {
			a.focusPane(t)
		}
		w.enlarged = t
	}
	w.enlargedFocus = t
	c.Invalidate()
}

func (a *App) paneSizeButton(c *ui.Context, t panes.Target, enlarged bool) {
	icon, label := icons.Maximize, "shortcut_pane_enlarge"
	if enlarged {
		icon, label = icons.Minimize, "pane_restore"
	}
	kit.IconButton(c.Key("pane-size"), icon, i18n.T(c, label), 28, false).
		OnClick(func() { a.toggleEnlarged(c, t) })
}

// enlargedSlot is the place the enlarged pane leaves in its layout, which
// keeps its size there.
func (a *App) enlargedSlot(c *ui.Context, t panes.Target) {
	p := theme.Of(c)
	ui.Column(c.Key("enlarged-slot")).Grow(1).MinWidth(0).MinHeight(0).Center().Gap(8).Padding(16).Background(p.Muted).Children(func() {
		ui.Icon(c, icons.Maximize).FontSize(24).TextColor(p.MutedForeground)
		ui.Text(c, a.paneTitle(c, t)).FontSize(kit.RowFont).SingleLine().MaxWidth(320).TextColor(p.MutedForeground)
	})
}

// enlargedPane floats the enlarged conversation over the window's body in
// Kit's floating surface, over a veil as a dialog's: Cmd+M, its restore
// button or a click on the veil puts it back, and Cmd+W closes it as in its
// place.
func (a *App) enlargedPane(c *ui.Context) {
	w := &a.panes
	t := w.enlargedFrame
	cv := a.paneSession(t)
	if t == (panes.Target{}) || cv == nil {
		return
	}
	p := theme.Of(c)
	veil := float32(0.4)
	if !p.Dark {
		veil = 0.25
	}
	restore := func() { a.toggleEnlarged(c, t) }
	ui.Box(c.Key("enlarged-veil")).Absolute().Top(0).Left(0).Fill().ZIndex(2).Background(p.Backdrop().Alpha(veil)).
		Label(i18n.T(c, "pane_restore")).OnClick(restore)
	h := w.handle(t)
	col := ui.Column(c.Key("enlarged")).Absolute().Top(enlargedInset).Left(enlargedInset).Right(enlargedInset).Bottom(enlargedInset).
		ZIndex(3).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Clip()
	kit.Frost(c, kit.PaneRim(p, col.Radius(p.RadiusLg)), p.Background, kit.SurfaceTint)
	a.pane(c, col, h, true, func() {
		if w.Group(t) >= 0 {
			a.closePane(c, t)
		} else {
			a.closeShownTab(c)
		}
	})
	a.paneKeys(c, col, t)
	col.Children(func() {
		ui.Row(c.Key("pane-header")).Height(HeaderHeight).Shrink(0).PaddingX(12).Gap(4).Children(func() {
			ui.Text(c, a.paneTitle(c, t)).FontSize(kit.RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0).TextColor(p.Primary)
			a.conversationActions(c, cv, 28)
			a.paneSizeButton(c, t, true)
		})
		a.conversation(c, cv, *h)
	})
}
