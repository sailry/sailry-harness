package desktop

import "github.com/sailry/sailry-harness/modules/creative-space/model"

// Only card drags resolve a destination. Look through cards (including the
// dragged ones) and use the frontmost frame under the pointer, not its center.
func (e *editor) dropFrame(nodes []model.Node, x, y float32) string {
	for i := len(nodes) - 1; i >= 0; i-- {
		n := nodes[i]
		if n.Kind == "frame" && e.rect(n).Contains(x, y) {
			return n.ID
		}
	}
	return ""
}

// Resolve positions and membership together so even a size-limit failure
// cannot leave a partially moved selection or a dangling parent.
func (d *editorDrag) result(canvas model.Canvas) model.Canvas {
	next := canvas.Clone()
	var target *model.Node
	for i, n := range canvas.Nodes {
		next.Nodes[i] = d.preview(n)
		if n.ID == d.drop && n.Kind == "frame" {
			target = &next.Nodes[i]
		}
	}
	if d.cardsOnly {
		for i := range next.Nodes {
			n := &next.Nodes[i]
			if !d.moving[n.ID] || n.Kind == "frame" {
				continue
			}
			// Only grow for newly attached cards that actually protrude.
			// Legacy frames may have less padding than newly created ones.
			if target != nil && n.Parent != target.ID &&
				(n.X < target.X || n.Y < target.Y || n.X+n.W > target.X+target.W || n.Y+n.H > target.Y+target.H) {
				model.ExpandFrame(target, *n)
			}
			n.Parent = d.drop
		}
	}
	return next
}
