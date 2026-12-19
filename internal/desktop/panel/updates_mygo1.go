//go:build mygo1

package panel

import "github.com/egoist/mygo/ui"

// The host can update the model before any view is mounted. Allocate a
// revision only on the first subscription, not for parked project data.
type panelUpdates struct {
	revision          *ui.Signal[uint64]
	path, scope, file string
	fileRevision      uint64
	dirty             map[string]bool
}

func (u *panelUpdates) read() {
	if u.revision == nil {
		u.revision = ui.NewSignal(uint64(0))
	}
	u.revision.Get()
}
func (u *panelUpdates) notify() {
	if u.revision != nil {
		u.revision.Set(u.revision.Peek() + 1)
	}
}

// Refresh publishes changes made by the shell or a live resource on the UI thread.
func (s *State) Refresh() {
	if s == nil {
		return
	}
	s.updates.notify()
	s.pr.Refresh()
}

// Refresh publishes changes to a project shared by the page and the panel.
func (pr *Project) Refresh() {
	if pr != nil {
		pr.updates.notify()
		if tree, ok := pr.fileBrowser.(interface{ RefreshFiles() }); ok {
			u := &pr.updates
			var revision uint64
			if pr.FileDirectory.Revision != nil {
				revision = pr.FileDirectory.Revision()
			}
			changed := u.fileRevision != revision || u.file != pr.Files.File()
			u.fileRevision, u.file = revision, pr.Files.File()
			dirty := 0
			for path, item := range pr.Files.items {
				if item.dirty {
					dirty++
					if !u.dirty[path] {
						changed = true
					}
				}
			}
			if changed || dirty != len(u.dirty) {
				clear(u.dirty)
				if dirty > 0 {
					if u.dirty == nil {
						u.dirty = make(map[string]bool)
					}
					for path, item := range pr.Files.items {
						if item.dirty {
							u.dirty[path] = true
						}
					}
				}
				tree.RefreshFiles()
			}
		}
		if git, ok := pr.gitWorkspace.State.(interface{ GitSelectionChanged() }); ok {
			if pr.updates.path != pr.Git.Change() || pr.updates.scope != pr.Git.Scope() {
				pr.updates.path, pr.updates.scope = pr.Git.Change(), pr.Git.Scope()
				git.GitSelectionChanged()
			}
		}
	}
}

type focusTarget = ui.Element

func focusedWithin(_ *ui.Context, el focusTarget) bool { return el.Valid() && el.FocusWithin() }
func focusElement(_ *ui.Context, el *focusTarget) {
	if el.Valid() {
		el.Focus()
	}
}
func newFileScroll() ui.ScrollState               { return *ui.NewScrollState() }
func revealLine(state *ui.ScrollState, y float32) { state.ScrollTo(0, y) }

func clipboardText(c *ui.Context) string { return c.Clipboard().Text() }
