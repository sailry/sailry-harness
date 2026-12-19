//go:build !mygo1

package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

// MyGo builds the menu again when an item is chosen. Keep the press target,
// not the current hover or a pointer into a mutable slice of nodes.
type nodeMenuTarget struct {
	canvas, id, kind string
	members          []string
}

func (e *editor) menuReady(canvas *model.Canvas) bool {
	t := e.tab
	if t == nil || &t.canvas != canvas || e.canvasID != canvas.ID || e.zoom <= 0 || e.drag != nil {
		return false
	}
	if t.inline != nil || t.loading || t.deleting || t.importing || t.recovery.blocked() {
		return false
	}
	p := t.owner
	return p == nil || (p.workspace != nil && p.current == p && p.active == t && p.dialog == nil && p.picker == nil)
}

func (e *editor) targetMenu(canvas *model.Canvas, ev ui.InputEvent) {
	e.menu = nodeMenuTarget{}
	if !e.menuReady(canvas) || ev.Canceled {
		return
	}
	id, _ := e.hit(canvas.Nodes, ev.X, ev.Y)
	t := e.tab
	n := t.node(id)
	if n == nil {
		return
	}
	// Preserve a multi-selection only for grouping its own members. All
	// single-node commands, especially removal, address just the hit node.
	if t.selected != e.primary || !e.selected[id] {
		e.selectOnly(id)
	}
	t.selected, e.primary = id, id
	e.menu = nodeMenuTarget{canvas: canvas.ID, id: id, kind: n.Kind}
	if t.canGroup() {
		e.menu.members = e.selectedIDs(canvas, id)
	}
}

func (e *editor) nodeMenu(c *ui.Context, m *ui.Menu, canvas *model.Canvas, edit func(string)) {
	t, target := e.tab, e.menu
	if target.id == "" || !e.menuReady(canvas) || canvas.ID != target.canvas || t.selected != target.id || e.primary != target.id {
		return
	}
	n := t.node(target.id)
	if n == nil || n.Kind != target.kind {
		return
	}
	if edit != nil && m.Item(i18n.T(c, "creative_edit")).Chosen() {
		edit(target.id)
		return
	}
	if n.Kind == "text" {
		if m.Item(i18n.T(c, "workspace_rename")).Chosen() {
			t.beginInline(target.id, false)
			return
		}
	} else if m.Item(i18n.T(c, "creative_text")).Chosen() {
		t.beginInline(target.id, true)
		return
	}
	m.Separator()
	if n.Kind == "frame" {
		if m.Item(i18n.T(c, "creative_ungroup")).ID("ungroup:" + target.id).Chosen() {
			t.ungroup()
		}
		return
	}
	if len(target.members) > 1 && m.Item(i18n.T(c, "creative_group")).Chosen() {
		if slices.Equal(target.members, e.selectedIDs(canvas, target.id)) {
			t.group(c)
		}
		return
	}
	if m.Item(i18n.T(c, "creative_remove")).ID("remove:" + target.id).Danger().Chosen() {
		t.removeNode(target.id)
	}
}
