package sidebar

import (
	"slices"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/picker"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

type viewState struct {
	open            map[string]*ui.Signal[bool]
	revision        *ui.Signal[uint64]
	metricsRevision *ui.Signal[uint64]
}

func New(d *viewmodel.Data, selected string) *State {
	order := int(SortUpdated)
	return &State{Data: d, Selected: selected, Sort: &order, more: map[string]bool{}, Picker: &picker.State{}, viewState: viewState{open: map[string]*ui.Signal[bool]{}, revision: ui.NewSignal(uint64(0)), metricsRevision: ui.NewSignal(uint64(0))}}
}

// Refresh publishes changes to the shell's plain models on the UI thread.
// Navigation and Dialogs observe the same revision, even when only one is mounted.
func (s *State) Refresh() {
	if s.revision != nil {
		s.revision.Set(s.revision.Peek() + 1)
	}
}
func (s *State) trackEditor() {
	if s.revision != nil {
		s.revision.Get()
	}
}
func (s *State) sectionRowOpened(key string, initial bool) *ui.Signal[bool] {
	if s.open[key] == nil {
		s.open[key] = ui.NewSignal(initial)
	}
	return s.open[key]
}
func (s *State) opened(key string) *ui.Signal[bool] { return s.sectionRowOpened(key, true) }
func (s *State) expanded(key string) bool           { return s.opened(key).Peek() }
func (s *State) expand(key string)                  { s.opened(key).Set(true) }
func (s *State) Collapsed() []string {
	var ids []string
	for _, pr := range s.Data.Projects {
		if !s.expanded("project/" + pr.ID) {
			ids = append(ids, pr.ID)
		}
	}
	return ids
}
func (s *State) SetCollapsed(ids []string) {
	for _, id := range ids {
		s.opened("project/" + id).Set(false)
	}
}
func (s *State) Reveal(id string) { s.expand("projects"); s.expand("project/" + id) }

func View(c *ui.Context, s *State) { Navigation(c, s); Dialogs(c, s) }

// For also compares the item behind each key. Feed it only IDs so that a
// freshly projected graph cannot retire a pressed button. Each binding or
// action resolves its own current item through the shared index.
func forSidebarRows[T any](source func() []T, key func(T) string, draw func(func() T)) {
	type index struct {
		keys   []string
		values map[string]T
	}
	items := ui.NewMemoFunc(func() index {
		list := source()
		out := index{make([]string, len(list)), make(map[string]T, len(list))}
		for i, item := range list {
			k := key(item)
			out.keys[i] = k
			out.values[k] = item
		}
		return out
	}, nil)
	keys := ui.NewMemoFunc(func() []string { return items.Get().keys }, slices.Equal[[]string])
	ui.For(keys.Get, func(k string) string { return k }, func(k string) {
		// During removal a child binding may run before For retires its row.
		var last T
		draw(func() T {
			if item, ok := items.Get().values[k]; ok {
				last = item
			}
			return last
		})
	})
}

// Navigation mounts the frame and independent scroll panes once. Refreshing
// the shell updates their contents without replacing the window or dialogs.
func Navigation(c *ui.Context, s *State) {
	sections := ui.NewMemoFunc(func() []Section {
		s.revision.Get()
		if s.Sections != nil {
			return s.Sections(c)
		}
		return nil
	}, func(a, b []Section) bool { return a == nil && b == nil })
	pinned := ui.NewMemoFunc(func() []*preview.Conversation { s.revision.Get(); return s.pinned() }, func(a, b []*preview.Conversation) bool { return a == nil && b == nil })
	ui.Effect(func() {
		s.revision.Get()
		s.terminalName = i18n.T(c, "terminal")
		s.current = s.Current()
		s.syncRows(s.rowCurrent())
	})
	kit.SidebarPane{
		Key: "sessions",
		Header: func() {
			hint := ui.NewMemo(func() string { s.revision.Get(); return s.NewChatHint })
			ui.Dynamic(func() { s.workspaceHeader(c, sections.Get, hint.Get()) })
		},
		Footer: func() { s.footer(c) },
	}.DrawGrouped(c, func() {
		ui.Show(func() bool { return len(sections.Get()) > 0 || len(pinned.Get()) > 0 }, func() {
			ui.Column().Key("session-groups").Style(st.MaxHeight(st.Percent(45)), st.Shrink(0), st.Gap(14)).Children(func() {
				s.sections(c, sections.Get, true)
				ui.Show(func() bool { return len(pinned.Get()) > 0 }, func() {
					section(c, s, "pinned", i18n.T(c, "sidebar_pinned"), nil, func() {
						ui.Column().Style(st.Gap(rowGap)).Children(func() {
							forSidebarRows(func() []*preview.Conversation {
								list := pinned.Get()
								n, _ := Window(len(list), s.more["pinned"])
								return list[:n]
							}, selectionKey, func(current func() *preview.Conversation) { s.conversation(c, current, nil, rowPinned) })
							s.moreControl(c, "pinned", pinnedIndent, func() int { return len(pinned.Get()) })
						})
					})
				})
				s.sections(c, sections.Get, false)
			})
			ui.Box().Key("project-divider").Style(st.Height(1), st.Shrink(0), st.MarginX(12), st.Background(func() st.Color { return theme.Of(c).WorkspaceBorder() })).PassThrough(true)
		})
		section(c, s, "projects", i18n.T(c, "projects"), &add{label: "project_add", run: func() { s.OpenEditor(nil) }}, func() {
			ui.Column().Style(st.Gap(kit.SidebarRowGap)).Children(func() {
				forSidebarRows(func() []*preview.Project { s.revision.Get(); return s.projects() }, func(pr *preview.Project) string { return pr.Host + "/" + pr.ID }, func(current func() *preview.Project) {
					s.project(c, current)
				})
			})
		})
	})
}

// Keep each disclosure and session button alive when only the active selection
// changes. MyGo needs the same pointer target for both clicks of a rename.
func (s *State) project(c *ui.Context, current func() *preview.Project) {
	type header struct {
		name, icon, color   string
		offline, expandable bool
		synced              int64
		status              preview.Status
	}
	rows := ui.NewMemoFunc(func() []projectRow {
		s.revision.Get()
		return s.projectRows(current())
	}, func(a, b []projectRow) bool { return a == nil && b == nil })
	ui.DynamicOn(func() header {
		pr := current()
		h := header{name: pr.Name, icon: pr.Icon, color: pr.Color, offline: pr.Offline,
			expandable: len(rows.Get()) > 0, status: projectStatus(pr)}
		if pr.Offline {
			h.synced = pr.LastSyncedAt.UnixNano()
		}
		return h
	}, func(h header) {
		pr := ui.Untrack(current)
		var children func()
		if h.expandable {
			children = func() {
				kit.SidebarTree(c, func() {
					key := pr.Host + "/" + pr.ID
					forSidebarRows(func() []projectRow {
						list := rows.Get()
						n, _ := Window(len(list), s.more[key])
						return list[:n]
					}, func(row projectRow) string {
						if row.conversation != nil {
							return selectionKey(row.conversation)
						}
						return "terminal/" + row.terminal.ID
					}, func(item func() projectRow) {
						if ui.Untrack(item).conversation != nil {
							s.conversation(c, func() *preview.Conversation { return item().conversation }, current, rowTree)
							return
						}
						type terminalView struct {
							terminal Terminal
							title    string
							selected bool
						}
						ui.DynamicOn(func() terminalView {
							row := item()
							return terminalView{*row.terminal, row.title, s.Terminal == row.terminal.ID}
						}, func(v terminalView) { s.terminal(c, v.terminal, v.title) })
					})
					s.moreControl(c, key, treeIndent, func() int { return len(rows.Get()) })
				})
			}
		}
		s.directoryProjectRow(c, current, false, nil, nil, children)
	})
}

func (s *State) changed() {
	s.Refresh()
	if s.Changed != nil {
		s.Changed()
	}
}

func (s *State) moreControl(c *ui.Context, key string, indent float32, count func() int) {
	type page struct{ visible, expanded bool }
	state := ui.NewMemo(func() page { _, more := Window(count(), s.more[key]); return page{more, s.more[key]} })
	ui.Dynamic(func() {
		if state.Get().visible {
			s.moreButton(c, key, indent)
		}
	})
}
