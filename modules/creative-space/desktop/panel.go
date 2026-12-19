package desktop

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	art "github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func (s scope) panelTab() native.PanelTab {
	return native.PanelTab{Kind: panelKind, ID: s.node.String() + "/" + s.project}
}

// Opening a resource targets the focused conversation, not the owner of
// whichever tab is currently shown in the merged strip.
func (w *workspace) openPanel() {
	a := w.app
	if a.Page != native.ConversationPage || a.DemoOn() || a.Data == nil || a.Sidebar == nil {
		return
	}
	owner := a.PanelOwner()
	if owner == "" || owner != a.Sidebar.Selected {
		return
	}
	pr := a.Data.ProjectHolding(a.SelectedConversation())
	if pr == nil || pr.Offline {
		return
	}
	key := projectScope(pr.Host, pr.ID, w.services.Node)
	if key.project == "" {
		return
	}
	tab := key.panelTab()
	for _, existing := range a.Panel.Tabs {
		if existing.Kind != panelKind || existing.ID != "" {
			continue
		}
		if legacy, _ := w.panelProject(existing); legacy == key {
			tab = existing
			break
		}
	}
	a.ShowConversationTab(owner, tab)
	if p := w.current; p != nil && p.scope == key && p.active == nil && !p.listing {
		p.retryPanel()
	}
}

// A split can change focus without changing its active panel target. Never
// fall back to the focused conversation for a missing or stale project.
func (w *workspace) panelProject(tab native.PanelTab) (scope, string) {
	key, name, _ := w.panelBinding(tab)
	return key, name
}

func (w *workspace) panelBinding(tab native.PanelTab) (scope, string, bool) {
	a := w.app
	if tab.Kind != panelKind || a.Data == nil {
		return scope{}, "", false
	}
	if tab.ID != "" {
		host, id, ok := strings.Cut(tab.ID, "/")
		if !ok || id == "" {
			return scope{}, "", false
		}
		for _, pr := range a.Data.Projects {
			if pr.ID != id {
				continue
			}
			key := projectScope(pr.Host, id, w.services.Node)
			if key.node.String() == host {
				return key, pr.Name, pr.Offline
			}
		}
		return scope{}, "", false
	}
	// A legacy tab has only the shell's conversation identity.
	owner := a.PanelTabOwner(tab)
	if tab == a.Panel.Active {
		owner = a.PanelTarget().ID
	}
	if owner == "" {
		return scope{}, "", false
	}
	pr := a.Data.ProjectOf(owner)
	if a.Sidebar != nil && owner == a.Sidebar.Selected {
		pr = a.Data.ProjectHolding(a.SelectedConversation())
	}
	if pr != nil {
		return projectScope(pr.Host, pr.ID, w.services.Node), pr.Name, pr.Offline
	}
	return scope{}, "", false
}

func (p *projectState) retryPanel() {
	p.panelReadFailed = false
	p.refresh()
}

// Wait for local recovery and this project's list. Never create a board or
// substitute another one when a previously selected ID is missing.
func (p *projectState) resumePanel() {
	if p.restoring || p.panelOffline || p.dialog != nil {
		return
	}
	if t := p.active; t != nil {
		if t.canvas.Revision != 0 && !t.recovery.blocked() && !t.deleting {
			p.rememberPanel(t.canvas.ID)
		}
		return
	}
	if p.listing || !p.loaded || p.listFailed || p.panelReadFailed {
		return
	}
	for _, s := range p.summaries {
		if p.lastPanel == "" || p.lastPanel == s.ID {
			p.open(s)
			return
		}
	}
}

func (p *projectState) blank(c *ui.Context) {
	if p.current != p || p.dialog != nil || p.restoring || p.app.DemoOn() {
		return
	}
	used := make(map[string]bool)
	for _, s := range p.summaries {
		used[s.Name] = true
	}
	for _, tab := range p.tabs {
		used[tab.canvas.Name] = true
	}
	var name string
	for n := 1; ; n++ {
		name = i18n.T(c, "creative_blank", "number", strconv.Itoa(n))
		if !used[name] {
			break
		}
	}
	p.createCanvas(c, model.Canvas{ID: model.NewID(), Name: name})
}

func (w *workspace) renderPanel(c *ui.Context) {
	p := w.current
	if w.app.DemoOn() {
		return
	}
	// A docked editor already owns the surface, gestures and preview cache.
	if w.visible != nil && w.visible() {
		ui.Column(c.Key("creative-list-panel")).Fill().MinHeight(0).Children(func() {
			ui.Row(c.Key("actions")).FillWidth().Height(44).AlignItems(ui.Center).PaddingX(kit.PanelInset).Children(func() { w.listHeader(c, true) })
			w.list(c, true)
		})
		return
	}
	ui.Column(c.Key("creative-panel")).Fill().MinWidth(0).MinHeight(0).Clip().Children(func() {
		if p == nil {
			kit.Result(c, kit.ResultProps{Icon: icons.Cards, Title: i18n.T(c, "creative_project")}).Grow(1).Justify(ui.Center)
			return
		}
		t := p.active
		if t == nil {
			ui.Column(c.Key("start")).Fill().Justify(ui.Center).AlignItems(ui.Center).Gap(12).Children(func() {
				switch {
				case p.listing || p.restoring:
					kit.Loader(c, 24)
				case p.panelOffline || p.listFailed || p.panelReadFailed || !p.loaded:
					ui.Text(c, i18n.T(c, "creative_failed")).FontSize(kit.RowFont)
					kit.SecondaryIcon(c.Key("retry"), icons.RotateCw, i18n.T(c, "refresh")).Disabled(p.panelOffline).OnClick(p.retryPanel)
				case p.lastPanel != "":
					// The list may be temporarily incomplete. Keep the saved ID and
					// require an explicit choice before switching to another board.
					ui.Text(c, i18n.T(c, "creative_failed")).FontSize(kit.RowFont)
					kit.SecondaryIcon(c.Key("retry"), icons.RotateCw, i18n.T(c, "refresh")).OnClick(p.retryPanel)
					kit.MenuButton(c.Key("choose"), "creative-switch", func(b ui.Element) {
						kit.InspectorLabel(c, b).Label(i18n.T(c, "creative_open")).Children(func() {
							ui.Text(c, i18n.T(c, "creative_open")).FontSize(kit.RowFont)
						})
					}, func(m *kit.Menu) { p.panelChoices(c, m) })
				default:
					ui.Text(c, i18n.T(c, "creative_open")).FontSize(kit.RowFont)
					kit.SecondaryIcon(c.Key("new"), icons.Plus, i18n.T(c, "creative_new")).OnClick(func() { p.blank(c) })
					kit.SecondaryIcon(c.Key("refresh"), icons.RotateCw, i18n.T(c, "refresh")).OnClick(p.retryPanel)
				}
			})
			return
		}
		p.panelHeader(c, t)
		if t.deleting || (t.loading && t.canvas.Revision == 0) {
			kit.Loader(c, 24)
			return
		}
		w.boardBody(c, p, t)
		p.panelTools(c, t)
	})
	if p != nil && p.picker != nil {
		p.renderProjectPicker(c)
	}
	if p != nil && p.dialog != nil {
		p.renderForm(c)
	}
}

func (w *workspace) boardBody(c *ui.Context, p *projectState, t *canvasTab) {
	ui.Column(c.Key("canvas-body")).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
		w.surface(c, p, t)
		if len(t.canvas.Nodes) == 0 && t.inline == nil && !t.recovery.blocked() && !t.autosave.failed && t.editor.height > 130 {
			ui.Column(c.Key("canvas-hint")).Absolute().Left(0).Right(0).Top(0).Bottom(0).IgnoreInput(true).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T(c, "creative_empty_hint")).FontSize(kit.RowFont).TextColor(theme.Of(c).SecondaryInk()).Background(theme.Of(c).Background).Radius(8).Padding(6, 10).SingleLine().Ellipsis("…")
			})
		}
	})
}

func (p *projectState) panelChoices(c *ui.Context, m *kit.Menu) {
	if m.Item(i18n.T(c, "creative_new")).Icon(icons.Plus).Chosen() {
		p.blank(c)
	}
	if len(p.summaries) != 0 || len(p.tabs) != 0 {
		m.Separator()
	}
	for _, s := range p.summaries {
		name := s.Name
		if tab := p.tab(s.ID); tab != nil {
			name = tab.canvas.Name
		}
		if m.Item(name).Checked(p.active != nil && p.active.canvas.ID == s.ID).Chosen() {
			p.open(s)
		}
	}
	for _, tab := range p.tabs {
		if tab.canvas.Revision == 0 && m.Item(tab.canvas.Name).Checked(p.active == tab).Chosen() {
			p.active = tab
		}
	}
}

func (p *projectState) panelHeader(c *ui.Context, t *canvasTab) {
	ui.Row(c.Key("canvas-header")).FillWidth().Height(54).PaddingX(kit.PanelInset).AlignItems(ui.Center).Gap(4).Children(func() {
		if d := t.inline; d != nil && d.node.ID == "" {
			t.inlineField(c, d, 165, 32)
		} else {
			kit.MenuButton(c.Key("choose"), "creative-switch", func(b ui.Element) {
				kit.InspectorLabel(c, b).Label(t.canvas.Name).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, t.canvas.Name).FontSize(kit.RowFont).SingleLine().Ellipsis("…").MinWidth(0)
					ui.Icon(c, icons.ChevronDown).FontSize(14).Shrink(0)
				})
			}, func(m *kit.Menu) { p.panelChoices(c, m) })
		}
		ui.Box(c).Grow(1)
		p.renderReferenceDrag(c, p, t)
		kit.IconButton(c.Key("expand"), icons.Maximize, i18n.T(c, "creative_space"), 28, false).OnClick(func() { p.chosen = p.scope; p.app.Navigate(PageID) })
		kit.MenuButton(c.Key("more"), "creative-actions", func(b ui.Element) { kit.IconLook(c, b, art.Ellipsis, i18n.T(c, "more"), "", 28, false) }, func(m *kit.Menu) {
			if m.Item(i18n.T(c, "workspace_rename")).Icon(icons.Pencil).Chosen() {
				t.beginInline("", false)
			}
			if m.Item(i18n.T(c, "menu_save")).Disabled(t.saving || t.loading || !t.dirty() || t.recovery.blocked()).Chosen() {
				p.save(c, t)
			}
			if m.Item(i18n.T(c, "refresh")).Icon(icons.RotateCw).Disabled(p.listing).Chosen() {
				p.previews.refresh()
				p.refresh()
			}
			m.Separator()
			if m.Item(i18n.T(c, "creative_paste_image")).Icon(icons.Picture).Disabled(t.importing || p.services.ImportFile == nil || t.recovery.blocked()).Chosen() {
				p.pasteImage(c, t)
			}
			if m.Item(i18n.T(c, "creative_dock")).Icon(art.Columns).Chosen() {
				p.app.PanelOpen = false
				p.dock(c, p)
			}
			m.Separator()
			p.boardActions(c, t, m)
		})
	})
}

func (p *projectState) panelTools(c *ui.Context, t *canvasTab) {
	ui.Row(c.Key("canvas-tools")).AlignSelf(ui.Center).Margin(6, 0, 12, 0).Padding(4, 6).Radius(12).Background(theme.Of(c).Secondary).AlignItems(ui.Center).Gap(3).Children(func() {
		text := kit.Ghost(c.Key("text"), i18n.T(c, "creative_text"), false).Size(28, 28).AlignItems(ui.Center).Justify(ui.Center).Disabled(t.importing).Children(func() { ui.Text(c, "T").FontSize(16) }).OnClick(func() { p.insert(c, t, "text") })
		kit.Tooltip(c, text, i18n.T(c, "creative_text"))
		p.importToolbar(c, p, t)
		t.groupAction(c)
		p.selectionMenu(c, t)
		ui.Box(c.Key("rule")).Width(1).Height(16).Margin(0, 4).Background(theme.Of(c).Separator())
		kit.IconButton(c.Key("undo"), icons.Undo, i18n.T(c, "menu_undo"), 28, false).Disabled(len(t.undo) == 0).OnClick(t.undoLast)
		kit.IconButton(c.Key("redo"), art.Redo, i18n.T(c, "menu_redo"), 28, false).Disabled(!t.canRedo()).OnClick(func() { t.redoChange() })
		kit.IconButton(c.Key("arrange"), icons.Grid2, i18n.T(c, "creative_arrange"), 28, false).Disabled(len(t.canvas.Nodes) < 2).OnClick(t.arrange)
		kit.IconButton(c.Key("fit"), icons.Scan, i18n.T(c, "creative_fit"), 28, false).OnClick(t.editor.fit)
	})
}
