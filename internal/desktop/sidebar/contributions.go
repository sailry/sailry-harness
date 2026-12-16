package sidebar

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Section is a group a native page adds to the sidebar, after Pinned and
// before the projects. Its rows open the page's own destinations; the shell
// shows that page after a row's Open.
type Section struct {
	// Top draws the rows without a header immediately below New session.
	Top      bool
	Key      string // unique among sections; also keys its folded state
	Title    string // localized
	AddLabel string // localized label of the header's "+"; with Add
	Add      func()
	// AddInPlace keeps the current page when Add opens a dialog there.
	// By default Add opens the contributing page.
	AddInPlace bool
	// AddMenu replaces the header action with a menu of window-local actions.
	AddMenu []SessionMenuEntry
	// HeaderActions renders optional controls before "+" in the section header.
	HeaderActions func(c *ui.Context, muted ui.Color)
	// Empty renders the section body when it has no rows.
	Empty func(*ui.Context)
	// Limit caps visible rows before a Show more / Show less toggle; 0 shows all.
	Limit int
	Rows  []SectionRow
}

// SectionRowActions gives a SectionRow's MenuBuilder access to inline rename
// and the sidebar's delete confirmation dialog.
type SectionRowActions struct {
	StartRename   func()
	ConfirmDelete func(title string, run func())
}

// SectionRow is one entry of a Section, drawn as a sidebar row.
type SectionRow struct {
	Key         string
	Title       string
	Description string              // accessible status of the parent row
	Detail      string              // optional 2nd-line preview when two-line mode is active
	Leading     func(c *ui.Context) // an icon or avatar
	Trailing    func(c *ui.Context) // a count or status, optional
	Selected    bool
	Running     bool
	Unread      bool
	Open        func()
	Menu        []SessionMenuEntry // optional right-click context menu
	MenuBuilder func(c *ui.Context, m *ui.Menu, actions SectionRowActions)
	OnRename    func(title string) // optional inline rename commit handler
	Collapsible bool               // renders as a collapsible parent row (like SidebarProjectRow)
	DefaultOpen bool               // initial expansion state when Collapsible is true
	AddLabel    string             // localized tooltip for the hover "+" button
	Add         func()             // optional hover "+" action beside the disclosure chevron
	Children    []SectionRow       // indented child rows shown when expanded
	ChildLimit  int                // caps visible child rows before Show more / Show less; 0 shows all
	Drag        *panes.Drag        // optional drag-to-split payload for workspace panes
}

// SessionMenuTarget describes the row that opened the native context menu.
type SessionMenuTarget struct {
	Node, Project, Session string
	Title, ProjectName     string
}

type SessionMenuEntry struct {
	Label  string
	Danger bool
	Run    func()
}

// NewSessionEntry is an item a native page adds to the New session button's
// menu. Entries of one Group sit together, apart from other groups.
type NewSessionEntry struct {
	Key   string
	Group string
	Icon  *ui.SVG
	Label string // localized
	Run   func()
}

func (s *State) sections(c *ui.Context, sections []Section, top bool) {
	for _, sec := range sections {
		if sec.Top != top {
			continue
		}
		key := "section/" + sec.Key
		rows := func() {
			if len(sec.Rows) == 0 && sec.Empty != nil {
				sec.Empty(c.Key(key))
				return
			}
			ui.Column(c.Key(key)).Gap(kit.SidebarRowGap).Children(func() {
				limit := len(sec.Rows)
				more := !top && sec.Limit > 0 && len(sec.Rows) > sec.Limit
				if more && !s.more[key] {
					limit = sec.Limit
				}
				for _, row := range sec.Rows[:limit] {
					s.sectionRow(c, key, row, false, top)
				}
				if more {
					s.moreButton(c, key, 8)
				}
			})
		}
		if top {
			// Keep a pair of workspace shortcuts visible when the groups below expand.
			visible := max(1, min(2, len(sec.Rows)))
			minHeight := float32(visible*kit.SidebarParentHeight + (visible-1)*kit.SidebarRowGap)
			sectionScroll := ui.Scroll(c.Key(key)).Shrink(1).MinHeight(minHeight).PaddingX(12)
			kit.FadeScrollEdges(sectionScroll)
			sectionScroll.Children(rows)
			continue
		}
		var plus *add
		if sec.Add != nil || len(sec.AddMenu) != 0 || sec.HeaderActions != nil {
			var extra func(ui.Color)
			if sec.HeaderActions != nil {
				fn := sec.HeaderActions
				extra = func(muted ui.Color) { fn(c, muted) }
			}
			plus = &add{label: sec.AddLabel, run: sec.Add, menu: sec.AddMenu, extra: extra, localized: true}
		}
		section(c, s, key, sec.Title, plus, rows)
	}
}

func (s *State) sectionRowOpened(key string, defaultOpen bool) *bool {
	if b, ok := s.open[key]; ok {
		return b
	}
	b := defaultOpen
	s.open[key] = &b
	return &b
}

func attachSectionRowMenu(el ui.Element, entries []SessionMenuEntry) {
	if len(entries) == 0 {
		return
	}
	el.ContextMenu(func(m *ui.Menu) {
		for i, entry := range entries {
			if entry.Danger && i > 0 && !entries[i-1].Danger {
				m.Separator()
			}
			if m.Item(entry.Label).Chosen() && entry.Run != nil {
				entry.Run()
			}
		}
	})
}

func (s *State) sectionRow(c *ui.Context, sectionKey string, row SectionRow, nested, top bool) {
	itemKey := sectionKey + "/" + row.Key
	var leading, trailing func()
	if row.Leading != nil {
		leadFn := row.Leading
		leading = func() { leadFn(c) }
	}
	if row.Trailing != nil {
		trailFn := row.Trailing
		trailing = func() { trailFn(c) }
	}
	if !row.Collapsible {
		openFn := row.Open
		if nested {
			editing := row.OnRename != nil && s.secRenameKey == itemKey
			var b ui.Element
			if editing {
				b = ui.Row(c.Key(itemKey))
			} else {
				b = ui.ButtonBase(c.Key(itemKey)).Label(row.Title)
			}
			text := kit.SidebarRowLook(c, b, row.Selected, row.Running, editing, treeIndent)
			b.Height(rowHeight)
			if !editing {
				if openFn != nil {
					b.OnClick(openFn)
				}
				if row.Drag != nil {
					b.Drag(*row.Drag)
					kit.DragChip(c, b, row.Title)
				}
				if row.MenuBuilder != nil {
					builder := row.MenuBuilder
					title := row.Title
					b.ContextMenu(func(m *ui.Menu) {
						builder(c, m, SectionRowActions{
							StartRename: func() {
								if row.OnRename == nil {
									return
								}
								s.secRenameKey = itemKey
								s.secRenameText = title
								s.secRenameFocus = true
								c.Invalidate()
							},
							ConfirmDelete: func(delTitle string, run func()) {
								s.confirmSectionDelete(c, delTitle, run)
							},
						})
					})
				} else {
					attachSectionRowMenu(b, row.Menu)
				}
			}
			b.TextColor(text).Children(func() {
				if leading != nil {
					leading()
				}
				if editing {
					commit := func() {
						next := strings.TrimSpace(s.secRenameText)
						s.secRenameKey = ""
						if next != "" && next != row.Title {
							row.OnRename(next)
						}
					}
					in := ui.TextInputBase(c.Key("sec-rename"), &s.secRenameText).Grow(1).Shrink(1).MinWidth(0).FontSize(kit.RowFont).
						TextColor(text).CaretColor(text).FocusRing(false).
						Label(i18n.T(c, "workspace_rename")).AutoFocus()
					kit.Level(c, in, kit.RowFont, row.Title)
					in.OnSubmit(commit)
					if in.Shortcut(0, ui.KeyEscape) {
						s.secRenameKey = ""
					}
					if in.FocusLeft() && s.secRenameKey == itemKey {
						commit()
					}
					return
				}
				name := sessionTitle(c, row.Title, row.Selected)
				if row.OnRename != nil && b.DoubleClicked() && name.Hovered() {
					s.secRenameKey = itemKey
					s.secRenameText = row.Title
					s.secRenameFocus = true
				}
				if trailing != nil {
					trailing()
				}
			})
			return
		}
		el := kit.SidebarDetailEntryTrailing(c, itemKey, row.Title, "", row.Selected, false, leading, trailing, func() {
			if openFn != nil {
				openFn()
			}
		})
		if top {
			el.Height(kit.SidebarParentHeight).Gap(9)
		}
		if row.Description != "" {
			el.Description(row.Description)
		}
		if row.Drag != nil {
			el.Drag(*row.Drag)
			kit.DragChip(c, el, row.Title)
		}
		attachSectionRowMenu(el, row.Menu)
		return
	}

	p := theme.Of(c)
	open := s.sectionRowOpened("section-row/"+itemKey, row.DefaultOpen)
	hasChildren := len(row.Children) > 0
	ui.Column(c.Key(itemKey)).Children(func() {
		var parts ui.CollapsibleParts
		var b ui.Element
		if hasChildren {
			parts = ui.CollapsibleBase(c, open)
			b = parts.Trigger
		} else {
			b = ui.ButtonBase(c.Key("trigger"))
		}
		hovered := b.Hovered()
		if !hasChildren && row.Open != nil && !row.Selected {
			b.OnClick(row.Open)
		}
		b.Label(row.Title).Description(row.Description).Height(kit.SidebarParentHeight).PaddingX(8).Gap(9).Radius(p.Radius).Cursor(ui.CursorPointer).
			Background(p.SidebarItem(row.Selected, hovered)).TextColor(p.BodyInk())
		if row.Selected {
			b.AccessSelected(true).TextColor(p.SidebarAccentForeground)
		}
		if row.Drag != nil {
			b.Drag(*row.Drag)
			kit.DragChip(c, b, row.Title)
		}
		attachSectionRowMenu(b, row.Menu)
		b.Children(func() {
			if leading != nil {
				leading()
			}
			kit.Level(c, ui.Text(c, row.Title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0), kit.RowFont, row.Title)
			if hovered && row.Add != nil {
				addFn := row.Add
				addLabel := row.AddLabel
				if addLabel == "" {
					addLabel = i18n.T(c, "workspace_new_session")
				}
				kit.IconButton(c.Key("add"), icons.Plus, addLabel, 20, false).TextColor(p.MutedForeground).OnClick(func() {
					if hasChildren {
						*open = true
					}
					addFn()
				})
			}
			if !hovered && trailing != nil {
				trailing()
			}
			if hasChildren {
				label := "workspace_expand"
				if *open {
					label = "workspace_collapse"
				}
				ui.Icon(c, icons.ChevronDown).FontSize(14).Shrink(0).TextColor(p.MutedForeground).Label(i18n.T(c, label)).Rotate(-90 * (1 - parts.Progress()))
			} else {
				// Keep the disclosure aligned, but leave empty rows as ordinary buttons.
				ui.Icon(c, icons.ChevronDown).FontSize(14).Shrink(0).TextColor(p.MutedForeground.Alpha(0.32)).Rotate(-90).PassThrough()
			}
		})
		if hasChildren {
			parts.Panel(func() {
				kit.SidebarTree(c, func() {
					childKey := itemKey + "/children"
					limit := len(row.Children)
					more := row.ChildLimit > 0 && len(row.Children) > row.ChildLimit
					if more && !s.more[childKey] {
						limit = row.ChildLimit
					}
					for _, child := range row.Children[:limit] {
						s.sectionRow(c, itemKey, child, true, false)
					}
					if more {
						s.moreButton(c, childKey, treeIndent)
					}
				})
			})
		}
	})
}

// The workspace heading keeps the new chat action and any contributed menu.
func (s *State) workspaceHeader(c *ui.Context, sections []Section) {
	p := theme.Of(c)
	ui.Row(c.Key("workspace-heading")).FillWidth().Height(32).PaddingStart(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, i18n.T(c, "sidebar_workspace")).FontSize(15).TextColor(p.Foreground).
			Grow(1).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
		// Top sections have no group header. Keep their controls next to New chat.
		for _, sec := range sections {
			if sec.Top && sec.HeaderActions != nil {
				sec.HeaderActions(c.Key(sec.Key), p.MutedForeground)
			}
		}
		newChat := kit.IconButton(c.Key("new"), icons.Pencil, i18n.T(c, "conversation"), 32, false).
			TextColor(p.MutedForeground).OnClick(s.NewChat)
		kit.ShortcutBadge(c, newChat, s.NewChatHint)
		if s.NewSessionEntries == nil {
			return
		}
		entries := s.NewSessionEntries(c)
		if len(entries) == 0 {
			return
		}
		kit.MenuButton(c.Key("new-more"), "sidebar-new-more", func(b ui.Element) {
			kit.IconLook(c, b, icons.ChevronDown, i18n.T(c, "more"), "", 24, false)
		}, func(m *kit.Menu) {
			for i, e := range entries {
				if i > 0 && e.Group != entries[i-1].Group {
					m.Separator()
				}
				run := e.Run
				item := m.Item(e.Label)
				if e.Icon != nil {
					item.Icon(e.Icon)
				}
				if item.Chosen() && run != nil {
					run()
				}
			}
		}, kit.MenuOptions{At: ui.AnchorBottomRight, Self: ui.AnchorTopRight})
	})
}
