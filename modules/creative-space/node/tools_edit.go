package creativenode

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func createCanvas(ctx context.Context, call canvasCall, name string) (any, error) {
	c := model.Canvas{ID: model.NewID(), Name: strings.TrimSpace(name), Nodes: []model.Node{}, Edges: []model.Edge{}}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return writeCanvas(ctx, call, model.Request{Action: "create", CanvasID: c.ID, Canvas: &c})
}

func writeCanvas(ctx context.Context, call canvasCall, req model.Request) (any, error) {
	result, err := call(ctx, req)
	if err != nil {
		return nil, err
	}
	if result.Canvas == nil || result.Canvas.ID != req.CanvasID || result.Canvas.Revision <= req.Expected {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "Canvas write result unavailable; check the project before retrying"}
	}
	return result.Canvas.Summary(), nil
}

// Pointers distinguish leaving a property unchanged from clearing it or
// moving it to zero. Identity and kind are not editable properties.
type canvasPatch struct {
	ID     string   `json:"id"`
	Name   *string  `json:"name"`
	Text   *string  `json:"text"`
	Path   *string  `json:"path"`
	Parent *string  `json:"parent"`
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
	W      *float64 `json:"w"`
	H      *float64 `json:"h"`
}

func setCanvasField[T any](dst *T, value *T) {
	if value != nil {
		*dst = *value
	}
}

func (p canvasPatch) apply(n *model.Node) {
	setCanvasField(&n.Name, p.Name)
	setCanvasField(&n.Text, p.Text)
	setCanvasField(&n.Path, p.Path)
	setCanvasField(&n.Parent, p.Parent)
	setCanvasField(&n.X, p.X)
	setCanvasField(&n.Y, p.Y)
	setCanvasField(&n.W, p.W)
	setCanvasField(&n.H, p.H)
}

type canvasUpdate struct {
	CanvasID    string        `json:"canvas_id"`
	Expected    uint64        `json:"expected_revision"`
	Intent      string        `json:"intent"`
	Name        *string       `json:"name"`
	Add         []model.Node  `json:"add_nodes"`
	Edit        []canvasPatch `json:"edit_nodes"`
	Remove      []string      `json:"remove_nodes"`
	AddEdges    []model.Edge  `json:"add_edges"`
	RemoveEdges []model.Edge  `json:"remove_edges"`
}

func (u canvasUpdate) update(ctx context.Context, call canvasCall) (any, error) {
	count := len(u.Add) + len(u.Edit) + len(u.Remove) + len(u.AddEdges) + len(u.RemoveEdges)
	if u.Name != nil {
		count++
	}
	if u.Expected == 0 || count == 0 || count > 64 {
		return nil, errors.New("supply expected_revision and 1–64 changes")
	}
	if u.Intent != "explicit" && u.Intent != "linked" {
		return nil, errors.New("use explicit only for a user-requested edit, or linked for output placement")
	}
	current, err := fetchCanvas(ctx, call, u.CanvasID)
	if err != nil {
		return nil, err
	}
	if current.Revision != u.Expected {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "Canvas changed; read it again before editing"}
	}
	c := current.Clone()
	if err := u.edit(&c); err != nil {
		return nil, err
	}
	save := model.Request{Action: "save", CanvasID: c.ID, Expected: u.Expected, Canvas: &c}
	if u.Intent == "linked" {
		// Re-resolve at execution, not from model-supplied IDs or prompt text.
		result, err := call(ctx, model.Request{Action: "get_destination"})
		if err != nil {
			return nil, err
		}
		d := result.Destination
		if d == nil || d.CanvasID != c.ID || count != len(u.Add) {
			return nil, denied()
		}
		// Delivery can place an output before the model gets a chance to
		// link it. Never duplicate it or overwrite a user's existing layout.
		paths := make(map[string]bool)
		for _, n := range current.Nodes {
			if n.Parent == d.FrameID && n.Path != "" {
				paths[n.Path] = true
			}
		}
		for _, n := range u.Add {
			if n.Path == "" {
				continue
			}
			if paths[n.Path] {
				return nil, errors.New("file already placed at this destination; use read_canvas to find the existing node")
			}
			paths[n.Path] = true
		}
		save.Destination = d
		for _, n := range u.Add {
			if n.Parent != d.FrameID || n.Kind == "frame" {
				return nil, denied()
			}
		}
	}
	return writeCanvas(ctx, call, save)
}

func (u canvasUpdate) edit(c *model.Canvas) error {
	setCanvasField(&c.Name, u.Name)
	byID := make(map[string]*model.Node, len(c.Nodes))
	for i := range c.Nodes {
		byID[c.Nodes[i].ID] = &c.Nodes[i]
	}
	remove := make(map[string]bool)
	for _, id := range u.Remove {
		if byID[id] == nil || remove[id] {
			return errors.New("remove_nodes requires distinct existing IDs")
		}
		remove[id] = true
	}
	for _, p := range u.Edit {
		n := byID[p.ID]
		if n == nil || remove[p.ID] || p == (canvasPatch{ID: p.ID}) {
			return errors.New("each edit must change fields of a distinct, retained node")
		}
		p.apply(n)
		delete(byID, p.ID)
	}
	for _, n := range u.Add {
		if remove[n.ID] {
			return errors.New("cannot remove and reuse a node ID in one batch")
		}
	}
	c.Nodes = slices.DeleteFunc(c.Nodes, func(n model.Node) bool { return remove[n.ID] })
	c.Nodes = append(c.Nodes, u.Add...)
	for _, edge := range u.RemoveEdges {
		i := slices.Index(c.Edges, edge)
		if i < 0 || slices.Contains(u.AddEdges, edge) {
			return errors.New("remove_edges requires distinct existing relations not also being added")
		}
		c.Edges = slices.Delete(c.Edges, i, i+1)
	}
	c.Edges = append(c.Edges, u.AddEdges...)
	// Validate the complete candidate, including parentage and edge endpoints.
	// No implicit cascade deletes, and no writes until the whole batch passes.
	return c.Validate()
}
