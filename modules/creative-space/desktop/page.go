//go:build !mygo1

package desktop

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	art "github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func (w *workspace) slots() native.WorkspaceSlots {
	p := w.current
	s := native.WorkspaceSlots{
		PreferenceKey: string(PageID), MinDetailsWidth: 220, DefaultDetailsWidth: 280,
		Title:         func(c *ui.Context) { ui.Text(c, i18n.T(c, "creative_space")).FontSize(kit.RowFont).SingleLine() },
		DetailsLabel:  "creative_canvases",
		DetailsHeader: func(c *ui.Context) { w.listHeader(c, false) },
		Details:       func(c *ui.Context) { w.list(c, false) },
	}
	if p == nil {
		return s
	}
	s.Close = func(*ui.Context) { p.closeTab(p.active) }
	if len(p.tabs) > 0 {
		s.Tabs = p.renderTabs
	}
	if t := p.active; t != nil && !t.deleting && (t.canvas.Revision != 0 || t.dirty()) {
		s.Header = func(c *ui.Context) {
			if w.app.Page != native.ConversationPage {
				kit.IconButton(c.Key("dock"), art.Columns, i18n.T(c, "creative_dock"), 28, false).OnClick(func() { w.dock(c, p) })
			}
			kit.IconButton(c.Key("rename"), icons.Pencil, i18n.T(c, "workspace_rename"), 28, false).OnClick(func() {
				t.beginInline("", false)
			})
			kit.MenuButton(c.Key("more"), "creative-board-actions", func(b ui.Element) {
				kit.IconLook(c, b, art.Ellipsis, i18n.T(c, "more"), "", 28, false)
			}, func(m *kit.Menu) { p.boardActions(c, t, m) })
			kit.Secondary(c.Key("save"), i18n.T(c, "menu_save")).Disabled(t.saving || t.loading || !t.dirty() || t.recovery.blocked()).OnClick(func() { p.save(c, t) })
		}
	}
	return s
}

func (p *projectState) renderTabs(c *ui.Context) {
	var items []kit.NavigationTab
	selected := ""
	for _, t := range p.tabs {
		item := kit.NavigationTab{ID: t.canvas.ID, Label: t.canvas.Name, Icon: icons.Cards, Closable: true,
			CloseDisabled: t.saving || t.deleting || t.importing, Loading: t.loading || t.saving || t.deleting}
		if t.dirty() {
			item.Dot = kit.DotInfo
		}
		if t == p.active {
			selected = item.ID
		}
		items = append(items, item)
	}
	kit.NavigationTabs(c, items, kit.NavigationTabsProps{Selected: selected, MaxWidth: 180, CloseLabel: i18n.T(c, "close"),
		Select: func(id string) {
			if t := p.tab(id); t != nil {
				p.active = t
			}
		},
		Close: func(id string) { p.closeTab(p.tab(id)) },
	})
}

func (w *workspace) listHeader(c *ui.Context, panel bool) {
	p := w.current
	title := i18n.T(c, "creative_canvases")
	if panel && p != nil {
		title = p.name
	}
	ui.Text(c, title).FontSize(kit.RowFont).SingleLine().MinWidth(0).Grow(1)
	kit.IconButton(c.Key("refresh"), icons.RotateCw, i18n.T(c, "refresh"), 28, false).Disabled(p == nil || p.listing).OnClick(func() { w.previews.refresh(); p.refresh() })
	kit.IconButton(c.Key("new"), icons.Plus, i18n.T(c, "creative_new"), 28, false).Disabled(p == nil || p.restoring || !p.loaded).OnClick(func() {
		p.blank(c)
	})
}

func (w *workspace) projectSelect(c *ui.Context) {
	if w.app.Data == nil {
		return
	}
	var options []kit.SelectOption
	var keys []scope
	selected := ""
	for _, project := range w.app.Data.Projects {
		key := projectScope(project.Host, project.ID, w.services.Node)
		if key.project == "" {
			continue
		}
		value := strconv.Itoa(len(keys))
		keys = append(keys, key)
		if w.current != nil && key == w.current.scope {
			selected = value
		}
		options = append(options, kit.SelectOption{Value: value, Label: project.Name, Disabled: project.Offline})
	}
	if len(options) == 0 {
		return
	}
	field, changed := kit.SelectField(c, "project", &selected, kit.SelectProps{Label: i18n.T(c, "reference_project"), Placeholder: i18n.T(c, "creative_project"), Options: options})
	field.FillWidth()
	if changed {
		i, err := strconv.Atoi(selected)
		if err == nil && i >= 0 && i < len(keys) {
			w.chosen = keys[i]
			w.sync()
		}
	}
}

func (w *workspace) list(c *ui.Context, panel bool) {
	ui.Column(c.Key("creative-list")).Grow(1).FillWidth().MinHeight(0).Padding(8, kit.PanelInset).Gap(8).Children(func() {
		if !panel {
			w.projectSelect(c)
		}
		p := w.current
		if p == nil {
			ui.Text(c, i18n.T(c, "creative_project")).FontSize(kit.RowFont)
			return
		}
		if !p.loaded && (p.listing || p.restoring) {
			kit.Loader(c, 24)
			return
		}
		if len(p.summaries) == 0 {
			if p.listFailed || !p.loaded {
				ui.Text(c, i18n.T(c, "creative_failed")).FontSize(kit.RowFont)
			}
			return
		}
		ui.Scroll(c.Key(p)).FillWidth().Grow(1).MinHeight(0).Gap(2).Children(func() {
			for _, item := range p.summaries {
				name, count := item.Name, item.Count
				if t := p.tab(item.ID); t != nil && t.dirty() {
					name, count = t.canvas.Name, len(t.canvas.Nodes)
				}
				active := p.active != nil && p.active.canvas.ID == item.ID
				badge := strconv.Itoa(count)
				kit.SidebarIconEntryTrailing(c, item.ID, name, active, false,
					func() { ui.Icon(c, icons.Cards).FontSize(kit.IconFont) },
					func() { kit.Tag(c, badge) },
					func() {
						p.open(item)
						if panel {
							w.dock(c, p)
						}
					},
				).Label(name + ", " + badge)
			}
		})
	})
}

func (w *workspace) render(c *ui.Context) {
	p := w.current
	ui.Column(c.Key("creative-root")).Fill().MinHeight(0).MinWidth(0).Clip().Children(func() {
		if p == nil || p.active == nil {
			title := i18n.T(c, "creative_project")
			var extra func()
			if p != nil {
				title = i18n.T(c, "creative_open")
				extra = func() {
					kit.SecondaryIcon(c.Key("start"), icons.Plus, i18n.T(c, "creative_new")).OnClick(func() { p.blank(c) })
				}
			}
			kit.Result(c, kit.ResultProps{Icon: icons.Cards, Title: title, Extra: extra}).Grow(1).Justify(ui.Center)
			return
		}
		t := p.active
		if t.deleting || (t.canvas.Revision == 0 && t.loading) {
			kit.Loader(c, 28)
			return
		}
		if d := t.inline; d != nil && d.node.ID == "" {
			t.inlineField(c, d, 260, 32)
		}
		p.toolbar(c, t)
		w.boardBody(c, p, t)
	})
	if p != nil && p.picker != nil {
		p.renderProjectPicker(c)
	}
	if p != nil && p.dialog != nil {
		p.renderForm(c)
	}
}

func (w *workspace) surface(c *ui.Context, p *projectState, t *canvasTab) {
	w.previews.begin(w.ctx, w.services, p.scope, t.canvas.ID)
	t.editor.tab = t
	t.editor.preview = w.previews.image
	w.renderRecovery(c, p, t)
	var before model.Canvas
	t.editor.beforeChange = func() { before = t.canvas.Clone() }
	w.importArea(c, p, t, func() {
		t.editor.render(c.Key(t), &t.canvas, t.selected, func(id string) { t.selected = id }, func() { t.checkpoint(before) }, func(id string) { p.editNode(t, id) })
	})
}

func (p *projectState) toolbar(c *ui.Context, t *canvasTab) {
	ui.ScrollHorizontal(c.Key("creative-tools")).FillWidth().Scrollbars(false).Padding(4, 8).Gap(4).AlignItems(ui.Center).Children(func() {
		kit.SecondaryIcon(c.Key("text"), icons.FileText, i18n.T(c, "creative_text")).Shrink(0).Disabled(t.importing).OnClick(func() { p.insert(c, t, "text") })
		t.groupAction(c)
		if p.workspace != nil {
			p.importToolbar(c, p, t)
			p.renderReferenceDrag(c, p, t)
		}
		kit.IconButton(c.Key("edit"), icons.Pencil, i18n.T(c, "creative_edit"), 28, false).Disabled(t.selected == "").OnClick(func() { p.editNode(t, t.selected) })
		p.selectionMenu(c, t)
		if n := t.node(t.selected); n != nil && n.Kind != "frame" {
			kit.IconButton(c.Key("remove"), icons.Trash, i18n.T(c, "creative_remove"), 28, false).OnClick(func() { t.removeNode(t.selected) })
		}
		kit.IconButton(c.Key("undo"), icons.Undo, i18n.T(c, "menu_undo"), 28, false).Disabled(len(t.undo) == 0).OnClick(t.undoLast)
		kit.IconButton(c.Key("redo"), art.Redo, i18n.T(c, "menu_redo"), 28, false).Disabled(!t.canRedo()).OnClick(func() { t.redoChange() })
		kit.IconButton(c.Key("arrange"), icons.Grid2, i18n.T(c, "creative_arrange"), 28, false).Disabled(len(t.canvas.Nodes) < 2).OnClick(t.arrange)
		kit.IconButton(c.Key("fit"), icons.Maximize, i18n.T(c, "creative_fit"), 28, false).OnClick(t.editor.fit)
		ui.Text(c, i18n.T(c, "creative_selection_hint")).FontSize(kit.RowFont).SingleLine().Shrink(0)
	})
}

func (w *workspace) binding() native.WindowBinding {
	return native.WindowBinding{Render: w.render, Slots: w.slots, Sync: w.sync, Close: w.close}
}
