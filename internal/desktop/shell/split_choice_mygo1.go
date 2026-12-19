//go:build mygo1

package shell

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

// Observe the capture phase once: selectable messages and an empty editor
// can both take Shift+arrow before a bubbling shortcut reaches their pane.
func (a *App) splitShortcut(c *ui.Context, anchor ui.Element, from panes.Target) {
	open := ui.NewSignal(false)
	query := ui.NewSignal("")
	selected := ui.NewSignal(0)
	var side panes.Placement
	var node string
	var initial []panes.Kind
	valid := func() bool {
		return a.projectsEnabled && a.FocusedConversation() == from.ID && a.paneSession(from) != nil && a.Sidebar.SelectedNode() == node
	}
	anchor.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown || ev.Repeat || ev.Mods != ui.Cmd|ui.Shift || !anchor.FocusWithin() {
			return
		}
		direction := panes.Center
		for _, split := range splitKeys {
			if split.key == ev.Key {
				direction = split.at
				break
			}
		}
		if direction == panes.Center {
			return
		}
		if c.FocusTakesText() {
			draft := a.DraftComposer(from.ID)
			if draft == nil || !draft.EmptyDraftFocused(c) {
				return
			}
		}
		node, side = a.Sidebar.SelectedNode(), direction
		if !valid() || !a.splitAllowed(c, from, side) {
			return
		}
		if !c.FocusTakesText() {
			anchor.Focus(ui.FocusOptions{PreventScroll: true})
		}
		initial, _ = a.splitOptions(c, from)
		if len(initial) == 1 {
			a.newConversationBeside(c, from, side)
			a.Notify()
			return
		}
		query.Set("")
		selected.Set(0)
		open.Set(true)
	})
	// Close on disconnect or a changed selection, rather than silently
	// assigning the highlighted row to a different launcher.
	ui.Watch(func() bool {
		if !open.Get() {
			return true
		}
		a.Observe()
		if !valid() {
			return false
		}
		kinds, _ := a.splitOptions(c, from)
		return slices.Equal(kinds, initial)
	}, func(ok, _ bool) {
		if !ok {
			open.Set(false)
		}
	})
	var rows []kit.CommandItem
	kit.Command(c, "split-beside", open, query, selected, func() []kit.CommandItem {
		filter := strings.ToLower(strings.TrimSpace(query.Get()))
		_, options := a.splitOptions(c, from)
		rows = make([]kit.CommandItem, 0, len(initial))
		for _, kind := range initial {
			if item := options[kind].item; strings.Contains(strings.ToLower(item.Label), filter) {
				rows = append(rows, item)
			}
		}
		return rows
	}, kit.CommandProps{Placeholder: i18n.T(c, "search"), Empty: i18n.T(c, "connection_search_empty")}, func(i int) {
		open.Set(false)
		if !valid() || !a.splitAllowed(c, from, side) {
			return
		}
		// Never retain a runtime or creation closure across model changes.
		kinds, options := a.splitOptions(c, from)
		if !slices.Equal(kinds, initial) {
			return
		}
		kind := panes.Kind(rows[i].ID)
		if kind == panes.Session {
			a.newConversationBeside(c, from, side)
		} else if opt := options[kind]; opt.create != nil {
			if target, ok := opt.create(); ok && target != "" && opt.pane.Exists(a, target) {
				a.panes.enlarged = panes.Target{}
				a.dropPane(c, from, panes.Target{Kind: kind, ID: target}, "", side)
			}
		}
		a.Notify()
	})
}
