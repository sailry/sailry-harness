package desktop

import (
	"slices"

	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func (t *canvasTab) setParent(id, parent string) {
	n := t.node(id)
	if n == nil || n.Kind == "frame" || n.Parent == parent {
		return
	}
	before := t.canvas.Clone()
	n.Parent = parent
	if parent != "" {
		model.Place(&t.canvas, n)
	}
	if t.canvas.Validate() != nil {
		t.canvas = before
		return
	}
	t.editor.reveal(*n)
	t.checkpoint(before)
}

func (t *canvasTab) toggleEdge(edge model.Edge) {
	next := t.canvas.Clone()
	if i := slices.Index(next.Edges, edge); i >= 0 {
		next.Edges = slices.Delete(next.Edges, i, i+1)
	} else {
		next.Edges = append(next.Edges, edge)
	}
	if next.Validate() != nil {
		return
	}
	before := t.canvas
	t.canvas = next
	t.checkpoint(before)
}
