package desktop

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

// Use the same selection identity check as selectedIDs without allocating a
// snapshot on every toolbar render. Existing frames cannot be nested.
func (t *canvasTab) canGroup() bool {
	e := &t.editor
	if t.deleting || t.loading || t.importing || t.recovery.blocked() || e.drag != nil || t.selected == "" || e.canvasID != t.canvas.ID || e.primary != t.selected {
		return false
	}
	primary, other := false, false
	for i := range t.canvas.Nodes {
		n := &t.canvas.Nodes[i]
		if n.ID != t.selected && !e.selected[n.ID] {
			continue
		}
		if n.Kind == "frame" {
			return false
		}
		if n.ID == t.selected {
			primary = true
		} else {
			other = true
		}
	}
	return primary && other
}

func (t *canvasTab) group(c *ui.Context) {
	if !t.finishInline(c, false) || !t.canGroup() {
		return
	}
	next := t.canvas.Clone()
	frame := model.Node{ID: model.NewID(), Kind: "frame"}
	used := make(map[string]bool)
	for i := range next.Nodes {
		n := &next.Nodes[i]
		used[n.Name] = true
		if n.ID == t.selected || t.editor.selected[n.ID] {
			n.Parent = frame.ID
			model.ExpandFrame(&frame, *n)
		}
	}
	base := i18n.T(c, "creative_frame")
	for i := 1; ; i++ {
		frame.Name = base + " " + strconv.Itoa(i)
		if !used[frame.Name] {
			break
		}
	}
	next.Nodes = append(next.Nodes, frame)
	if next.Validate() != nil {
		if t.owner != nil {
			t.owner.notice(c, "creative_invalid", true)
		}
		return
	}
	before := t.canvas
	t.canvas, t.selected = next, frame.ID
	t.editor.selectOnly(frame.ID)
	t.checkpoint(before)
}

func (t *canvasTab) ungroup() {
	if t.deleting || t.loading || t.importing || t.recovery.blocked() || t.editor.drag != nil || !t.finishInline(nil, false) {
		return
	}
	frame := t.node(t.selected)
	if frame == nil || frame.Kind != "frame" {
		return
	}
	var members []string
	for _, n := range t.canvas.Nodes {
		if n.Parent == frame.ID {
			members = append(members, n.ID)
		}
	}
	// removeNode releases members in place and removes only incident edges.
	t.removeNode(frame.ID)
	t.editor.selectOnly("")
	for _, id := range members {
		if t.selected == "" {
			t.selected, t.editor.primary = id, id
		}
		t.editor.selected[id] = true
	}
}
