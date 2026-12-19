//go:build mygo1

package panel

import "github.com/egoist/mygo/ui"

// The host can update the model before any view is mounted. Allocate a
// revision only on the first subscription, not for parked project data.
type panelUpdates struct{ revision *ui.Signal[uint64] }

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
	}
}

type focusTarget = ui.Element

func focusedWithin(_ *ui.Context, el focusTarget) bool { return el.Valid() && el.FocusWithin() }
func focusElement(_ *ui.Context, el focusTarget) {
	if el.Valid() {
		el.Focus()
	}
}
func newFileScroll() ui.ScrollState               { return *ui.NewScrollState() }
func revealLine(state *ui.ScrollState, y float32) { state.ScrollTo(0, y) }

func clipboardText(c *ui.Context) string { return c.Clipboard().Text() }
