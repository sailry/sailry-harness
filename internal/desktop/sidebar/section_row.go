package sidebar

import (
	"slices"
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Each list owns its lookup so reordering or replacing a provider snapshot
// never leaves a retained button bound to its old position or callbacks.
func (s *State) sectionRows(c *ui.Context, parent string, nested bool, source func() ([]SectionRow, int)) {
	key, indent := parent, float32(8)
	if nested {
		key, indent = parent+"/children", treeIndent
	}
	type page struct{ more, expanded bool }
	type list struct {
		keys []string
		rows map[string]SectionRow
		page page
	}
	items := ui.NewMemoFunc(func() list {
		rows, limit := source()
		p := page{limit > 0 && len(rows) > limit, s.more[key]}
		if p.more && !p.expanded {
			rows = rows[:limit]
		}
		out := list{keys: make([]string, len(rows)), rows: make(map[string]SectionRow, len(rows)), page: p}
		for i, row := range rows {
			out.keys[i], out.rows[row.Key] = row.Key, row
		}
		return out
	}, nil)
	order := ui.NewMemoFunc(func() []string { return items.Get().keys }, slices.Equal[[]string])
	ui.For(order.Get, func(k string) string { return k }, func(id string) {
		current := func() SectionRow { return items.Get().rows[id] }
		itemKey := parent + "/" + id
		type shape struct {
			title, addLabel                        string
			collapsible, children, editing, active bool
			open, add, menu, builder, rename       bool
			leading, trailing, drag                bool
			target                                 panes.Target
			node                                   string
			opaque                                 *panes.Drag
		}
		ui.DynamicOn(func() shape {
			r := current()
			v := shape{title: r.Title, addLabel: r.AddLabel, collapsible: r.Collapsible, children: len(r.Children) > 0,
				editing: s.secRenameKey == itemKey, active: r.Running, open: r.Open != nil, add: r.Add != nil,
				menu: len(r.Menu) > 0, builder: r.MenuBuilder != nil, rename: r.OnRename != nil,
				leading: r.Leading != nil, trailing: r.Trailing != nil}
			// Only nested session buttons use running ink. A background status
			// change must not replace a parent or commit the focused input.
			v.active = v.active && nested && !v.collapsible && !v.editing
			if v.editing {
				v.trailing = false
			}
			if d := r.Drag; d != nil {
				v.drag, v.target, v.node = true, d.Target, d.Node
				if d.Open != nil || d.TabKey != nil {
					v.opaque = d
				}
			}
			return v
		}, func(shape) {
			// Only the shape mounts the button. Selection, slots and handlers
			// below read the live item instead of capturing this snapshot.
			if row, ok := items.Peek().rows[id]; ok {
				s.sectionRow(c, parent, row, nested, current)
			}
		})
	})
	ui.DynamicOn(func() page { return items.Get().page }, func(p page) {
		if p.more {
			s.moreButton(c, key, indent)
		}
	})
}

func (s *State) attachSectionRowMenu(el ui.Element, current func() SectionRow) {
	el.ContextMenu(func(m *ui.Menu) {
		entries := current().Menu
		for i, entry := range entries {
			if entry.Danger && i > 0 && !entries[i-1].Danger {
				m.Separator()
			}
			m.Item(entry.Label).Disabled(entry.Run == nil).OnClick(func() { entry.Run(); s.changed() })
		}
	})
}

func (s *State) sectionRow(c *ui.Context, sectionKey string, row SectionRow, nested bool, current func() SectionRow) {
	itemKey := sectionKey + "/" + row.Key
	selected := ui.NewMemo(func() bool { return current().Selected })
	description := func() string { return current().Description }
	selection := func(b ui.Element) {
		b.AccessSelected(selected.Get).Style(st.Dynamic(func() st.Attr {
			p := theme.Of(c)
			return st.When(selected.Get(), st.Background(p.SidebarItem(true, false)), st.TextColor(p.SidebarAccentForeground), st.Hover(st.Background(p.SidebarItem(true, true)), st.TextColor(p.SidebarAccentForeground)))
		}))
	}
	// Providers can change an avatar or status without changing any text.
	// Track their opaque render callbacks inside the slot, not the whole list.
	var leading, trailing func()
	if row.Leading != nil {
		leading = func() {
			// Only deduplicate provider snapshots. Reads inside draw (theme,
			// animation, etc.) remain dependencies of the dynamic slot.
			type icon struct {
				key  string
				draw func(*ui.Context)
			}
			slot := ui.NewMemoFunc(func() icon {
				r := current()
				return icon{r.LeadingKey, r.Leading}
			}, func(a, b icon) bool { return a.key != "" && a.key == b.key })
			ui.Dynamic(func() {
				if draw := slot.Get().draw; draw != nil {
					draw(c)
				}
			})
		}
	}
	if row.Trailing != nil {
		trailing = func() {
			ui.Dynamic(func() {
				if draw := current().Trailing; draw != nil {
					draw(c)
				}
			})
		}
	}
	menu := func(b ui.Element) {
		if len(row.Menu) != 0 {
			s.attachSectionRowMenu(b, current)
		}
	}
	activate := func() {
		if open := current().Open; open != nil {
			open()
			s.changed()
		}
	}
	content := func(b ui.Element, body func()) {
		if row.Drag != nil {
			b.Drag(*row.Drag)
			kit.DragChip(c, b, row.Title, body)
		} else {
			b.Children(body)
		}
	}
	if !row.Collapsible && !nested {
		el := kit.SidebarDetailEntryTrailing(c, itemKey, row.Title, "", false, false, leading, trailing, activate)
		el.Style(st.Height(kit.SidebarParentHeight), st.Gap(9)).Description(description)
		selection(el)
		if row.Drag != nil {
			el.Drag(*row.Drag)
			kit.DragChip(c, el, row.Title)
		}
		menu(el)
		return
	}
	if !row.Collapsible {
		if row.OnRename != nil && s.secRenameKey == itemKey {
			b := ui.Row().Key(itemKey)
			kit.SidebarRowLook(c, b, false, row.Running, true, treeIndent)
			selection(b)
			b.Style(st.Height(rowHeight), st.Align(st.Center)).Children(func() {
				if leading != nil {
					leading()
				}
				value := ui.NewSignal(s.secRenameText)
				finish := func(save bool) {
					if s.secRenameKey != itemKey {
						return
					}
					s.secRenameKey = ""
					next := strings.TrimSpace(value.Peek())
					if rename := current().OnRename; save && next != "" && next != row.Title && rename != nil {
						rename(next)
					}
					s.changed()
				}
				in := ui.TextInputBase(value).OnChange(func() { s.secRenameText = value.Peek() }).OnSubmit(func() { finish(true) })
				in.Key("sec-rename").Style(st.Grow(1), st.Shrink(1), st.MinWidth(0), st.FontSize(kit.RowFont)).FocusRing(false).Label(i18n.T(c, "workspace_rename")).AutoFocus().OnShortcut(0, ui.KeyEscape, func() { finish(false) }).OnFocusLeave(func() { finish(true) })
				kit.Level(c, in.Element, kit.RowFont, row.Title)
			})
			return
		}
		b := ui.ButtonBase().Key(itemKey).Label(row.Title)
		kit.SidebarRowLook(c, b, false, row.Running, false, treeIndent)
		selection(b)
		b.Style(st.Height(rowHeight)).Description(description)
		if row.Open != nil {
			b.OnClick(activate)
		}
		rename := func() {
			if row.OnRename != nil {
				s.secRenameKey, s.secRenameText = itemKey, row.Title
				s.changed()
			}
		}
		if row.MenuBuilder != nil {
			b.ContextMenu(func(m *ui.Menu) {
				if build := current().MenuBuilder; build != nil {
					build(c, m, SectionRowActions{StartRename: rename, ConfirmDelete: func(title string, run func()) { s.confirmSectionDelete(c, title, run) }})
				}
			})
		} else {
			menu(b)
		}
		var name ui.Element
		if row.OnRename != nil {
			b.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 && name.Valid() && name.Bounds().Contains(ev.Window) {
					rename()
				}
			})
		}
		content(b, func() {
			if leading != nil {
				leading()
			}
			name = sessionTitle(c, row.Title, selected.Get)
			if trailing != nil {
				trailing()
			}
		})
		return
	}
	muted := func() st.Color { return theme.Of(c).MutedForeground }
	open := s.sectionRowOpened("section-row/"+itemKey, row.DefaultOpen)
	hasChildren := len(row.Children) > 0
	ui.Column().Key(itemKey).Children(func() {
		var parts *ui.CollapsibleParts
		var b ui.Element
		if hasChildren {
			parts = ui.CollapsibleBase(open)
			b = parts.Trigger
		} else {
			b = ui.ButtonBase().Key("trigger")
			if row.Open != nil {
				b.OnClick(func() {
					if !selected.Get() {
						activate()
					}
				})
			}
		}
		hover := ui.NewSignal(false)
		b.OnHover(hover.Set).Label(row.Title).Description(description).Style(st.Height(kit.SidebarParentHeight), st.PaddingX(8), st.Gap(9), st.Cursor(st.CursorPointer), st.Dynamic(func() st.Attr {
			p := theme.Of(c)
			ink := p.BodyInk()
			active := selected.Get()
			if active {
				ink = p.SidebarAccentForeground
			}
			return st.Of(st.Radius(p.Radius), st.Background(p.SidebarItem(active, false)), st.Hover(st.Background(p.SidebarItem(active, true))), st.TextColor(ink))
		}))
		b.AccessSelected(selected.Get)
		menu(b)
		content(b, func() {
			if leading != nil {
				leading()
			}
			kit.Level(c, ui.Text(row.Title).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Ellipsis("…"), st.Grow(1), st.Shrink(1), st.MinWidth(0)), kit.RowFont, row.Title)
			ui.Show(hover, func() {
				if row.Add == nil {
					return
				}
				label := row.AddLabel
				if label == "" {
					label = i18n.T(c, "workspace_new_session")
				}
				kit.IconButton(c, icons.Plus, label, 20, false).Key("add").Style(st.TextColor(muted)).OnClick(func() {
					if hasChildren {
						open.Set(true)
					}
					if add := current().Add; add != nil {
						add()
						s.changed()
					}
				})
			}, func() {
				if trailing != nil {
					trailing()
				}
			})
			arrow := ui.Icon(icons.ChevronDown).Style(st.FontSize(14), st.Shrink(0), st.TextColor(muted), st.Rotate(-90))
			if hasChildren {
				arrow.Style(st.When(open, st.Rotate(0))).Label(func() string {
					if open.Get() {
						return i18n.T(c, "workspace_collapse")
					}
					return i18n.T(c, "workspace_expand")
				})
			} else {
				arrow.Style(st.Opacity(.32)).PassThrough(true)
			}
		})
		if hasChildren {
			parts.Panel(func(ui.Element) {
				kit.SidebarTree(c, func() {
					s.sectionRows(c, itemKey, true, func() ([]SectionRow, int) {
						r := current()
						return r.Children, r.ChildLimit
					})
				})
			})
		}
	})
}
