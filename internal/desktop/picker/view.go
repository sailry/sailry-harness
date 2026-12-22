package picker

import (
	"strings"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// One set of bindings per opening. The host owns the picker, not its modal:
// it may open before View mounts, and may replace an already open request.
type viewState struct {
	shown                           *ui.Signal[bool]
	chosen                          *ui.Set[string]
	list                            *ui.ListElement[Entry, string]
	grid                            *ui.GridElement[Entry, string]
	filterText, cursorKey           *ui.Signal[string]
	orderBy                         *ui.Signal[ui.SortOrder]
	hidden, tiles, edit             *ui.Signal[bool]
	createOpen, trashOpen, jumpOpen *ui.Signal[bool]
	nameText, jumpText              *ui.Signal[string]
	offset                          *ui.Signal[ui.Point]
	focus                           ui.Element
}

func (s *State) startView() {
	s.shown = ui.NewSignal(true)
	s.chosen = ui.NewSet[string]()
	s.filterText, s.cursorKey = ui.NewSignal(""), ui.NewSignal("")
	s.orderBy = ui.NewSignal(ui.SortOrder{})
	s.hidden, s.tiles, s.edit = ui.NewSignal(s.Hidden), ui.NewSignal(s.Grid), ui.NewSignal(false)
	s.createOpen, s.trashOpen, s.jumpOpen = ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	s.nameText, s.jumpText = ui.NewSignal(""), ui.NewSignal("")
	s.offset = ui.NewSignal(ui.Point{})
}

func (s *State) resetScroll(changed bool) {
	if changed {
		s.filterText.Set("")
		s.cursorKey.Set("")
		if s.list != nil {
			s.list.ScrollTo(0, st.Start)
		}
		if s.grid != nil {
			s.grid.ScrollTo(0, st.Start)
		}
	}
}

// View mounts once after the caller's dialogs. Only a new Open replaces the
// modal. Reads, user input and resize update the controls that depend on them.
func (s *State) View(c *ui.Context) {
	updates := ui.NewSignal(0)
	s.notify = func() {
		if s.shown != nil {
			s.shown.Set(s.open)
			s.createOpen.Set(s.naming.open)
			s.trashOpen.Set(s.trashing.open)
			s.jumpOpen.Set(s.jump.open)
		}
		updates.Set(updates.Peek() + 1)
	}
	ui.OnCleanup(func() { s.notify = nil })
	ui.Watch(updates.Get, func(_, _ int) {
		for _, n := range s.notices {
			text := i18n.T(c, n.key, "path", n.path)
			if n.host && s.o.Host != "" {
				text += " · " + i18n.T(c, "project_host") + ": " + s.o.Host
			}
			kit.Toast(c, n.outcome, text)
		}
		s.notices = nil
	})
	ui.DynamicOn(func() *ui.Signal[bool] { updates.Get(); return s.shown }, func(shown *ui.Signal[bool]) {
		if shown == nil {
			return
		}
		ui.Watch(shown.Get, func(open, _ bool) {
			if !open && s.open && s.shown == shown {
				s.Close()
			}
		})
		kit.Dialog(c, shown, func(panel ui.Element) { s.panel(c, panel, updates) }, kit.DialogOptions{Bleed: true})
		s.dialogs(c)
	})
}

// Bind external predicates inside memos so callers may read signals in Valid
// and Pending. A completed host operation also refreshes plain callbacks.
type bindings struct {
	revision                     ui.Reader[int]
	valid, off, reading, pending ui.Reader[bool]
	updates                      ui.Reader[int]
}

func (s *State) panel(c *ui.Context, panel ui.Element, updates ui.Reader[int]) {
	size := c.Size()
	width := func() float32 { return min(size.Get().Width-48, 1040) }
	height := func() float32 { return min(size.Get().Height-48, 680) }
	wide := func() bool { return width() >= sidebarFrom }
	valid := ui.NewMemo(func() bool { updates.Get(); return s.valid() })
	b := bindings{updates: updates, valid: valid,
		revision: ui.NewMemo(func() int { updates.Get(); return s.revision }),
		off:      ui.NewMemo(func() bool { updates.Get(); return s.busy || !valid.Get() }),
		reading:  ui.NewMemo(func() bool { updates.Get(); return s.reading }),
		pending:  ui.NewMemo(func() bool { updates.Get(); return s.pending() }),
	}
	title := func() string { return i18n.T(c, s.o.Title) }
	panel.Key("picker").Label(title).Style(st.Dynamic(func() st.Attr {
		room, pt := size.Get(), s.offset.Get()
		x := (room.Width+width())/2 - 96
		return st.Translate(min(max(pt.X, -x), x), min(max(pt.Y, -(room.Height-height())/2), (room.Height+height())/2-52))
	}))
	if !s.o.BrowseOnly {
		panel.OnShortcut(ui.Cmd, ui.KeyL, func() {
			if !b.off.Get() {
				s.beginEdit()
			}
		})
		panel.OnShortcut(ui.Cmd|ui.Shift, ui.KeyG, func() {
			if !b.off.Get() {
				s.ask()
			}
		})
	}
	panel.OnShortcut(0, ui.KeyF5, func() {
		if !b.off.Get() {
			s.reload()
		}
	})
	panel.OnShortcut(ui.Cmd, ui.KeyUp, func() {
		if !b.off.Get() {
			s.up()
		}
	})
	heading := func() {
		ui.Text(title).Key("heading").Style(st.FontSize(kit.DialogTitleFont), st.SingleLine(true), st.Shrink(1), st.MinWidth(0))
	}
	ui.Row().Key("frame").Style(st.Width(width), st.Height(height), st.Align(st.Stretch)).Children(func() {
		ui.Show(wide, func() {
			ui.Column().Key("places").Style(st.Width(204), st.Shrink(0), st.Background(func() st.Color { p := theme.Of(c); return p.Muted.Over(kit.Opaque(p.Popover)).Alpha(.88) })).Children(func() {
				s.grip(ui.Row().Key("title").Style(st.Height(52), st.Shrink(0), st.PaddingX(16), st.Align(st.Center))).Children(heading)
				ui.ScrollView().Key("locations").Style(st.Grow(1), st.MinHeight(0), st.Padding(0, 8, 12, 8), st.Gap(2)).Children(func() {
					ui.Dynamic(func() { b.revision.Get(); s.places(c, b) })
				})
			})
			ui.Box().Key("rule").Style(st.Width(1), st.Shrink(0), st.Background(func() st.Color { return theme.Of(c).Border }))
		})
		ui.Column().Key("content").Style(st.Grow(1), st.MinWidth(0), st.Background(func() st.Color { return kit.Opaque(theme.Of(c).Popover) })).Children(func() {
			ui.Show(func() bool { return !wide() }, func() {
				s.grip(ui.Row().Key("title").Style(st.Height(44), st.Shrink(0), st.Padding(0, 48, 0, 16), st.Gap(8), st.Align(st.Center))).Children(func() {
					heading()
					if s.o.Remote && s.o.Host != "" {
						ui.Text(s.o.Host).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(1), st.MinWidth(0), st.TextColor(func() st.Color { return theme.Of(c).MutedForeground }))
					}
				})
			})
			s.toolbar(c, b, wide)
			ui.Dynamic(func() {
				key := ""
				if !valid.Get() {
					key = "directory_stale"
				} else if s.o.Preview && !kit.Demo(c) {
					key = "directory_preview"
				}
				if key != "" {
					p := theme.Of(c)
					ui.Row().Key("notice").Style(st.Height(28), st.Shrink(0), st.PaddingX(16), st.Align(st.Center), st.Background(p.Muted)).Children(func() {
						ui.Text(i18n.T(c, key)).Style(st.FontSize(kit.CaptionFont), st.SingleLine(true), st.TextColor(p.MutedForeground))
					})
				}
			})
			rows := s.entries(c, b, width)
			ui.Dynamic(func() { rows.Get(); s.cursorKey.Get(); s.footer(c, b) })
		})
	})
}

func (s *State) places(c *ui.Context, b bindings) {
	p := theme.Of(c)
	groups, near := s.groups()
	for n, g := range groups {
		ui.Text(s.title(c, g, n == 0)).Key(g.key).Style(st.FontSize(kit.CaptionFont), st.SingleLine(true), st.Padding(10, 8, 4, 8), st.TextColor(p.MutedForeground))
		for i, loc := range g.items {
			label := placeName(c, loc)
			place := kit.Ghost(c, label, false).Key([2]any{g.key, i}).Style(st.Width(st.Fill), st.Height(30), st.PaddingX(8), st.Gap(8), st.Justify(st.Start))
			if s.loaded && loc.Path == near {
				place.Current(ui.CurrentLocation).Style(st.Background(p.Selected()))
			}
			place.Disabled(b.off.Get).Children(func() {
				ui.Icon(glyph(loc)).Style(st.FontSize(15), st.Shrink(0))
				ui.Text(label).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(1), st.MinWidth(0))
			}).OnClick(func() { s.navigate(loc.Path, push, 0) })
		}
	}
}

func (s *State) grip(band ui.Element) ui.Element {
	var start, origin ui.Point
	var held bool
	return band.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			start, origin, held = ev.Window, s.offset.Peek(), true
		case ui.PointerCancel:
			held = false
		case ui.PointerMove, ui.PointerRelease:
			if held {
				s.offset.Set(ui.Point{X: origin.X + ev.Window.X - start.X, Y: origin.Y + ev.Window.Y - start.Y})
				held = ev.Kind != ui.PointerRelease
			}
		}
	})
}

func (s *State) ask() {
	s.jump.open, s.jump.query = true, s.target
	s.jumpText.Set(s.target)
	s.jumpOpen.Set(true)
}

func (s *State) name(from string) {
	s.naming.open, s.naming.from, s.naming.value = true, from, from
	s.nameText.Set(from)
	s.createOpen.Set(true)
}

func (s *State) dialogs(c *ui.Context) {
	for open, flag := range map[*ui.Signal[bool]]*bool{s.createOpen: &s.naming.open, s.trashOpen: &s.trashing.open, s.jumpOpen: &s.jump.open} {
		ui.Watch(open.Get, func(on, _ bool) {
			*flag = on
			if !on && s.open && s.focus.Valid() {
				s.focus.Focus()
			}
		})
	}
	kit.Dialog(c, s.createOpen, func(panel ui.Element) {
		type labels struct{ title, field, cancel, save string }
		panel.Key("picker-name").Style(st.Width(400))
		ui.DynamicOn(func() labels {
			title := "directory_create"
			if s.naming.from != "" {
				title = "files_rename"
			}
			return labels{i18n.T(c, title), i18n.T(c, "directory_name"), i18n.T(c, "settings_cancel"), i18n.T(c, "settings_save")}
		}, func(text labels) {
			panel.Label(text.title)
			kit.DialogHeader(c, text.title)
			save := func() { s.naming.value = s.nameText.Peek(); s.saveName() }
			input := ui.TextInput(s.nameText).Placeholder(text.field).OnSubmit(save)
			input.Key("input").Label(text.field).Style(st.Width(st.Fill)).AutoFocus()
			kit.DialogFooter(c, func() {
				kit.Secondary(c, text.cancel).OnClick(func() { s.createOpen.Set(false) })
				kit.PrimaryBusy(c, text.save, false, false).OnClick(save)
			})
		})
	})
	ui.Dynamic(func() {
		if !s.trashOpen.Get() {
			return
		}
		label := i18n.T(c, "directory_trash")
		kit.AlertDialog(c, s.trashOpen, label, i18n.T(c, "directory_trash_confirm", "name", s.trashing.label), func(answer int) {
			if answer == 1 {
				s.manage(Action{Kind: "trash", Paths: []string{s.trashing.path}})
			}
		}, i18n.T(c, "settings_cancel"), label)
	})
	ui.Watch(s.jumpText.Get, func(query, _ string) { s.jump.query = query })
	ui.DynamicOn(func() string { return i18n.T(c, "directory_address") }, func(placeholder string) {
		kit.Command(c, "picker-go", s.jumpOpen, s.jumpText, ui.NewSignal(0), func() []kit.CommandItem {
			query := strings.TrimSpace(s.jumpText.Get())
			if query == "" {
				return nil
			}
			parts := strings.FieldsFunc(query, func(r rune) bool {
				return s.loaded && string(r) == s.listing.Separator || !s.loaded && (r == '/' || r == '\\')
			})
			label := query
			if len(parts) > 0 {
				label = strings.Join(parts, " › ")
			}
			return []kit.CommandItem{{ID: "target", Label: label, Icon: icons.Folder, Disabled: s.busy}}
		}, kit.CommandProps{Placeholder: placeholder}, func(int) { s.navigate(strings.TrimSpace(s.jumpText.Peek()), goTo, 0) })
	})
}

// Retry only the tiles that exceeded this frame's native icon budget.
func (s *State) deferIcon(c *ui.Context) {
	ready := ui.NewSignal(false)
	ui.OnCleanup(c.After(time.Millisecond, func() { ready.Set(true) }))
	ready.Get()
}
