package desktop

import (
	"slices"

	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// A tab owns its editor and draft. The committed copy only advances after a
// successful read or write, never from a newer revision in a list response.
type canvasTab struct {
	importing                 bool
	inline                    *inlineEdit
	editor                    editor
	canvas                    model.Canvas
	committed                 model.Canvas
	selected                  string
	undo, redo                []model.Canvas
	owner                     *projectState
	recovery                  recoveryState
	autosave                  autosaveState
	saving, deleting, loading bool
}

func sameContents(a, b model.Canvas) bool {
	return a.Name == b.Name && slices.Equal(a.Nodes, b.Nodes) && slices.Equal(a.Edges, b.Edges)
}

// Undo can return to the old base while the Node has already advanced it.
// Until the write is settled, closing the tab must still protect that draft.
func (t *canvasTab) dirty() bool {
	return t.autosave.inflight != nil || !sameContents(t.canvas, t.committed)
}

func (t *canvasTab) checkpoint(before model.Canvas) {
	if sameContents(before, t.canvas) {
		return
	}
	if len(t.undo) == 32 {
		t.undo = slices.Delete(t.undo, 0, 1)
	}
	t.undo = append(t.undo, before)
	t.redo = nil
	t.changed()
}

func (t *canvasTab) changed() {
	t.checkSelection()
	if t.owner != nil {
		t.owner.schedule(t)
	}
}

func (t *canvasTab) undoLast()        { t.step(&t.undo, &t.redo) }
func (t *canvasTab) canRedo() bool    { return len(t.redo) != 0 && !t.deleting }
func (t *canvasTab) redoChange() bool { return t.step(&t.redo, &t.undo) }

func (t *canvasTab) step(from, to *[]model.Canvas) bool {
	t.finishInline(nil, false)
	n := len(*from)
	if n == 0 || t.deleting {
		return false
	}
	*to = append(*to, t.canvas)
	rev := t.canvas.Revision
	t.canvas = (*from)[n-1]
	t.canvas.Revision = rev
	*from = slices.Delete(*from, n-1, n)
	t.changed()
	return true
}

func (t *canvasTab) checkSelection() {
	if t.selected != "" && !slices.ContainsFunc(t.canvas.Nodes, func(n model.Node) bool { return n.ID == t.selected }) {
		t.selected = ""
	}
}

// Removing a frame releases its members in place. Positions are absolute.
func (t *canvasTab) removeNode(id string) {
	t.finishInline(nil, false)
	if id == "" || t.deleting {
		return
	}
	before := t.canvas.Clone()
	t.canvas.Nodes = slices.DeleteFunc(t.canvas.Nodes, func(n model.Node) bool { return n.ID == id })
	for i := range t.canvas.Nodes {
		if t.canvas.Nodes[i].Parent == id {
			t.canvas.Nodes[i].Parent = ""
		}
	}
	t.canvas.Edges = slices.DeleteFunc(t.canvas.Edges, func(e model.Edge) bool { return e.From == id || e.To == id })
	t.checkpoint(before)
}
