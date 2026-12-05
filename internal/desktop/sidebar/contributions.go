package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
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
	// HeaderAction renders an optional icon button beside "+" in the section header.
	HeaderAction func(*ui.Context)
	// Empty renders the section body when it has no rows.
	Empty func(*ui.Context)
	// Limit caps visible rows before a Show more / Show less toggle; 0 shows all.
	Limit int
	Rows  []SectionRow
}

// SectionRow is one entry of a Section, drawn as a sidebar row.
type SectionRow struct {
	Key      string
	Title    string
	Leading  func(c *ui.Context) // a 16 DIP icon or avatar
	Trailing func(c *ui.Context) // a count or status, optional
	Selected bool
	Unread   bool
	Open     func()
	Menu     []SessionMenuEntry // optional right-click context menu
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
			ui.Column(c.Key(key)).Gap(rowGap).Children(func() {
				limit := len(sec.Rows)
				more := !top && sec.Limit > 0 && len(sec.Rows) > sec.Limit
				if more && !s.more[key] {
					limit = sec.Limit
				}
				for _, row := range sec.Rows[:limit] {
					var leading, trailing func()
					if row.Leading != nil {
						leading = func() { row.Leading(c) }
					}
					if row.Trailing != nil {
						trailing = func() { row.Trailing(c) }
					}
					el := kit.SidebarIconEntryTrailing(c, key+"/"+row.Key, row.Title, row.Selected, row.Unread, leading, trailing, func() {
						if row.Open != nil {
							row.Open()
						}
					})
					if len(row.Menu) > 0 {
						entries := row.Menu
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
				}
				if more {
					p := theme.Of(c)
					label := i18n.T(c, "sidebar_sessions_more")
					if s.more[key] {
						label = i18n.T(c, "sidebar_sessions_less")
					}
					kit.Ghost(c.Key(key+"/more"), label, false).FillWidth().Height(28).PaddingStart(10).Justify(ui.Start).
						TextColor(p.MutedForeground.Alpha(0.7)).Children(func() {
						ui.Text(c, label).FontSize(kit.RowFont).SingleLine()
					}).OnClick(func() { s.more[key] = !s.more[key] })
				}
			})
		}
		if top {
			rows()
			continue
		}
		var plus *add
		if sec.Add != nil || len(sec.AddMenu) != 0 || sec.HeaderAction != nil {
			plus = &add{label: sec.AddLabel, run: sec.Add, menu: sec.AddMenu, extra: sec.HeaderAction, localized: true}
		}
		section(c, s, key, sec.Title, plus, rows)
	}
}

// newSessionButton is Add project, split by a menu chevron when native
// pages contribute entries; without them it is the plain button.
func (s *State) newSessionButton(c *ui.Context, label string) {
	var entries []NewSessionEntry
	if s.NewSessionEntries != nil {
		entries = s.NewSessionEntries(c)
	}
	if len(entries) == 0 {
		kit.NewSessionButton(c, "add-project", label).OnClick(func() { s.OpenEditor(nil) })
		return
	}
	p := theme.Of(c)
	ui.Row(c.Key("new-split")).FillWidth().Gap(4).Children(func() {
		kit.NewSessionButton(c, "add-project", label).Grow(1).Shrink(1).MinWidth(0).OnClick(func() { s.OpenEditor(nil) })
		kit.MenuButton(c.Key("new-more"), "sidebar-new-more", func(b ui.Element) {
			kit.PrimaryLook(c, b, false)
			if v := p.Variant; v != nil {
				kit.Fill(c, b, v.NewSession, false)
			}
			b.Label(i18n.T(c, "more")).Width(36).PaddingX(0).Shrink(0).Children(func() {
				ui.Icon(c, icons.ChevronDown).FontSize(16)
			})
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
