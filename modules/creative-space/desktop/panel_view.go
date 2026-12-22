package desktop

import (
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	art "github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func (w *workspace) renderPanel(c *ui.Context) {
	ui.DynamicOn(w.boardKey, func(key boardKey) {
		p := key.project
		if key.demo {
			return
		}
		// A docked editor already owns the surface, gestures and preview cache.
		if key.docked {
			ui.Column().Key("creative-list-panel").Style(st.Size(st.Fill), st.MinHeight(0)).Children(func() {
				ui.Row().Key("actions").Style(st.Width(st.Fill), st.Height(44), st.Align(st.Center), st.PaddingX(kit.PanelInset)).Children(func() { w.listHeader(c, true) })
				w.list(c, true)
			})
			return
		}
		ui.Column().Key("creative-panel").Style(st.Size(st.Fill), st.MinWidth(0), st.MinHeight(0), st.Overflow(st.Clip)).Children(func() {
			if p == nil {
				ui.Dynamic(func() {
					kit.Result(c, kit.ResultProps{Icon: icons.Cards, Title: i18n.T(c, "creative_project")}).Style(st.Grow(1), st.Justify(st.Center))
				})
				return
			}
			t := p.active
			if t == nil {
				type startState struct{ loading, failed, offline, missing bool }
				start := ui.NewMemo(func() startState {
					w.watch()
					if p.listing || p.restoring {
						return startState{loading: true}
					}
					if p.panelOffline || p.listFailed || p.panelReadFailed || !p.loaded {
						return startState{failed: true, offline: p.panelOffline}
					}
					return startState{missing: p.lastPanel != ""}
				})
				ui.Dynamic(func() {
					status := start.Get()
					ui.Column().Key("start").Style(st.Size(st.Fill), st.Justify(st.Center), st.Align(st.Center), st.Gap(12)).Children(func() {
						switch {
						case status.loading:
							kit.Loader(c, 24)
						case status.failed:
							ui.Text(i18n.T(c, "creative_failed")).Style(st.FontSize(kit.RowFont))
							kit.SecondaryIcon(c, icons.RotateCw, i18n.T(c, "refresh")).Key("retry").Disabled(status.offline).OnClick(p.action(p.retryPanel))
						case status.missing:
							// The list may be temporarily incomplete. Keep the saved ID and
							// require an explicit choice before switching to another board.
							ui.Text(i18n.T(c, "creative_failed")).Style(st.FontSize(kit.RowFont))
							kit.SecondaryIcon(c, icons.RotateCw, i18n.T(c, "refresh")).Key("retry").OnClick(p.action(p.retryPanel))
							kit.MenuButton(c, "creative-switch", func(b ui.Element) {
								kit.InspectorLabel(c, b).Label(i18n.T(c, "creative_open")).Children(func() {
									ui.Text(i18n.T(c, "creative_open")).Style(st.FontSize(kit.RowFont))
								})
							}, func(m *kit.Menu) { p.panelChoices(c, m) })
						default:
							ui.Text(i18n.T(c, "creative_open")).Style(st.FontSize(kit.RowFont))
							kit.SecondaryIcon(c, icons.Plus, i18n.T(c, "creative_new")).Key("new").OnClick(p.action(func() { p.blank(c) }))
							kit.SecondaryIcon(c, icons.RotateCw, i18n.T(c, "refresh")).Key("refresh").OnClick(p.action(p.retryPanel))
						}
					})
				})
				return
			}
			ui.Dynamic(func() { p.panelHeader(c, t) })
			if t.deleting || (t.loading && t.canvas.Revision == 0) {
				kit.Loader(c, 24)
				return
			}
			w.boardBody(c, p, t)
			ui.Dynamic(func() { p.panelTools(c, t) })
		})
		w.dialogs(c)
	})
}

func (w *workspace) boardBody(c *ui.Context, p *projectState, t *canvasTab) {
	body := ui.Column().Key("canvas-body").Style(st.Width(st.Fill), st.Grow(1), st.MinHeight(0), st.Overflow(st.Clip))
	size := body.Size()
	body.Children(func() {
		w.surface(c, p, t)
		showHint := ui.NewMemo(func() bool {
			w.watch()
			return len(t.canvas.Nodes) == 0 && t.inline == nil && !t.recovery.blocked() && !t.autosave.failed && size.Get().Height > 130
		})
		ui.Dynamic(func() {
			if !showHint.Get() {
				return
			}
			ui.Column().Key("canvas-hint").Style(st.Position(st.Absolute), st.Left(0), st.Right(0), st.Top(0), st.Bottom(0)).IgnoreInput(true).Style(st.Justify(st.Center), st.Align(st.Center)).Children(func() {
				ui.Text(i18n.T(c, "creative_empty_hint")).Style(st.FontSize(kit.RowFont), st.TextColor(theme.Of(c).SecondaryInk()), st.Background(theme.Of(c).Background), st.Radius(8), st.Padding(6, 10), st.SingleLine(true), st.Ellipsis("…"))
			})
		})
	})
}

func (p *projectState) panelHeader(c *ui.Context, t *canvasTab) {
	ui.Row().Key("canvas-header").Style(st.Width(st.Fill), st.Height(54), st.PaddingX(kit.PanelInset), st.Align(st.Center), st.Gap(4)).Children(func() {
		ui.DynamicOn(func() *inlineEdit {
			p.watch()
			if d := t.inline; d != nil && d.node.ID == "" {
				return d
			}
			return nil
		}, func(d *inlineEdit) {
			if d != nil {
				t.inlineField(c, d, 165, 32)
			} else {
				kit.MenuButton(c, "creative-switch", func(b ui.Element) {
					kit.InspectorLabel(c, b).Label(func() string { p.watch(); return t.canvas.Name }).Style(st.MinWidth(0), st.Gap(5), st.Align(st.Center)).Children(func() {
						ui.Text(func() string { p.watch(); return t.canvas.Name }).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Ellipsis("…"), st.MinWidth(0))
						ui.Icon(icons.ChevronDown).Style(st.FontSize(14), st.Shrink(0))
					})
				}, func(m *kit.Menu) { p.panelChoices(c, m) })
			}
		})
		ui.Box().Style(st.Grow(1))
		p.renderReferenceDrag(c, p, t)
		kit.IconButton(c, icons.Maximize, i18n.T(c, "creative_space"), 28, false).Key("expand").OnClick(p.action(func() { p.chosen = p.scope; p.app.Navigate(PageID) }))
		kit.MenuButton(c, "creative-actions", func(b ui.Element) { kit.IconLook(c, b, art.Ellipsis, i18n.T(c, "more"), "", 28, false) }, func(m *kit.Menu) {
			if m.Item(i18n.T(c, "workspace_rename")).Icon(icons.Pencil).Chosen() {
				defer p.publish()
				t.beginInline("", false)
			}
			if m.Item(i18n.T(c, "menu_save")).Disabled(t.saving || t.loading || !t.dirty() || t.recovery.blocked()).Chosen() {
				defer p.publish()
				p.save(c, t)
			}
			if m.Item(i18n.T(c, "refresh")).Icon(icons.RotateCw).Disabled(p.listing).Chosen() {
				defer p.publish()
				p.previews.refresh()
				p.refresh()
			}
			m.Separator()
			if m.Item(i18n.T(c, "creative_paste_image")).Icon(icons.Picture).Disabled(t.importing || p.services.ImportFile == nil || t.recovery.blocked()).Chosen() {
				defer p.publish()
				p.pasteImage(c, t)
			}
			if m.Item(i18n.T(c, "creative_dock")).Icon(art.Columns).Chosen() {
				defer p.publish()
				p.app.PanelOpen = false
				p.dock(c, p)
			}
			m.Separator()
			p.boardActions(c, t, m)
		})
	})
}

func (p *projectState) panelTools(c *ui.Context, t *canvasTab) {
	ui.Row().Key("canvas-tools").Style(st.AlignSelf(st.Center), st.Margin(6, 0, 12, 0), st.Padding(4, 6), st.Radius(12), st.Background(theme.Of(c).Secondary), st.Align(st.Center), st.Gap(3)).Children(func() {
		text := kit.Ghost(c, i18n.T(c, "creative_text"), false).Key("text").Style(st.Size(28, 28), st.Align(st.Center), st.Justify(st.Center)).Disabled(func() bool { p.watch(); return t.importing }).Children(func() { ui.Text("T").Style(st.FontSize(16)) }).OnClick(p.action(func() { p.insert(c, t, "text") }))
		kit.Tooltip(c, text, i18n.T(c, "creative_text"))
		p.importToolbar(c, p, t)
		t.groupAction(c, p)
		p.selectionMenu(c, t)
		ui.Box().Key("rule").Style(st.Width(1), st.Height(16), st.Margin(0, 4), st.Background(theme.Of(c).Separator()))
		kit.IconButton(c, icons.Undo, i18n.T(c, "menu_undo"), 28, false).Key("undo").Disabled(func() bool { p.watch(); return len(t.undo) == 0 }).OnClick(p.action(t.undoLast))
		kit.IconButton(c, art.Redo, i18n.T(c, "menu_redo"), 28, false).Key("redo").Disabled(func() bool { p.watch(); return !t.canRedo() }).OnClick(p.action(func() { t.redoChange() }))
		kit.IconButton(c, icons.Grid2, i18n.T(c, "creative_arrange"), 28, false).Key("arrange").Disabled(func() bool { p.watch(); return len(t.canvas.Nodes) < 2 }).OnClick(p.action(t.arrange))
		kit.IconButton(c, icons.Scan, i18n.T(c, "creative_fit"), 28, false).Key("fit").OnClick(t.editor.fit)
	})
}

func (w *workspace) renderPanelTab(c *ui.Context, tab native.PanelTab) {
	// The panel publishes tab changes independently of the shell's sync cycle.
	// Bind the requested project before mounting its retained editor.
	if w.visible == nil || !w.visible() {
		if key, _ := w.panelProject(tab); w.current == nil || w.current.scope != key {
			w.sync()
		}
		if w.current != nil && tab.ID != "" && w.current.scope.panelTab().ID != tab.ID {
			return
		}
	}
	ui.OnCleanup(func() {
		if w.ctx.Err() == nil && w.app.Panel.Active.Kind != panelKind {
			w.app.Notify()
		}
	})
	w.renderPanel(c)
}
