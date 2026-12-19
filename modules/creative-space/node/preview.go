package creativenode

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"math"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

const (
	previewWidth     = 1024
	previewHeight    = 720
	previewMaxNodes  = 128
	previewMaxEdges  = 192
	previewMaxImages = 6
)

type previewArgs struct {
	CanvasID   string         `json:"canvas_id"`
	FrameID    *string        `json:"frame_id"`
	NodeIDs    []string       `json:"node_ids"`
	Region     *previewRegion `json:"region"`
	Thumbnails *bool          `json:"thumbnails"`
}

type previewRegion struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type previewResult struct {
	Canvas     model.Summary `json:"canvas"`
	Scope      string        `json:"scope"`
	Bounds     previewRegion `json:"bounds"`
	Matched    int           `json:"matched"`
	Drawn      int           `json:"drawn"`
	Edges      int           `json:"edges"`
	Thumbnails int           `json:"thumbnails"`
	// Preserve exact Unicode titles for models when the embedded font lacks glyphs.
	Titles     []string               `json:"titles,omitempty"`
	Limits     string                 `json:"limits"`
	InlineData []protocol.InlineImage `json:"inline_data"`
}

func (a previewArgs) selectNodes(c *model.Canvas, result *previewResult) ([]model.Node, error) {
	result.Scope = "all"
	selected := map[string]bool{}
	if a.NodeIDs != nil {
		if len(a.NodeIDs) == 0 || len(a.NodeIDs) > canvasPageMax || a.Region != nil || a.FrameID != nil {
			return nil, errors.New("select 1–32 distinct nodes without a frame or region")
		}
		for _, id := range a.NodeIDs {
			if !model.ValidID(id) || selected[id] {
				return nil, errors.New("expected distinct node IDs")
			}
			selected[id] = true
		}
		result.Scope = "selection"
	}
	if a.FrameID != nil {
		if a.Region != nil || !model.ValidID(*a.FrameID) {
			return nil, errors.New("select one frame without a region")
		}
		result.Scope = "frame"
	}
	if r := a.Region; r != nil {
		if math.Abs(r.X) > 1e8 || math.Abs(r.Y) > 1e8 || r.W < 1 || r.H < 1 || r.W > 2.1e8 || r.H > 2.1e8 {
			return nil, errors.New("invalid canvas region")
		}
		result.Bounds = *r
		result.Scope = "region"
	}
	frameFound := false
	var nodes []model.Node
	for _, n := range c.Nodes {
		if a.FrameID != nil {
			if n.ID == *a.FrameID && n.Kind == "frame" {
				frameFound = true
			} else if n.Parent != *a.FrameID {
				continue
			}
		}
		if a.NodeIDs != nil && !selected[n.ID] {
			continue
		}
		if r := a.Region; r != nil {
			if n.X >= r.X+r.W || n.X+n.W <= r.X || n.Y >= r.Y+r.H || n.Y+n.H <= r.Y {
				continue
			}
		} else if result.Matched == 0 {
			result.Bounds = previewRegion{n.X, n.Y, n.W, n.H}
		} else {
			b := &result.Bounds
			x, y := min(b.X, n.X), min(b.Y, n.Y)
			b.W, b.H = max(b.X+b.W, n.X+n.W)-x, max(b.Y+b.H, n.Y+n.H)-y
			b.X, b.Y = x, y
		}
		result.Matched++
		if len(nodes) < previewMaxNodes {
			nodes = append(nodes, n)
		}
	}
	if a.FrameID != nil && !frameFound || a.NodeIDs != nil && result.Matched != len(selected) {
		return nil, errors.New("frame or selection not found on this canvas")
	}
	result.Drawn = len(nodes)
	return nodes, nil
}

func previewCanvas(ctx context.Context, call canvasCall, host moduleapi.Host, inv *contract.AgentInvocation, raw json.RawMessage) (*previewResult, error) {
	var args previewArgs
	if err := decodeCanvasArgs(raw, &args); err != nil {
		return nil, err
	}
	c, err := fetchCanvas(ctx, call, args.CanvasID)
	if err != nil {
		return nil, err
	}
	result := &previewResult{Canvas: c.Summary(), Limits: "First 128 matching nodes, 192 internal edges, 6 raster image reads. Tiny or unavailable items use markers or labels. Use read_canvas for exact details."}
	nodes, err := args.selectNodes(c, result)
	if err != nil {
		return nil, err
	}
	var load func(string) image.Image
	if args.Thumbnails == nil || *args.Thumbnails {
		load = func(path string) image.Image { return previewThumbnail(ctx, host, inv, path) }
	}
	img, err := drawPreview(ctx, nodes, c.Edges, result, load)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 86}); err != nil {
		return nil, err
	}
	if buf.Len() > 1<<20 {
		return nil, errors.New("preview exceeds image budget; narrow the selection")
	}
	// Root inline_data is lifted into request-local media for vision models;
	// ToolResult.Attachments would be presentation-only.
	result.InlineData = []protocol.InlineImage{{MimeType: "image/jpeg", Data: base64.StdEncoding.EncodeToString(buf.Bytes())}}
	return result, nil
}
