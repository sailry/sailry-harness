//go:build mygo1

package sidebar

import (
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
	open     map[string]*ui.Signal[bool]
	revision *ui.Signal[uint64]
}

func New(d *viewmodel.Data, selected string) *State {
	order := int(SortUpdated)
	return &State{Data: d, Selected: selected, Sort: &order, more: map[string]bool{}, Picker: &picker.State{}, viewState: viewState{open: map[string]*ui.Signal[bool]{}, revision: ui.NewSignal(uint64(0))}}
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
		Key:    "sessions",
		Header: func() { ui.Dynamic(func() { s.revision.Get(); s.workspaceHeader(c, sections.Get()) }) },
		Footer: func() { ui.Dynamic(func() { s.revision.Get(); s.footer(c) }) },
	}.DrawGrouped(c, func() {
		ui.Show(func() bool { return len(sections.Get()) > 0 || len(pinned.Get()) > 0 }, func() {
			ui.Column().Key("session-groups").Style(st.MaxHeight(st.Percent(45)), st.Shrink(0), st.Gap(14)).Children(func() {
				ui.Dynamic(func() { s.sections(c, sections.Get(), true) })
				ui.Show(func() bool { return len(pinned.Get()) > 0 }, func() {
					section(c, s, "pinned", i18n.T(c, "sidebar_pinned"), nil, func() {
						ui.Column().Style(st.Gap(rowGap)).Children(func() {
							ui.For(func() []*preview.Conversation {
								list := pinned.Get()
								n, _ := Window(len(list), s.more["pinned"])
								return list[:n]
							}, selectionKey, func(cv *preview.Conversation) { s.conversation(c, cv, rowPinned) })
							ui.Dynamic(func() {
								if _, more := Window(len(pinned.Get()), s.more["pinned"]); more {
									s.moreButton(c, "pinned", pinnedIndent)
								}
							})
						})
					})
				})
				ui.Dynamic(func() { s.sections(c, sections.Get(), false) })
			})
			ui.Box().Key("project-divider").Style(st.Height(1), st.Shrink(0), st.MarginX(12), st.Background(func() st.Color { return theme.Of(c).WorkspaceBorder() })).PassThrough(true)
		})
		section(c, s, "projects", i18n.T(c, "projects"), &add{label: "project_add", run: func() { s.OpenEditor(nil) }}, func() {
			ui.Column().Style(st.Gap(kit.SidebarRowGap)).Children(func() {
				ui.For(func() []*preview.Project { s.revision.Get(); return s.projects() }, func(pr *preview.Project) string { return pr.Host + "/" + pr.ID }, func(pr *preview.Project) {
					s.project(c, pr)
				})
			})
		})
	})
}

// Keep each disclosure and session button alive when only the active selection
// changes. MyGo needs the same pointer target for both clicks of a rename.
func (s *State) project(c *ui.Context, pr *preview.Project) {
	type header struct {
		name, icon, color   string
		offline, expandable bool
		synced              int64
		status              preview.Status
	}
	rows := ui.NewMemoFunc(func() []projectRow {
		s.revision.Get()
		return s.projectRows(pr)
	}, func(a, b []projectRow) bool { return a == nil && b == nil })
	ui.DynamicOn(func() header {
		h := header{name: pr.Name, icon: pr.Icon, color: pr.Color, offline: pr.Offline,
			expandable: len(rows.Get()) > 0, synced: pr.LastSyncedAt.UnixNano(), status: projectStatus(pr)}
		return h
	}, func(h header) {
		var children func()
		if h.expandable {
			children = func() {
				kit.SidebarTree(c, func() {
					key := pr.Host + "/" + pr.ID
					ui.For(func() []projectRow {
						list := rows.Get()
						n, _ := Window(len(list), s.more[key])
						return list[:n]
					}, func(row projectRow) string {
						if row.conversation != nil {
							return selectionKey(row.conversation)
						}
						return "terminal/" + row.terminal.ID
					}, func(row projectRow) {
						if row.conversation != nil {
							s.conversation(c, row.conversation, rowTree)
						} else {
							s.terminal(c, *row.terminal, row.title)
						}
					})
					ui.Dynamic(func() {
						if _, more := Window(len(rows.Get()), s.more[key]); more {
							s.moreButton(c, key, treeIndent)
						}
					})
				})
			}
		}
		s.DirectoryProject(c, pr, false, nil, children)
	})
}

func (s *State) changed() {
	s.Refresh()
	if s.Changed != nil {
		s.Changed()
	}
}
