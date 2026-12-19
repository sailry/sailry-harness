package creativenode

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

const (
	canvasPageMax   = 32
	canvasPageBytes = 40 << 10
	canvasTextRunes = 2048
)

type canvasPage struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

func (p canvasPage) bounds(total int) (int, int, error) {
	if p.Offset < 0 || p.Limit < 0 || p.Limit > canvasPageMax {
		return 0, 0, errors.New("expected a non-negative offset and limit 1–32")
	}
	start := min(total, p.Offset)
	limit := p.Limit
	if limit == 0 {
		limit = 16
	}
	return start, min(total, start+limit), nil
}

// Limit serialized rows as well as their count: labels, file paths and text
// can be long, and JSON escaping can expand even short strings considerably.
func canvasRows[T any](out map[string]any, key string, rows []T, p canvasPage) (map[string]any, error) {
	start, end, err := p.bounds(len(rows))
	if err != nil {
		return nil, err
	}
	remaining := canvasPageBytes
	for i := start; i < end; i++ {
		data, err := json.Marshal(rows[i])
		if err != nil {
			return nil, err
		}
		if len(data) > remaining {
			if i == start {
				return nil, errors.New("canvas row exceeds the response budget")
			}
			end = i
			break
		}
		remaining -= len(data) + 1
	}
	out[key] = append([]T{}, rows[start:end]...)
	out["total"] = len(rows)
	if end < len(rows) {
		out["next_offset"] = end
	}
	return out, nil
}

func (p canvasPage) list(ctx context.Context, call canvasCall) (any, error) {
	result, err := call(ctx, model.Request{Action: "list"})
	if err != nil {
		return nil, err
	}
	return canvasRows(map[string]any{}, "canvases", result.Canvases, p)
}

type canvasRead struct {
	canvasPage
	CanvasID   string   `json:"canvas_id"`
	FrameID    *string  `json:"frame_id"`
	NodeIDs    []string `json:"node_ids"`
	Query      string   `json:"query"`
	View       string   `json:"view"`
	TextOffset int      `json:"text_offset"`
}

type canvasItem struct {
	model.Node
	Children       int `json:"children,omitempty"`
	NextTextOffset int `json:"next_text_offset,omitempty"`
}

func fetchCanvas(ctx context.Context, call canvasCall, id string) (*model.Canvas, error) {
	if !model.ValidID(id) {
		return nil, errors.New("a valid canvas_id is required")
	}
	result, err := call(ctx, model.Request{Action: "read", CanvasID: id})
	if err != nil {
		return nil, err
	}
	if result.Canvas == nil || result.Canvas.ID != id {
		return nil, errors.New("canvas not found")
	}
	return result.Canvas, nil
}

func (r canvasRead) read(ctx context.Context, call canvasCall) (any, error) {
	if len(r.NodeIDs) > canvasPageMax || len(r.Query) > 512 || r.NodeIDs != nil && len(r.NodeIDs) == 0 {
		return nil, errors.New("select 1–32 nodes or use a search query up to 512 bytes")
	}
	if r.View == "" {
		r.View = "summary"
		if r.FrameID != nil || len(r.NodeIDs) != 0 || r.Query != "" {
			r.View = "nodes"
		}
	}
	if r.View != "summary" && r.View != "nodes" && r.View != "edges" {
		return nil, errors.New("expected summary, nodes or edges")
	}
	if r.TextOffset < 0 || r.TextOffset > model.MaxCanvasBytes || r.TextOffset > 0 && (len(r.NodeIDs) != 1 || r.View != "nodes") {
		return nil, errors.New("text_offset requires one selected node in nodes view")
	}
	c, err := fetchCanvas(ctx, call, r.CanvasID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"canvas": c.Summary(), "edge_count": len(c.Edges), "view": r.View}
	kinds := make(map[string]string, len(c.Nodes))
	children := make(map[string]int)
	for _, n := range c.Nodes {
		kinds[n.ID] = n.Kind
		children[n.Parent]++
	}
	if r.FrameID != nil && *r.FrameID != "" && kinds[*r.FrameID] != "frame" {
		return nil, errors.New("frame_id is not a frame in this canvas")
	}
	selected := make(map[string]bool, len(r.NodeIDs))
	for _, id := range r.NodeIDs {
		if kinds[id] == "" || selected[id] {
			return nil, errors.New("node_ids must be distinct IDs from this canvas")
		}
		selected[id] = true
	}
	query := strings.ToLower(strings.TrimSpace(r.Query))
	if r.Query != "" && query == "" {
		return nil, errors.New("query must contain search text")
	}
	matches := make(map[string]bool)
	var rows []canvasItem
	for _, n := range c.Nodes {
		if len(selected) > 0 && !selected[n.ID] || r.FrameID != nil && n.Parent != *r.FrameID {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(n.Name+"\n"+n.Text+"\n"+n.Path), query) {
			continue
		}
		if r.View == "edges" {
			matches[n.ID] = true
			continue
		}
		item := canvasItem{Node: n, Children: children[n.ID]}
		if r.View == "summary" {
			if r.FrameID == nil && len(selected) == 0 && query == "" && n.Parent != "" {
				continue
			}
			item.Text, item.Path = "", ""
		} else if n.Text != "" {
			text := []rune(n.Text)
			start := min(r.TextOffset, len(text))
			end := min(start+canvasTextRunes, len(text))
			item.Text = string(text[start:end])
			if end < len(text) {
				item.NextTextOffset = end
			}
		}
		rows = append(rows, item)
	}
	if r.View == "edges" {
		var edges []model.Edge
		for _, e := range c.Edges {
			if matches[e.From] || matches[e.To] {
				edges = append(edges, e)
			}
		}
		return canvasRows(out, "edges", edges, r.canvasPage)
	}
	return canvasRows(out, "nodes", rows, r.canvasPage)
}
