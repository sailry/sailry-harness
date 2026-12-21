package shell

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/floating"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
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
	if a.panes.Group(t) >= 0 {
		kit.OnShortcutOnce(e, ui.Cmd, ui.KeyM, func() { a.toggleEnlarged(c, t) })
	}
	a.splitShortcut(c, e, t)
}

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
	a.Notify()
}

func (a *App) paneSizeButton(c *ui.Context, t panes.Target, enlarged bool) {
	icon, label := icons.Maximize, "shortcut_pane_enlarge"
	if enlarged {
		icon, label = icons.Minimize, "pane_restore"
	}
	kit.IconButton(c, icon, i18n.T(c, label), 28, false).Key("pane-size").OnClick(func() { a.toggleEnlarged(c, t) })
}

func (a *App) enlargedSlot(c *ui.Context, t panes.Target) {
	ui.Column().Key("enlarged-slot").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(16),
		s.Background(func() s.Color { return theme.Of(c).Muted }), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })).Children(func() {
		ui.Icon(icons.Maximize).Style(s.FontSize(24))
		ui.Text(func() string { a.Observe(); return a.paneTitle(c, t) }).Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.MaxWidth(320))
	})
}

// The slot under the floating pane preserves the group's shares. Only the
// floating element owns this target's focus and conversation bindings.
func (a *App) enlargedPane(c *ui.Context) {
	w := &a.panes
	t := w.enlargedFrame
	if t == (panes.Target{}) || !a.paneExists(t) {
		return
	}
	ui.Box().Key("enlarged-veil").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Size(s.Fill), s.ZIndex(2), s.Background(func() s.Color {
		palette := theme.Of(c)
		veil := float32(.25)
		if palette.Dark {
			veil = .4
		}
		return palette.Backdrop().Alpha(veil)
	})).Label(i18n.T(c, "pane_restore")).OnClick(func() { a.toggleEnlarged(c, t) })
	col := ui.Column().Key("enlarged").Style(s.Position(s.Absolute), s.Top(enlargedInset), s.Left(enlargedInset), s.Right(enlargedInset), s.Bottom(enlargedInset),
		s.ZIndex(3), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch), s.Overflow(s.Clip), s.Radius(func() float32 { return theme.Of(c).RadiusLg }))
	kit.FrostFunc(c, floating.BindPaneRim(c, col), func(p *theme.Palette) s.Color { return p.Background }, kit.SurfaceTint)
	a.pane(c, col, w.handle(t), true, func() {
		if w.Group(t) >= 0 {
			a.closePane(c, t)
		} else {
			a.closeShownTab(c)
		}
	})
	cv := a.paneSession(t)
	if cv != nil {
		a.paneKeys(c, col, t)
	}
	col.Children(func() {
		ui.Row().Key("pane-header").Style(s.Height(HeaderHeight), s.Shrink(0), s.PaddingX(12), s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { a.Observe(); return a.paneTitle(c, t) }).Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.TextColor(func() s.Color { return theme.Of(c).Primary }))
			if cv != nil {
				a.conversationActions(c, cv, 28)
			}
			a.paneSizeButton(c, t, true)
		})
		if cv != nil {
			a.conversation(c, cv, col)
		} else if pane := a.workspacePane(t.Kind); pane != nil {
			pane.Render(a, c, t.ID)
		}
	})
}
