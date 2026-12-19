//go:build mygo1

package sidebar

import (
	st "github.com/egoist/mygo/style"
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
	// HeaderActions renders optional controls before "+" in the section header.
	HeaderActions func(c *ui.Context, muted st.Color)
	// Empty renders the section body when it has no rows.
	Empty func(*ui.Context)
	// Limit caps visible rows before a Show more / Show less toggle; 0 shows all.
	Limit int
	Rows  []SectionRow
}

func (s *State) sections(c *ui.Context, sections []Section, top bool) {
	for _, sec := range sections {
		if sec.Top != top {
			continue
		}
		key := "section/" + sec.Key
		rows := func() {
			if len(sec.Rows) == 0 && sec.Empty != nil {
				sec.Empty(c)
				return
			}
			ui.Column().Key(key).Style(st.Gap(kit.SidebarRowGap)).Children(func() {
				limit := len(sec.Rows)
				more := !top && sec.Limit > 0 && len(sec.Rows) > sec.Limit
				if more && !s.more[key] {
					limit = sec.Limit
				}
				for _, row := range sec.Rows[:limit] {
					s.sectionRow(c, key, row, false)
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
			sectionScroll := ui.ScrollView().Key(key).Style(st.Shrink(1), st.MinHeight(minHeight), st.PaddingX(12))
			kit.FadeScrollEdges(sectionScroll)
			sectionScroll.Children(rows)
			continue
		}
		var plus *add
		if sec.Add != nil || len(sec.AddMenu) != 0 || sec.HeaderActions != nil {
			var extra func(st.Color)
			if sec.HeaderActions != nil {
				fn := sec.HeaderActions
				extra = func(muted st.Color) { fn(c, muted) }
			}
			plus = &add{label: sec.AddLabel, run: sec.Add, menu: sec.AddMenu, extra: extra, localized: true}
		}
		section(c, s, key, sec.Title, plus, rows)
	}
}

// The workspace heading keeps the new chat action and any contributed menu.
func (s *State) workspaceHeader(c *ui.Context, sections []Section) {
	p := theme.Of(c)
	ui.Row().Key("workspace-heading").Style(st.Width(st.Fill), st.Height(32), st.PaddingStart(6), st.Align(st.Center)).Children(func() {
		ui.Text(i18n.T(c, "sidebar_workspace")).Style(st.FontSize(15), st.TextColor(p.Foreground), st.Grow(1), st.Shrink(1), st.MinWidth(0), st.SingleLine(true), st.Ellipsis("…"))
		// Top sections have no group header. Keep their controls next to New chat.
		for _, sec := range sections {
			if sec.Top && sec.HeaderActions != nil {
				sec.HeaderActions(c, p.MutedForeground)
			}
		}
		newChat := kit.IconButton(c, icons.Pencil, i18n.T(c, "conversation"), 32, false).Key("new").Style(st.TextColor(p.MutedForeground)).OnClick(func() { s.NewChat(); s.changed() })
		kit.ShortcutBadge(c, newChat, s.NewChatHint)
		if s.NewSessionEntries == nil {
			return
		}
		entries := s.NewSessionEntries(c)
		if len(entries) == 0 {
			return
		}
		kit.MenuButton(c, "sidebar-new-more", func(b ui.Element) {
			b.Key("new-more")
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
					s.changed()
				}
			}
		}, kit.MenuOptions{At: st.AnchorBottomRight, Self: st.AnchorTopRight})
	})
}
