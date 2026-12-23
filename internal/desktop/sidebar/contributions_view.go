package sidebar

import (
	"slices"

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
	// HeaderActionsKey identifies all captured inputs. Empty redraws every snapshot.
	HeaderActionsKey string
	// Empty renders the section body when it has no rows.
	Empty func(*ui.Context)
	// EmptyKey identifies Empty's captured inputs. Omit for unkeyed callbacks.
	EmptyKey string
	// Limit caps visible rows before a Show more / Show less toggle; 0 shows all.
	Limit int
	Rows  []SectionRow
}

// Compare only provider snapshots. Theme and other signals read while
// drawing still update the slot independently of its provider's key.
type sectionSlot struct {
	key  string
	draw func(*ui.Context)
}

func drawSectionSlot(c *ui.Context, current func() sectionSlot) {
	slot := ui.NewMemoFunc(current, func(a, b sectionSlot) bool { return a.key != "" && a.key == b.key })
	ui.Dynamic(func() {
		if draw := slot.Get().draw; draw != nil {
			draw(c)
		}
	})
}

func sectionHeaderActions(c *ui.Context, muted st.Color, current func() Section) {
	drawSectionSlot(c, func() sectionSlot {
		sec := current()
		actions := sec.HeaderActions
		if actions == nil {
			return sectionSlot{}
		}
		return sectionSlot{sec.HeaderActionsKey, func(c *ui.Context) { actions(c, muted) }}
	})
}

// Contributions are fresh snapshots, including their callbacks. Key the mounted
// groups by identity and look up their latest contents separately from layout.
func (s *State) sections(c *ui.Context, sections func() []Section, top bool) {
	order := ui.NewMemoFunc(func() []string {
		var keys []string
		for _, sec := range sections() {
			if sec.Top == top {
				keys = append(keys, sec.Key)
			}
		}
		return keys
	}, slices.Equal[[]string])
	ui.For(order.Get, func(key string) string { return key }, func(id string) {
		key := "section/" + id
		current := func() Section {
			for _, sec := range sections() {
				if sec.Key == id && sec.Top == top {
					return sec
				}
			}
			return Section{}
		}
		rows := func() {
			ui.Show(func() bool {
				sec := current()
				return len(sec.Rows) == 0 && sec.Empty != nil
			}, func() {
				drawSectionSlot(c, func() sectionSlot {
					sec := current()
					return sectionSlot{sec.EmptyKey, sec.Empty}
				})
			}, func() {
				ui.Column().Key(key).Style(st.Gap(kit.SidebarRowGap)).Children(func() {
					s.sectionRows(c, key, false, func() ([]SectionRow, int) {
						sec := current()
						if top {
							return sec.Rows, 0
						}
						return sec.Rows, sec.Limit
					})
				})
			})
		}
		if top {
			// Keep a pair of workspace shortcuts visible when the groups below expand.
			scroll := ui.ScrollView().Key(key).Style(st.Shrink(1), st.PaddingX(12), st.MinHeight(func() float32 {
				visible := max(1, min(2, len(current().Rows)))
				return float32(visible*kit.SidebarParentHeight + (visible-1)*kit.SidebarRowGap)
			}))
			kit.FadeScrollEdges(scroll)
			scroll.Children(rows)
			return
		}
		type header struct {
			title, label     string
			add, menu, extra bool
		}
		ui.DynamicOn(func() header {
			sec := current()
			return header{sec.Title, sec.AddLabel, sec.Add != nil, len(sec.AddMenu) > 0, sec.HeaderActions != nil}
		}, func(h header) {
			var plus *add
			if h.add || h.menu || h.extra {
				plus = &add{label: h.label, localized: true}
				if h.add {
					plus.run = func() {
						if run := current().Add; run != nil {
							run()
						}
					}
				}
				if h.menu {
					plus.menu = func() []SessionMenuEntry { return current().AddMenu }
				}
				if h.extra {
					plus.extra = func(muted st.Color) {
						sectionHeaderActions(c, muted, current)
					}
				}
			}
			section(c, s, kit.SidebarGroup{Key: key, Title: h.title}, plus, rows)
		})
	})
}

// The workspace heading keeps the new chat action and any contributed menu.
func (s *State) workspaceHeader(c *ui.Context, sections func() []Section, hint string) {
	p := theme.Of(c)
	ui.Row().Key("workspace-heading").Style(st.Width(st.Fill), st.Height(32), st.PaddingStart(6), st.Align(st.Center)).Children(func() {
		ui.Text(i18n.T(c, "sidebar_workspace")).Style(st.FontSize(15), st.TextColor(p.Foreground), st.Grow(1), st.Shrink(1), st.MinWidth(0), st.SingleLine(true), st.Ellipsis("…"))
		// Top sections have no group header. Keep their controls next to New chat.
		forSidebarRows(func() []Section {
			var top []Section
			for _, sec := range sections() {
				if sec.Top && sec.HeaderActions != nil {
					top = append(top, sec)
				}
			}
			return top
		}, func(sec Section) string { return sec.Key }, func(current func() Section) {
			sectionHeaderActions(c, p.MutedForeground, current)
		})
		newChat := kit.IconButton(c, icons.Pencil, i18n.T(c, "conversation"), 32, false).Key("new").Style(st.TextColor(p.MutedForeground)).OnClick(func() { s.NewChat(); s.changed() })
		kit.ShortcutBadge(c, newChat, hint)
		entries := ui.NewMemoFunc(func() []NewSessionEntry {
			s.revision.Get()
			if s.NewSessionEntries == nil {
				return nil
			}
			return s.NewSessionEntries(c)
		}, nil)
		ui.DynamicOn(func() string {
			if len(entries.Get()) == 0 {
				return ""
			}
			return i18n.T(c, "more")
		}, func(label string) {
			if label == "" {
				return
			}
			kit.MenuButton(c, "sidebar-new-more", func(b ui.Element) {
				b.Key("new-more")
				kit.IconLook(c, b, icons.ChevronDown, label, "", 24, false)
			}, func(m *kit.Menu) {
				entries := ui.Untrack(entries.Get)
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
	})
}
