//go:build mygo1

package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h *windowViewHost) projectActions() view.ProjectActions {
	r := h.runtime
	active := func() bool {
		return h.open() && !r.App.DemoOn() && r.controller.Connected() && r.App.Sidebar.Actions != nil
	}
	current := func(id protocol.ProjectID) *viewmodel.Project {
		if !active() || id == (protocol.ProjectID{}) {
			return nil
		}
		for _, p := range r.App.Data.Projects {
			if p.Host == r.controller.Target().String() && p.ID == id.String() && !p.Offline {
				return p
			}
		}
		return nil
	}
	directory := func(c *ui.Context, title string, menu func(protocol.ProjectID, *ui.Menu) bool, children func(protocol.ProjectID, bool)) {
		if c == nil || children == nil || !h.open() {
			return
		}
		var create func()
		if active() && r.App.Sidebar.Actions.SaveProject != nil {
			create = func() { r.App.Sidebar.OpenEditorAtHost(r.controller.Target().String()); r.wake() }
		}
		var extra func(string, *ui.Menu) bool
		if menu != nil {
			extra = func(raw string, m *ui.Menu) bool {
				id, err := protocol.ParseProjectID(raw)
				if err != nil || !menu(id, m) {
					return false
				}
				r.wake()
				return true
			}
		}
		r.App.Sidebar.ProjectDirectoryMenu(c, title, r.controller.Target().String(), create, extra, func(raw string, archived bool) {
			if id, err := protocol.ParseProjectID(raw); err == nil {
				children(id, archived)
			}
		})
	}
	return view.ProjectActions{
		DrawDirectory: func(c *ui.Context, title string, children func(protocol.ProjectID, bool)) {
			directory(c, title, nil, children)
		},
		DrawDirectoryMenu: directory,
		DrawDirectoryWith: func(c *ui.Context, o view.DirectoryOptions) {
			if c == nil || o.Children == nil || !h.open() {
				return
			}
			var actions func(style.Color)
			if o.Actions != nil {
				actions = func(color style.Color) { o.Actions(c, color) }
			}
			var extra func(string, *ui.Menu) bool
			if o.Menu != nil {
				extra = func(raw string, m *ui.Menu) bool {
					id, err := protocol.ParseProjectID(raw)
					if err != nil || !o.Menu(id, m) {
						return false
					}
					r.wake()
					return true
				}
			}
			var before func()
			if o.Before != nil {
				before = func() { o.Before(c) }
			}
			var filter func(string) (bool, bool)
			if o.Filter != nil {
				filter = func(raw string) (bool, bool) {
					id, err := protocol.ParseProjectID(raw)
					if err != nil {
						return false, false
					}
					return o.Filter(id)
				}
			}
			r.App.Sidebar.ProjectDirectoryWith(c, o.Title, r.controller.Target().String(), actions, extra, func(raw string) {
				if id, err := protocol.ParseProjectID(raw); err == nil {
					o.Children(id)
				}
			}, before, filter)
		},
		DrawRow: func(c *ui.Context, id protocol.ProjectID, selected bool, selectProject, children func()) bool {
			if c == nil || !h.open() || id == (protocol.ProjectID{}) {
				return false
			}
			for _, p := range r.App.Data.Projects {
				if p.Host == r.controller.Target().String() && p.ID == id.String() {
					r.App.Sidebar.DirectoryProject(c, p, selected, selectProject, children)
					return true
				}
			}
			return false
		},
		Create: func() bool {
			if !active() || r.App.Sidebar.Actions.SaveProject == nil {
				return false
			}
			r.App.Sidebar.OpenEditorAtHost(r.controller.Target().String())
			r.wake()
			return true
		},
		Edit: func(id protocol.ProjectID) bool {
			p := current(id)
			if p == nil || r.App.Sidebar.Actions.SaveProject == nil {
				return false
			}
			r.App.Sidebar.OpenEditor(p)
			r.wake()
			return true
		},
		AskRemove: func(c *ui.Context, id protocol.ProjectID) bool {
			p := current(id)
			if c == nil || p == nil || r.App.Sidebar.Actions.RemoveProject == nil {
				return false
			}
			r.App.Sidebar.AskRemove(c, p)
			r.wake()
			return true
		},
	}
}
