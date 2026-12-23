package picker

import (
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *State) setHidden(hidden bool) {
	s.Hidden = hidden
	s.hidden.Set(hidden)
	s.changed()
}

func (s *State) toolbar(c *ui.Context, b bindings, wide func() bool) {
	bar := ui.Row().Key("toolbar").Style(st.Width(st.Fill), st.Height(52), st.Shrink(0), st.Gap(4), st.Align(st.Center), st.BorderWidth(0, 0, 1, 0), st.BorderColor(func() st.Color { return theme.Of(c).Border }), st.Dynamic(func() st.Attr {
		end := float32(12)
		if wide() {
			end = 48
		}
		return st.Padding(0, end, 0, 12)
	}))
	s.grip(bar).Children(func() {
		ui.Dynamic(func() {
			kit.IconButton(c, icons.ArrowLeft, i18n.T(c, "directory_back"), 28, false).Key("back").Disabled(func() bool { b.revision.Get(); return b.off.Get() || s.cursor == 0 }).OnClick(func() { s.step(false) })
			kit.IconButton(c, icons.ArrowRight, i18n.T(c, "directory_forward"), 28, false).Key("forward").Disabled(func() bool { b.revision.Get(); return b.off.Get() || s.cursor+1 >= len(s.history) }).OnClick(func() { s.step(true) })
			kit.IconButton(c, icons.ArrowUp, i18n.T(c, "directory_up"), 28, false).Key("up").Disabled(func() bool { b.revision.Get(); return b.off.Get() || s.listing.Parent == "" }).OnClick(s.up)
		})
		s.addressBar(c, b)
		ui.Row().Key("filter").Style(st.Width(168), st.Height(28), st.PaddingX(8), st.Gap(6), st.Shrink(0), st.Align(st.Center), st.Dynamic(func() st.Attr {
			p := theme.Of(c)
			return st.Of(st.Radius(p.Radius), st.BorderWidth(1), st.BorderColor(p.Input))
		})).Children(func() {
			ui.Icon(icons.Search).Style(st.FontSize(14), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground }))
			hint := func() string { return i18n.T(c, "directory_filter") }
			ui.TextInputBase(s.filterText).Placeholder(hint).Key("input").Label(hint).Disabled(func() bool { return !b.valid.Get() }).Style(st.Grow(1), st.FontSize(kit.RowFont), st.PlaceholderColor(func() st.Color { return theme.Of(c).HeadingInk() }))
			ui.Show(func() bool { return s.filterText.Get() != "" }, func() {
				ui.Dynamic(func() {
					kit.IconButton(c, icons.Close, hint(), 20, false).Key("clear").OnClick(func() { s.filterText.Set("") })
				})
			})
		})
		ui.Dynamic(func() {
			for _, grid := range []bool{false, true} {
				icon, key := icons.List, "directory_list"
				if grid {
					icon, key = icons.Grid, "directory_grid"
				}
				selected := func() bool { return s.tiles.Get() == grid }
				kit.IconButton(c, icon, i18n.T(c, key), 28, false).Key(key).Selected(selected).Style(st.Dynamic(func() st.Attr {
					p := theme.Of(c)
					return st.Checked(st.Background(p.Selected()), st.TextColor(p.Foreground))
				})).OnClick(func() {
					if s.Grid != grid {
						s.Grid = grid
						s.tiles.Set(grid)
						s.changed()
					}
				})
			}
			if !s.o.BrowseOnly {
				kit.IconButton(c, icons.FolderPlus, i18n.T(c, "directory_create"), 28, false).Key("create").Disabled(func() bool { return b.off.Get() || b.revision.Get() == 0 }).OnClick(func() { s.name("") })
			}
			kit.MenuButton(c, "picker-more", func(button ui.Element) {
				kit.IconLook(c, button, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
			}, func(m *kit.Menu) {
				m.DynamicTail(func(m *kit.Menu) {
					off := b.off.Get()
					if m.Item(i18n.T(c, "directory_hidden")).Checked(s.Hidden).Chosen() {
						s.setHidden(!s.Hidden)
					}
					if m.Item(i18n.T(c, "directory_refresh")).Shortcut(kit.KeyText(0, ui.KeyF5)).Disabled(off).Chosen() {
						s.reload()
					}
					if !s.o.BrowseOnly && m.Item(i18n.T(c, "directory_go_to")).Shortcut(kit.KeyText(ui.Cmd|ui.Shift, ui.KeyG)).Disabled(off).Chosen() {
						s.ask()
					}
					if wide() {
						return
					}
					groups, near := s.groups()
					for _, g := range groups {
						m.Separator()
						m.Submenu(i18n.T(c, g.key), func(m *kit.Menu) {
							for _, loc := range g.items {
								if m.Item(placeName(c, loc)).Icon(glyph(loc)).Checked(s.loaded && loc.Path == near).Disabled(off).Chosen() {
									s.navigate(loc.Path, push, 0)
								}
							}
						})
					}
				})
			})
		})
	})
}

// The host can answer after the popup is already visible. Bind just its
// items so the trigger and the open menu keep focus until a choice is made.
func (s *State) crumbMenu(c *ui.Context, b bindings, path, next string) {
	open := ui.NewSignal(false)
	ui.Watch(open.Get, func(shown, _ bool) {
		if shown {
			s.loadChildren(path)
		}
	})
	menu := ui.MenuBase(open)
	kit.GhostLook(c, menu.Trigger.Label(path+" ›"), false).Style(st.Width(20), st.Height(24), st.Shrink(0)).Disabled(b.off.Get).Children(func() {
		ui.Icon(icons.ChevronRight).PassThrough(true).Style(st.FontSize(14), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground }))
	})
	menu.Popup(func(panel ui.Element) {
		kit.Floating(c, panel).Style(st.Padding(4), st.Gap(2), st.MinWidth(128), st.MaxWidth(500), st.MaxHeight(320), st.Overflow(st.Scroll))
		ui.Watch(func() bool {
			b.updates.Get()
			_, loaded := s.children[path]
			return !loaded && !s.childrenBusy[path]
		}, func(failed, _ bool) {
			if failed {
				open.Set(false)
			}
		})
		ui.Dynamic(func() {
			b.updates.Get()
			list, ok := s.children[path]
			if !ok && !s.childrenBusy[path] {
				return
			}
			p := theme.Of(c)
			if len(list) == 0 {
				key := "directory_no_matches"
				if !ok {
					key = "plugins_loading"
				}
				label := i18n.T(c, key)
				menu.Item().Label(label).Disabled(true).Style(st.Height(30), st.PaddingX(8), st.Align(st.Center)).Children(func() { ui.Text(label).Style(st.FontSize(kit.RowFont), st.TextColor(p.MutedForeground)) })
			}
			for _, child := range list {
				var row ui.Element
				if child.Path == next {
					row = menu.CheckItem(ui.NewSignal(true))
				} else {
					row = menu.Item()
				}
				row.Label(child.Label).FocusRing(false).Style(st.Height(30), st.PaddingX(8), st.Gap(8), st.Shrink(0), st.Align(st.Center), st.Radius(p.Radius), st.TextColor(p.PopoverForeground), st.Focused(st.Background(p.Hover)), st.Checked(st.Background(p.SelectionAccent()))).Children(func() {
					ui.Icon(icons.Folder).Style(st.FontSize(14))
					ui.Text(child.Label).Style(st.FontSize(kit.RowFont), st.SingleLine(true))
				}).OnClick(func() { s.navigate(child.Path, push, 0) })
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: st.Start, Offset: 4})
}

func (s *State) beginEdit() {
	s.addressVersion++
	s.address, s.editing, s.refocus = s.target, true, false
	s.edit.Set(true)
}

func (s *State) addressBar(c *ui.Context, b bindings) {
	bar := ui.Row().Key("address").Style(st.Grow(1), st.MinWidth(0), st.Height(28), st.Margin(0, 4), st.PaddingX(6), st.Gap(6), st.Align(st.Center), st.Overflow(st.Clip), st.Dynamic(func() st.Attr {
		p := theme.Of(c)
		return st.Of(st.Radius(p.Radius), st.Background(p.Muted), st.When(s.edit.Get(), st.BorderWidth(1), st.BorderColor(p.Ring)))
	}))
	hint := func() string { return i18n.T(c, "directory_address") }
	bar.Children(func() {
		ui.Show(s.edit, func() {
			address := ui.NewSignal(s.address)
			drop := func() {
				if s.edit.Peek() {
					s.editing, s.address = false, s.target
					s.edit.Set(false)
				}
			}
			input := ui.TextInputBase(address).OnChange(func() {
				s.addressVersion++
				s.address = address.Peek()
			}).OnSubmit(func() {
				if path := strings.TrimSpace(address.Peek()); path != "" {
					s.navigate(path, push, 0)
				}
			})
			input.OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape || k.Mods != 0 {
					return false
				}
				drop()
				if s.focus.Valid() {
					s.focus.Focus()
				}
				return true
			})
			input.Label(hint).Style(st.Grow(1), st.FontSize(kit.RowFont)).Disabled(b.off.Get).AutoFocus().OnFocus(func(focus bool) {
				if !focus {
					drop()
				}
			})
		}, func() {
			ui.Icon(icons.HardDrive).Style(st.FontSize(16), st.Shrink(0), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground }))
			ui.DynamicOn(b.revision.Get, func(revision int) {
				if revision == 0 {
					ui.Text(func() string { b.updates.Get(); return s.target }).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(1), st.MinWidth(0), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground }))
					return
				}
				crumbs := Crumbs(s.listing)
				scroll := ui.Row().Key("crumbs").Scrollbars(false).Style(st.Overflow(st.ScrollX), st.Shrink(1), st.MinWidth(0), st.Gap(2), st.Align(st.Center))
				scroll.Children(func() {
					for i, crumb := range crumbs {
						btn := kit.Ghost(c, crumb.Path, false).Key([2]any{"crumb", i}).Style(st.Height(24), st.PaddingX(6), st.MaxWidth(160), st.Shrink(0)).Disabled(b.off.Get)
						kit.Tooltip(c, btn, crumb.Path)
						btn.Children(func() { ui.Text(crumb.Label).Style(st.FontSize(kit.RowFont), st.SingleLine(true)) }).OnClick(func() {
							if crumb.Path != s.listing.Path {
								s.navigate(crumb.Path, push, 0)
							}
						})
						if i == len(crumbs)-1 {
							btn.ScrollIntoView(ui.ScrollIntoViewOptions{Align: st.End, NearestContainer: true})
							continue
						}
						s.crumbMenu(c, b, crumb.Path, crumbs[i+1].Path)
					}
				})
			})
			if !s.o.BrowseOnly {
				ui.ButtonBase().Key("edit").Label(hint).Style(st.Grow(1), st.MinWidth(16), st.Height(24)).Disabled(b.off.Get).OnClick(s.beginEdit)
			}
			ui.Show(b.reading.Get, func() {
				kit.Busy(c).Key("reading").Style(st.Shrink(0)).Label(func() string { return i18n.T(c, "plugins_loading") })
			})
		})
	})
}
