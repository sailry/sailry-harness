package desktop

import "github.com/sailry/sailry-harness/modules/creative-space/model"

// Merge from the last acknowledged document, never from a list revision.
// Preserve remote ordering and append local additions in their original order.
func mergeCanvas(base, local, remote model.Canvas) (model.Canvas, bool) {
	if base.ID != local.ID || base.ID != remote.ID || base.Revision != local.Revision || remote.Revision < base.Revision {
		return model.Canvas{}, false
	}
	out := model.Canvas{ID: remote.ID, Revision: remote.Revision, Name: remote.Name}
	if !mergeField(&out.Name, base.Name, local.Name) {
		return model.Canvas{}, false
	}
	index := func(nodes []model.Node) map[string]model.Node {
		result := make(map[string]model.Node, len(nodes))
		for _, n := range nodes {
			result[n.ID] = n
		}
		return result
	}
	original, mine, theirs := index(base.Nodes), index(local.Nodes), index(remote.Nodes)
	for _, r := range remote.Nodes {
		b, l := original[r.ID], mine[r.ID]
		switch {
		case b == l || l == r: // unchanged locally or identical changes
		case b == r:
			r = l // includes local deletion
		case b.ID == "" || l.ID == "": // colliding insertion or delete vs edit
			return model.Canvas{}, false
		default:
			if !mergeNode(&r, b, l) {
				return model.Canvas{}, false
			}
		}
		if r.ID != "" {
			out.Nodes = append(out.Nodes, r)
		}
	}
	for _, l := range local.Nodes {
		if _, exists := theirs[l.ID]; exists {
			continue
		}
		if b, existed := original[l.ID]; existed {
			if l != b {
				return model.Canvas{}, false
			}
			continue
		}
		out.Nodes = append(out.Nodes, l)
	}
	// An edge is identified by the full (from,to,kind) triple. A removal
	// wins over an unchanged edge, not over a dangling new reference.
	edges := func(es []model.Edge) map[model.Edge]bool {
		set := make(map[model.Edge]bool, len(es))
		for _, e := range es {
			set[e] = true
		}
		return set
	}
	was, here, there := edges(base.Edges), edges(local.Edges), edges(remote.Edges)
	for _, e := range remote.Edges {
		if !was[e] || here[e] {
			out.Edges = append(out.Edges, e)
		}
	}
	for _, e := range local.Edges {
		if !was[e] && !there[e] {
			out.Edges = append(out.Edges, e)
		}
	}
	// Check cross-node invariants after assembling both sides: e.g. adding a
	// member locally while its parent was removed remotely is a real conflict.
	if out.Validate() != nil {
		return model.Canvas{}, false
	}
	return out, true
}

func mergeField[T comparable](remote *T, base, local T) bool {
	if local == base || local == *remote {
		return true
	}
	if *remote != base {
		return false
	}
	*remote = local
	return true
}

func mergeNode(r *model.Node, b, l model.Node) bool {
	return mergeField(&r.Name, b.Name, l.Name) && mergeField(&r.Text, b.Text, l.Text) &&
		mergeField(&r.Kind, b.Kind, l.Kind) && mergeField(&r.Path, b.Path, l.Path) &&
		mergeField(&r.Parent, b.Parent, l.Parent) && mergeField(&r.X, b.X, l.X) &&
		mergeField(&r.Y, b.Y, l.Y) && mergeField(&r.W, b.W, l.W) && mergeField(&r.H, b.H, l.H)
}
