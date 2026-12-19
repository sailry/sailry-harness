package shell

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

// Only modules that can create a surface from this conversation participate.
// Same-kind Split (e.g. duplicating a terminal) is a separate operation.
func (a *App) splitShortcut(c *ui.Context, anchor ui.Element, from panes.Target) {
	// MyGo routes selection keys to editable and selectable text before
	// Element.Shortcut. Record the direction inside this pane only and
	// consume it once, even when the normal shortcut also fires.
	pending := ui.Local(anchor, "split-key", func() panes.Placement { return panes.Center })
	anchor.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown || ev.Repeat || ev.Mods != ui.Cmd|ui.Shift {
			return
		}
		for _, k := range splitKeys {
			if ev.Key == k.key {
				*pending = k.at
			}
		}
	})
	side := *pending
	*pending = panes.Center
	for _, k := range splitKeys {
		if anchor.Shortcut(ui.Cmd|ui.Shift, k.key) && !c.ShortcutRepeated() {
			side = k.at
		}
	}
	if side == panes.Center || !anchor.FocusWithin() {
		return
	}
	if c.FocusTakesText() {
		draft := a.DraftComposer(from.ID)
		if draft == nil || !draft.EmptyDraftFocused(c) {
			return
		}
	}
	node := a.Sidebar.SelectedNode()
	valid := func() bool {
		return a.projectsEnabled && a.FocusedConversation() == from.ID && a.Data.Find(from.ID) != nil && a.Sidebar.SelectedNode() == node
	}
	if !valid() || !a.splitAllowed(c, from, side) {
		return
	}
	// A read-only paragraph can start a selection on Shift+arrow. Make the
	// pane the command's opener rather than leaving that selection active.
	if !c.FocusTakesText() {
		anchor.Focus(ui.FocusOptions{PreventScroll: true})
	}
	open, query, selected := true, "", 0
	var initial []panes.Kind
	a.SetWorkspaceOverlay(func(c *ui.Context) bool {
		if !open || !valid() {
			return false
		}
		// Resolve launchers each frame. Never retain a runtime across a disconnect
		// or let an old selection choose a different module.
		kinds, options := a.splitOptions(c, from)
		if initial == nil {
			if len(kinds) == 1 {
				a.newConversationBeside(c, from, side)
				return false
			}
			initial = kinds
		} else if !slices.Equal(kinds, initial) {
			return false
		}

		filter := strings.ToLower(strings.TrimSpace(query))
		items := make([]kit.CommandItem, 0, len(kinds))
		for _, kind := range kinds {
			item := options[kind].item
			if strings.Contains(strings.ToLower(item.Label), filter) {
				items = append(items, item)
			}
		}
		kit.Command(c, "split-beside", &open, &query, &selected, items, kit.CommandProps{
			Placeholder: i18n.T(c, "search"), Empty: i18n.T(c, "connection_search_empty"),
		}, func(i int) {
			open = false
			kind := panes.Kind(items[i].ID)
			if kind == panes.Session {
				a.newConversationBeside(c, from, side)
				return
			}
			if !a.splitAllowed(c, from, side) {
				return
			}
			opt := options[kind]
			if target, ok := opt.create(); ok && target != "" && opt.pane.Exists(a, target) {
				a.panes.enlarged = panes.Target{}
				a.dropPane(c, from, panes.Target{Kind: kind, ID: target}, "", side)
			}
		})
		return open
	}, nil)
}

type splitOption struct {
	item   kit.CommandItem
	pane   *WorkspacePane
	create func() (string, bool)
}

func (a *App) splitOptions(c *ui.Context, from panes.Target) ([]panes.Kind, map[panes.Kind]splitOption) {
	kinds := []panes.Kind{panes.Session}
	options := map[panes.Kind]splitOption{
		panes.Session: {item: kit.CommandItem{ID: string(panes.Session), Label: i18n.T(c, "workspace_new_session"), Icon: icons.Chat}},
	}
	for kind, pane := range a.workspacePanes {
		if pane.Beside == nil {
			continue
		}
		if label, create := pane.Beside(a, c, from.ID); label != "" && create != nil {
			kinds = append(kinds, kind)
			options[kind] = splitOption{item: kit.CommandItem{ID: string(kind), Label: label, Icon: pane.Icon}, pane: pane, create: create}
		}
	}
	slices.Sort(kinds[1:])
	return kinds, options
}
