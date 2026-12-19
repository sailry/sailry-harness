package creativenode

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

type previewHost struct {
	*canvasToolHost
	t      *testing.T
	reads  int
	forbid bool
}

func (h *previewHost) RunWorkspaceOperation(_ context.Context, inv *contract.AgentInvocation, op protocol.ToolOperation, raw json.RawMessage) (protocol.Output, error) {
	if inv.Session.ID != h.session || op != protocol.ToolOperationReadFile || string(raw) != `{"path":"images/sample.png"}` {
		h.t.Fatalf("unexpected workspace operation %s %s", op, raw)
	}
	h.reads++
	if h.forbid {
		return protocol.Output{}, denied()
	}
	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	previewFill(img, img.Bounds(), color.RGBA{245, 18, 22, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		h.t.Fatal(err)
	}
	return protocol.Output{Kind: "file_image", Data: protocol.FileImage{Path: "images/sample.png", InlineData: []protocol.InlineImage{{MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(buf.Bytes())}}}}, nil
}

func TestCanvasToolPreview(t *testing.T) {
	base, inv := canvasToolTurn()
	h := &previewHost{canvasToolHost: base, t: t}
	tools, err := (&module{}).ToolsForTurn(t.Context(), h, inv)
	if err != nil || len(tools) != 5 || tools[2].Definition.Name != "preview_canvas" {
		t.Fatalf("preview registration: %v", err)
	}
	if h.reads != 0 || len(h.calls) != 0 {
		t.Fatal("registration performed media or canvas I/O")
	}
	for _, tc := range []struct {
		args, scope         string
		count, reads, edges int
	}{
		{`{"canvas_id":"board"}`, "all", 3, 1, 1},
		{`{"canvas_id":"board","frame_id":"box"}`, "frame", 2, 1, 0},
		{`{"canvas_id":"board","node_ids":["img"]}`, "selection", 1, 1, 0},
		{`{"canvas_id":"board","region":{"x":750,"y":0,"w":40,"h":100}}`, "region", 1, 0, 0},
		{`{"canvas_id":"board","region":{"x":-100,"y":-100,"w":10,"h":10}}`, "region", 0, 0, 0},
		{`{"canvas_id":"board","thumbnails":false}`, "all", 3, 0, 1},
	} {
		h.reads = 0
		got := tools[2].Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(tc.args)})
		if got.Failure != nil {
			t.Fatalf("%s: %v", tc.args, got.Failure)
		}
		data, err := json.Marshal(got.Value)
		var result previewResult
		if err != nil || json.Unmarshal(data, &result) != nil || len(result.InlineData) != 1 || result.InlineData[0].MimeType != "image/jpeg" || len(got.Attachments) != 0 {
			t.Fatal("expected one root inline_data JPEG, not a presentation attachment")
		}
		if result.Scope != tc.scope || result.Matched != tc.count || result.Drawn != tc.count || h.reads != tc.reads || result.Thumbnails != tc.reads || result.Edges != tc.edges || len(result.Titles) != tc.count {
			t.Fatalf("%s scope=%s matched=%d drawn=%d reads=%d thumbnails=%d edges=%d", tc.args, result.Scope, result.Matched, result.Drawn, h.reads, result.Thumbnails, result.Edges)
		}
		raw, err := base64.StdEncoding.DecodeString(result.InlineData[0].Data)
		if err != nil || len(raw) > 1<<20 {
			t.Fatal("invalid preview size or encoding")
		}
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil || img.Bounds() != image.Rect(0, 0, 1024, 720) {
			t.Fatal("expected bounded JPEG")
		}
		if tc.scope == "selection" {
			r, g, b, _ := img.At(512, 360).RGBA()
			if r < 50000 || g > 10000 || b > 10000 {
				t.Fatalf("workspace image missing: %d %d %d", r, g, b)
			}
		}
	}
	h.forbid = true
	got := tools[2].Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(`{"canvas_id":"board"}`)})
	if got.Failure != nil || got.Value.(*previewResult).Thumbnails != 0 || got.Value.(*previewResult).Drawn != 3 {
		t.Fatal("denied file should fall back to layout")
	}
	for _, name := range []string{"../unsafe.png", "/tmp/image.jpg", "https://example.org/image.png", `a\b.png`, "untrusted.svg", "other.txt"} {
		if previewThumbnail(t.Context(), h, inv, name) != nil {
			t.Errorf("unexpected thumbnail %q", name)
		}
	}
}

func TestCanvasToolPreviewLimits(t *testing.T) {
	c := toolFixture()
	for _, args := range []previewArgs{{FrameID: new("img")}, {NodeIDs: []string{"img", "img"}}, {NodeIDs: []string{"missing"}}, {NodeIDs: []string{"img"}, FrameID: new("box")}, {FrameID: new("box"), Region: &previewRegion{W: 1, H: 2}}, {Region: &previewRegion{W: -1, H: 1}}} {
		if _, err := args.selectNodes(&c, &previewResult{}); err == nil {
			t.Errorf("accepted %+v", args)
		}
	}
	for i := 0; i < 200; i++ {
		n := c.Nodes[1]
		n.ID = fmt.Sprintf("img%d", i)
		n.Path = n.ID + ".png"
		c.Nodes = append(c.Nodes, n)
		c.Edges = append(c.Edges, model.Edge{From: "note", To: n.ID, Kind: "sequence"}, model.Edge{From: n.ID, To: "note", Kind: "reference"})
	}
	result := &previewResult{}
	nodes, err := (previewArgs{}).selectNodes(&c, result)
	if err != nil || result.Drawn != 128 || result.Matched != 203 {
		t.Fatalf("draw limit: %d/%d %v", result.Drawn, result.Matched, err)
	}
	calls := 0
	_, err = drawPreview(t.Context(), nodes, c.Edges, result, func(string) image.Image { calls++; return nil })
	if err != nil || calls != 6 || result.Edges != 192 || len(result.Titles) > 32 {
		t.Fatalf("reads=%d edges=%d err=%v", calls, result.Edges, err)
	}
}
