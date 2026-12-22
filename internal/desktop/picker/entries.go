package picker

import (
	"slices"
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Keep the collection mounted across filters and sorting. A row's key is its
// name in this directory; event callbacks act on the item, not a stale index.
func (s *State) entries(c *ui.Context, b bindings, width func() float32) ui.Reader[[]Entry] {
	rows := ui.NewMemoFunc(func() []Entry {
		b.revision.Get()
		_ = c.Locale()
		s.filter, s.sort = s.filterText.Get(), s.orderBy.Get()
		entries := s.listing.Entries
		s.rows = visible(entries, s.lower, s.hidden.Get(), s.filter)
		order(entries, s.lower, s.rows, s.sort.Column, s.sort.Descending, func(e Entry) string { return kind(c, e) })
		items := make([]Entry, len(s.rows))
		for i, j := range s.rows {
			items[i] = entries[j]
		}
		return items
	}, nil)
	ui.WatchFunc(rows.Get, func(items, _ []Entry) {
		if s.chosen.PeekLen() > 0 {
			visible := make(map[string]bool, len(items))
			for _, e := range items {
				visible[e.Name] = true
			}
			for _, name := range s.chosen.PeekKeys() {
				if !visible[name] {
					s.chosen.Delete(name)
				}
			}
		}
	}, nil)
	ui.WatchFunc(func() string {
		rows.Get()
		return s.cursorKey.Get()
	}, func(name, _ string) {
		items := rows.Peek()
		at := slices.IndexFunc(items, func(e Entry) bool { return e.Name == name })
		if at >= 0 && !s.selectable(items[at]) {
			at = slices.IndexFunc(items, func(e Entry) bool { return e.Name == s.current })
		}
		s.row, s.current = at, ""
		if at >= 0 {
			s.current = items[at].Name
		}
		if name != s.current {
			s.cursorKey.Set(s.current)
		}
		if s.sorted != s.sort {
			s.sorted = s.sort
			if s.list != nil && len(items) > 0 {
				if at >= 0 {
					s.list.ScrollTo(at, 0)
				} else {
					s.list.ScrollTo(0, st.Start)
				}
			}
		}
	}, nil)
	area := ui.Themed(func() *ui.Theme { return theme.Neutral(c) }).Key("entries").Style(st.Background(st.Transparent), st.Grow(1), st.MinHeight(0)).Focusable().Busy(b.reading.Get)
	area.ContextMenu(func(m *ui.Menu) {
		if b.off.Get() || !s.loaded {
			return
		}
		if !s.o.BrowseOnly {
			m.Item(i18n.T(c, "directory_create")).OnClick(func() { s.name("") })
			s.pasteMenu(c, m)
			m.Separator()
		}
		m.Item(i18n.T(c, "directory_refresh")).OnClick(s.reload)
	})
	area.OnShortcut(0, ui.KeyBackspace, func() {
		if !b.off.Get() {
			s.up()
		}
	})
	if !s.o.BrowseOnly {
		area.OnShortcut(ui.Cmd, ui.KeyC, func() {
			if !b.off.Get() {
				s.copy(s.current, false)
			}
		})
		area.OnShortcut(ui.Cmd, ui.KeyX, func() {
			if !b.off.Get() {
				s.copy(s.current, true)
			}
		})
		area.OnShortcut(ui.Cmd, ui.KeyV, func() {
			if !b.off.Get() {
				s.paste("stop")
			}
		})
	}
	area.Children(func() {
		type layout struct {
			path                                        string
			empty, grid, modified, kind                 bool
			files, name, size, modifiedLabel, kindLabel string
			palette                                     *theme.Palette
		}
		ui.DynamicOn(func() layout {
			empty := len(rows.Get()) == 0
			grid := s.tiles.Get()
			frame := layout{path: s.listing.Path, empty: empty, grid: grid, palette: theme.Of(c)}
			if !empty {
				frame.files = i18n.T(c, "files")
				if !grid {
					frame.name = i18n.T(c, "files_entry_name")
					frame.size = i18n.T(c, "directory_size")
					frame.modified = width() >= modifiedFrom
					frame.kind = width() >= kindFrom
					if frame.modified {
						frame.modifiedLabel = i18n.T(c, "directory_modified")
					}
					if frame.kind {
						frame.kindLabel = i18n.T(c, "directory_kind")
					}
				}
			}
			return frame
		}, func(frame layout) {
			s.focus = area
			ui.OnCleanup(func() {
				if area.FocusWithin() {
					s.refocus = true
				}
			})
			s.list, s.grid = nil, nil
			if frame.empty {
				ui.Dynamic(func() {
					b.updates.Get()
					switch {
					case s.loaded:
						key := "files_directory_empty"
						if s.filterText.Get() != "" {
							key = "directory_no_matches"
						}
						kit.Result(c, kit.ResultProps{Icon: icons.FolderOpen, Title: i18n.T(c, key)}).Style(st.Grow(1), st.Justify(st.Center))
					case s.reading:
						ui.Row().Style(st.Grow(1), st.Align(st.Center), st.Justify(st.Center)).Children(func() { kit.Loader(c, 20).Label(i18n.T(c, "plugins_loading")) })
					case s.problem != "":
						kit.Result(c, kit.ResultProps{Status: kit.ResultError, Title: i18n.T(c, s.problem), SubTitle: s.target, Extra: func() { kit.Secondary(c, i18n.T(c, "settings_retry")).Disabled(b.off.Get).OnClick(s.reload) }}).Style(st.Grow(1), st.Justify(st.Center))
					}
				})
			} else {
				key := func(e Entry) string { return e.Name }
				p := frame.palette
				if frame.grid {
					grid := ui.GridView(rows.Get, key, func(e Entry, r ui.ListRow) {
						cell := ui.Column().Style(st.Size(st.Fill), st.Padding(8), st.Gap(6), st.Align(st.Center), st.Radius(p.Radius), st.Dynamic(func() st.Attr { return st.When(r.Selected(), st.Background(p.Selected().Alpha(.2))) })).ContextMenu(func(m *ui.Menu) { s.entryMenu(c, m, e) })
						s.dim(e, cell)
						cell.Children(func() {
							s.tile(c, e, 36, 48)
							kit.Tooltip(c, ui.Text(e.Name).TruncateMiddle().Style(st.FontSize(kit.CaptionFont), st.Width(st.Fill), st.MinWidth(0), st.MaxLines(2), st.Ellipsis("…"), st.TextAlign(st.Center)), e.Name)
						})
					}).CellSize(108, 104).ItemLabel(key).Select(s.cursorKey).OnActivate(s.openEntry).Style(st.Grow(1), st.Padding(8)).Label(frame.files)
					if s.o.Mode.several() {
						grid.SelectMany(s.chosen)
					}
					s.grid, s.focus = grid, grid.Element
				} else {
					cols := []ui.TableColumn{{Title: frame.name, ID: "name", Sortable: true, MinWidth: 200}, {Title: frame.size, ID: "size", Width: 96, Align: st.End, Sortable: true}}
					if frame.modified {
						cols = append(cols, ui.TableColumn{Title: frame.modifiedLabel, ID: "modified", Width: 156, Sortable: true})
					}
					if frame.kind {
						cols = append(cols, ui.TableColumn{Title: frame.kindLabel, ID: "kind", Width: 140, Sortable: true})
					}
					table := ui.Table(rows.Get, key, cols, func(e Entry, col int) {
						detail := func(text ui.Element) ui.Element {
							return text.Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.TextColor(p.MutedForeground))
						}
						switch cols[col].ID {
						case "name":
							cell := ui.Row().Style(st.Gap(8), st.MinWidth(0), st.Align(st.Center))
							s.dim(e, cell)
							cell.Children(func() {
								s.tile(c, e, 16, 16)
								ui.Text(e.Name).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(1), st.MinWidth(0))
							})
						case "size":
							detail(ui.Text(Bytes(e)))
						case "kind":
							detail(ui.Text(func() string { return kind(c, e) }))
						case "modified":
							ui.Dynamic(func() {
								short, full := s.modified(c, e)
								if text := detail(ui.Text(short)); full != "" {
									kit.Tooltip(c, text, full)
								}
							})
						}
					}).Sort(s.orderBy).RoundRows().Select(s.cursorKey).RowLabel(key).OnActivate(s.openEntry).CellMenu(func(m *ui.Menu, e Entry, _ int) { s.entryMenu(c, m, e) }).Style(st.Grow(1), st.Padding(0, 6)).Label(frame.files)
					if s.o.Mode.several() {
						table.SelectMany(s.chosen)
					}
					table.Rows.SelectionColor(p.Selected()).SelectionTextColor(p.Foreground).KeepAccent()
					s.list, s.focus = table.Rows, table.Rows.Element
					table.Disabled(b.off.Get)
				}
				s.focus.Disabled(b.off.Get)
			}
			if s.refocus || area.FocusWithin() {
				s.focus.AutoFocus()
				s.refocus = false
			}
		})
	})
	ui.Watch(b.revision.Get, func(_, _ int) {
		if s.refocus && s.focus.Valid() {
			s.focus.Focus()
			s.refocus = false
		}
	})
	return rows
}

func (s *State) dim(e Entry, el ui.Element) {
	if strings.HasPrefix(e.Name, ".") || !s.selectable(e) {
		el.Style(st.Opacity(.5))
	}
}

func (s *State) openEntry(e Entry) {
	if !s.busy && s.valid() && s.selectable(e) {
		s.activate(slices.IndexFunc(s.listing.Entries, func(item Entry) bool { return item.Name == e.Name }))
	}
}

func (s *State) entryMenu(c *ui.Context, m *ui.Menu, e Entry) {
	if s.busy || !s.valid() {
		return
	}
	if s.selectable(e) && s.cursorKey.Peek() != e.Name {
		key, generation := s.cursorKey, s.generation
		c.Post(func() {
			if s.open && s.generation == generation && s.cursorKey == key {
				key.Set(e.Name)
			}
		})
	}
	m.Item(i18n.T(c, "directory_open")).Disabled(!e.Dir() && s.o.Mode == Directory).OnClick(func() { s.openEntry(e) })
	if s.o.BrowseOnly {
		return
	}
	m.Separator()
	m.Item(i18n.T(c, "files_copy")).OnClick(func() { s.copy(e.Name, false) })
	m.Item(i18n.T(c, "files_cut")).OnClick(func() { s.copy(e.Name, true) })
	m.Item(i18n.T(c, "files_rename")).OnClick(func() { s.name(e.Name) })
	s.pasteMenu(c, m)
	m.Item(i18n.T(c, "directory_create")).OnClick(func() { s.name("") })
	m.Separator()
	m.Item(i18n.T(c, "directory_trash")).OnClick(func() {
		s.trashing.open, s.trashing.path, s.trashing.label = true, s.listing.Join(e.Name), e.Name
		s.trashOpen.Set(true)
	})
}

func (s *State) pasteMenu(c *ui.Context, m *ui.Menu) {
	m.Submenu(i18n.T(c, "files_paste"), func(m *ui.Menu) {
		for _, choice := range [][2]string{{"directory_stop", "stop"}, {"files_upload_replace", "replace"}, {"directory_keep_both", "keep_both"}} {
			m.Item(i18n.T(c, choice[0])).OnClick(func() { s.paste(choice[1]) })
		}
	}).Disabled(len(s.clipboard) == 0)
}
