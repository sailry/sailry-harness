package sidebar

import (
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *State) attachSectionRowMenu(el ui.Element, entries []SessionMenuEntry) {
	if len(entries) == 0 {
		return
	}
	el.ContextMenu(func(m *ui.Menu) {
		for i, entry := range entries {
			if entry.Danger && i > 0 && !entries[i-1].Danger {
				m.Separator()
			}
			m.Item(entry.Label).Disabled(entry.Run == nil).OnClick(func() { entry.Run(); s.changed() })
		}
	})
}

func (s *State) sectionRow(c *ui.Context, sectionKey string, row SectionRow, nested bool) {
	itemKey := sectionKey + "/" + row.Key
	var leading, trailing func()
	if row.Leading != nil {
		leading = func() { row.Leading(c) }
	}
	if row.Trailing != nil {
		trailing = func() { row.Trailing(c) }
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
		el := kit.SidebarDetailEntryTrailing(c, itemKey, row.Title, "", row.Selected, false, leading, trailing, func() {
			if row.Open != nil {
				row.Open()
				s.changed()
			}
		})
		el.Style(st.Height(kit.SidebarParentHeight), st.Gap(9))
		if row.Description != "" {
			el.Description(row.Description)
		}
		if row.Drag != nil {
			el.Drag(*row.Drag)
			kit.DragChip(c, el, row.Title)
		}
		s.attachSectionRowMenu(el, row.Menu)
		return
	}
	if !row.Collapsible {
		if row.OnRename != nil && s.secRenameKey == itemKey {
			b := ui.Row().Key(itemKey)
			kit.SidebarRowLook(c, b, row.Selected, row.Running, true, treeIndent)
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
					if save && next != "" && next != row.Title {
						row.OnRename(next)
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
		kit.SidebarRowLook(c, b, row.Selected, row.Running, false, treeIndent)
		b.Style(st.Height(rowHeight))
		if row.Open != nil {
			b.OnClick(func() { row.Open(); s.changed() })
		}
		rename := func() {
			if row.OnRename != nil {
				s.secRenameKey, s.secRenameText = itemKey, row.Title
				s.changed()
			}
		}
		if row.MenuBuilder != nil {
			b.ContextMenu(func(m *ui.Menu) {
				row.MenuBuilder(c, m, SectionRowActions{StartRename: rename, ConfirmDelete: func(title string, run func()) { s.confirmSectionDelete(c, title, run) }})
			})
		} else {
			s.attachSectionRowMenu(b, row.Menu)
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
			name = sessionTitle(c, row.Title, func() bool { return row.Selected })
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
			if row.Open != nil && !row.Selected {
				b.OnClick(func() { row.Open(); s.changed() })
			}
		}
		hover := ui.NewSignal(false)
		b.OnHover(hover.Set).Label(row.Title).Description(row.Description).Style(st.Height(kit.SidebarParentHeight), st.PaddingX(8), st.Gap(9), st.Cursor(st.CursorPointer), st.Dynamic(func() st.Attr {
			p := theme.Of(c)
			ink := p.BodyInk()
			if row.Selected {
				ink = p.SidebarAccentForeground
			}
			return st.Of(st.Radius(p.Radius), st.Background(p.SidebarItem(row.Selected, false)), st.Hover(st.Background(p.SidebarItem(row.Selected, true))), st.TextColor(ink))
		}))
		if row.Selected {
			b.AccessSelected(true)
		}
		s.attachSectionRowMenu(b, row.Menu)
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
					row.Add()
					s.changed()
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
					key := itemKey + "/children"
					limit := len(row.Children)
					more := row.ChildLimit > 0 && limit > row.ChildLimit
					if more && !s.more[key] {
						limit = row.ChildLimit
					}
					for _, child := range row.Children[:limit] {
						s.sectionRow(c, itemKey, child, true)
					}
					if more {
						s.moreButton(c, key, treeIndent)
					}
				})
			})
		}
	})
}
