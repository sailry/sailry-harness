package desktop

import (
	"fmt"
	"slices"
	"strconv"

	st "github.com/egoist/mygo/style"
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
		HeaderKey:     fmt.Sprintf("creative/%p/%p", w, p),
		PreferenceKey: string(PageID), MinDetailsWidth: 220, DefaultDetailsWidth: 280,
		Title: func(c *ui.Context) {
			ui.Text(i18n.T(c, "creative_space")).Style(st.FontSize(kit.RowFont), st.SingleLine(true))
		},
		DetailsLabel:  "creative_canvases",
		DetailsHeader: func(c *ui.Context) { w.listHeader(c, false) },
		Details:       func(c *ui.Context) { w.list(c, false) },
	}
	if p == nil {
		return s
	}
	s.Close = func(*ui.Context) { p.closeTab(p.active); w.publish() }
	if len(p.tabs) > 0 {
		s.Tabs = p.renderTabs
	}
	if t := p.active; t != nil && !t.deleting && (t.canvas.Revision != 0 || t.dirty()) {
		s.Header = func(c *ui.Context) {
			active := ui.NewMemo(func() *canvasTab {
				w.watch()
				return p.active
			})
			ui.Dynamic(func() {
				t := active.Get()
				if t == nil {
					return
				}
				if w.app.Page != native.ConversationPage {
					kit.IconButton(c, art.Columns, i18n.T(c, "creative_dock"), 28, false).Key("dock").OnClick(w.action(func() { w.dock(c, p) }))
				}
				kit.IconButton(c, icons.Pencil, i18n.T(c, "workspace_rename"), 28, false).Key("rename").OnClick(w.action(func() {
					t.beginInline("", false)
				}))
				kit.MenuButton(c, "creative-board-actions", func(b ui.Element) {
					kit.IconLook(c, b, art.Ellipsis, i18n.T(c, "more"), "", 28, false)
				}, func(m *kit.Menu) { p.boardActions(c, t, m) })
				kit.Secondary(c, i18n.T(c, "menu_save")).Key("save").Disabled(func() bool {
					w.watch()
					return t.saving || t.loading || !t.dirty() || t.recovery.blocked()
				}).OnClick(w.action(func() { p.save(c, t) }))
			})
		}
	}
	return s
}

func (p *projectState) renderTabs(c *ui.Context) {
	type strip struct {
		items    []kit.NavigationTab
		selected string
	}
	tabs := ui.NewMemoFunc(func() strip {
		p.watch()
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
		return strip{items, selected}
	}, func(a, b strip) bool { return a.selected == b.selected && slices.Equal(a.items, b.items) })
	ui.Dynamic(func() {
		s := tabs.Get()
		kit.NavigationTabs(c, s.items, kit.NavigationTabsProps{Selected: s.selected, MaxWidth: 180, CloseLabel: i18n.T(c, "close"),
			Select: func(id string) {
				if t := p.tab(id); t != nil {
					p.active = t
					p.publish()
				}
			},
			Close: func(id string) { p.closeTab(p.tab(id)); p.publish() },
		})
	})
}

func (w *workspace) listHeader(c *ui.Context, panel bool) {
	ui.Text(func() string {
		w.watch()
		if panel && w.current != nil {
			return w.current.name
		}
		return i18n.T(c, "creative_canvases")
	}).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.MinWidth(0), st.Grow(1))
	ui.Dynamic(func() {
		kit.IconButton(c, icons.RotateCw, i18n.T(c, "refresh"), 28, false).Key("refresh").Disabled(func() bool {
			w.watch()
			return w.current == nil || w.current.listing
		}).OnClick(w.action(func() {
			if p := w.current; p != nil {
				w.previews.refresh()
				p.refresh()
			}
		}))
		kit.IconButton(c, icons.Plus, i18n.T(c, "creative_new"), 28, false).Key("new").Disabled(func() bool {
			w.watch()
			return w.current == nil || w.current.restoring || !w.current.loaded
		}).OnClick(w.action(func() {
			if p := w.current; p != nil {
				p.blank(c)
			}
		}))
	})
}

func (w *workspace) projectSelect(c *ui.Context) {
	type projects struct {
		options  []kit.SelectOption
		keys     []scope
		selected string
	}
	data := ui.NewMemoFunc(func() projects {
		w.watch()
		w.app.Observe()
		if w.app.Data == nil {
			return projects{}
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
		return projects{options, keys, selected}
	}, func(a, b projects) bool {
		return a.selected == b.selected && slices.Equal(a.keys, b.keys) && slices.Equal(a.options, b.options)
	})
	ui.Dynamic(func() {
		d := data.Get()
		options, keys, selected := d.options, d.keys, d.selected
		if len(options) == 0 {
			return
		}
		choice := ui.NewSignal(selected)
		field := kit.SelectField(c, "project", choice, kit.SelectProps{Label: i18n.T(c, "reference_project"), Placeholder: i18n.T(c, "creative_project"), Options: options})
		field.Style(st.Width(st.Fill))
		ui.Watch(choice.Get, func(value, _ string) {
			if value == selected {
				return
			}
			i, err := strconv.Atoi(value)
			if err == nil && i >= 0 && i < len(keys) {
				w.chosen = keys[i]
				w.sync()
				w.publish()
			}
		})
	})
}

func (w *workspace) list(c *ui.Context, panel bool) {
	ui.Column().Key("creative-list").Style(st.Grow(1), st.Width(st.Fill), st.MinHeight(0), st.Padding(8, kit.PanelInset), st.Gap(8)).Children(func() {
		if !panel {
			w.projectSelect(c)
		}
		type listState struct {
			project                *projectState
			loading, failed, empty bool
		}
		status := ui.NewMemo(func() listState {
			w.watch()
			w.app.Observe()
			p := w.current
			if p == nil {
				return listState{}
			}
			if !p.loaded && (p.listing || p.restoring) {
				return listState{project: p, loading: true}
			}
			empty := len(p.summaries) == 0
			return listState{project: p, empty: empty, failed: empty && (p.listFailed || !p.loaded)}
		})
		ui.Dynamic(func() {
			state := status.Get()
			p := state.project
			switch {
			case p == nil:
				ui.Text(i18n.T(c, "creative_project")).Style(st.FontSize(kit.RowFont))
			case state.loading:
				kit.Loader(c, 24)
			case state.failed:
				ui.Text(i18n.T(c, "creative_failed")).Style(st.FontSize(kit.RowFont))
			case !state.empty:
				ui.ScrollView().Key(p).Style(st.Width(st.Fill), st.Grow(1), st.MinHeight(0), st.Gap(2)).Children(func() {
					type row struct {
						item   model.Summary
						name   string
						count  int
						active bool
					}
					rows := ui.NewMemoFunc(func() []row {
						p.watch()
						out := make([]row, len(p.summaries))
						for i, item := range p.summaries {
							name, count := item.Name, item.Count
							if t := p.tab(item.ID); t != nil && t.dirty() {
								name, count = t.canvas.Name, len(t.canvas.Nodes)
							}
							out[i] = row{item, name, count, p.active != nil && p.active.canvas.ID == item.ID}
						}
						return out
					}, slices.Equal)
					ui.For(rows.Get, func(r row) string { return r.item.ID }, func(r row) {
						badge := strconv.Itoa(r.count)
						kit.SidebarIconEntryTrailing(c, r.item.ID, r.name, r.active, false,
							func() { ui.Icon(icons.Cards).Style(st.FontSize(kit.IconFont)) },
							func() { kit.Tag(c, badge) },
							func() {
								defer w.publish()
								p.open(r.item)
								if panel {
									w.dock(c, p)
								}
							},
						).Label(r.name + ", " + badge)
					})
				})
			}
		})
	})
}

func (w *workspace) render(c *ui.Context) {
	ui.DynamicOn(w.boardKey, func(key boardKey) {
		p := key.project
		ui.Column().Key("creative-root").Style(st.Size(st.Fill), st.MinHeight(0), st.MinWidth(0), st.Overflow(st.Clip)).Children(func() {
			if p == nil || p.active == nil {
				ui.Dynamic(func() {
					title := i18n.T(c, "creative_project")
					var extra func()
					if p != nil {
						title = i18n.T(c, "creative_open")
						extra = func() {
							kit.SecondaryIcon(c, icons.Plus, i18n.T(c, "creative_new")).Key("start").OnClick(w.action(func() { p.blank(c) }))
						}
					}
					kit.Result(c, kit.ResultProps{Icon: icons.Cards, Title: title, Extra: extra}).Style(st.Grow(1), st.Justify(st.Center))
				})
				return
			}
			t := p.active
			if t.deleting || (t.canvas.Revision == 0 && t.loading) {
				kit.Loader(c, 28)
				return
			}
			ui.DynamicOn(func() *inlineEdit {
				w.watch()
				if d := t.inline; d != nil && d.node.ID == "" {
					return d
				}
				return nil
			}, func(d *inlineEdit) {
				if d != nil {
					t.inlineField(c, d, 260, 32)
				}
			})
			p.toolbar(c, t)

			w.boardBody(c, p, t)
		})
		w.dialogs(c)
	})
}

func (w *workspace) surface(c *ui.Context, p *projectState, t *canvasTab) {
	t.editor.tab = t
	t.editor.preview = w.previews.image
	type recovery struct {
		deleted, remote, restored, failed, localError, busy bool
	}
	banner := ui.NewMemo(func() recovery {
		w.watch()
		r := t.recovery
		if !r.blocked() && !t.autosave.failed && !t.autosave.localError {
			return recovery{}
		}
		return recovery{r.deleted, r.remote != nil, r.restored, t.autosave.failed, t.autosave.localError, t.loading || t.saving}
	})
	ui.Dynamic(func() { banner.Get(); w.renderRecovery(c, p, t) })
	var before model.Canvas
	t.editor.beforeChange = func() { before = t.canvas.Clone() }
	w.importArea(c, p, t, func() {
		t.editor.render(c, &t.canvas, t.selected, func(id string) { t.selected = id }, func() { t.checkpoint(before) }, func(id string) { p.editNode(t, id) })
	})
}

func (p *projectState) toolbar(c *ui.Context, t *canvasTab) {
	ui.Dynamic(func() {
		ui.Row().Key("creative-tools").Style(st.Overflow(st.ScrollX), st.Width(st.Fill)).Scrollbars(false).Style(st.Padding(4, 8), st.Gap(4), st.Align(st.Center)).Children(func() {
			kit.SecondaryIcon(c, icons.FileText, i18n.T(c, "creative_text")).Key("text").Style(st.Shrink(0)).Disabled(func() bool { p.watch(); return t.importing }).OnClick(p.action(func() { p.insert(c, t, "text") }))
			t.groupAction(c, p)
			if p.workspace != nil {
				p.importToolbar(c, p, t)
				p.renderReferenceDrag(c, p, t)
			}
			kit.IconButton(c, icons.Pencil, i18n.T(c, "creative_edit"), 28, false).Key("edit").Disabled(func() bool { p.watch(); return t.selected == "" }).OnClick(p.action(func() { p.editNode(t, t.selected) }))
			p.selectionMenu(c, t)
			removable := ui.NewMemo(func() bool { p.watch(); n := t.node(t.selected); return n != nil && n.Kind != "frame" })
			ui.Dynamic(func() {
				if !removable.Get() {
					return
				}
				kit.IconButton(c, icons.Trash, i18n.T(c, "creative_remove"), 28, false).Key("remove").OnClick(p.action(func() { t.removeNode(t.selected) }))
			})
			kit.IconButton(c, icons.Undo, i18n.T(c, "menu_undo"), 28, false).Key("undo").Disabled(func() bool { p.watch(); return len(t.undo) == 0 }).OnClick(p.action(t.undoLast))
			kit.IconButton(c, art.Redo, i18n.T(c, "menu_redo"), 28, false).Key("redo").Disabled(func() bool { p.watch(); return !t.canRedo() }).OnClick(p.action(func() { t.redoChange() }))
			kit.IconButton(c, icons.Grid2, i18n.T(c, "creative_arrange"), 28, false).Key("arrange").Disabled(func() bool { p.watch(); return len(t.canvas.Nodes) < 2 }).OnClick(p.action(t.arrange))
			kit.IconButton(c, icons.Maximize, i18n.T(c, "creative_fit"), 28, false).Key("fit").OnClick(t.editor.fit)
			ui.Text(i18n.T(c, "creative_selection_hint")).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(0))
		})
	})
}
