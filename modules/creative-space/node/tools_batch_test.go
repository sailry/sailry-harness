package creativenode

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCanvasToolBoundedReads(t *testing.T) {
	c := toolFixture()
	c.Nodes[2].Text = strings.Repeat("汉", canvasTextRunes) + "end"
	call := func(_ context.Context, req model.Request) (model.Result, error) {
		switch req.Action {
		case "read":
			return model.Result{Canvas: &c}, nil
		case "list":
			return model.Result{Canvases: make([]model.Summary, 65)}, nil
		default:
			t.Fatalf("unexpected %s", req.Action)
			return model.Result{}, nil
		}
	}
	for _, test := range []struct{ args, want, exclude string }{
		{`{"canvas_id":"board"}`, `"children":1`, `"path"`},
		{`{"canvas_id":"board","frame_id":"box"}`, `"path":"images/sample.png"`, `"id":"note"`},
		{`{"canvas_id":"board","node_ids":["img"],"query":"SAMPLE"}`, `"total":1`, `"id":"box"`},
		{`{"canvas_id":"board","frame_id":"box","query":"Brief"}`, `"total":0`, `"id":"note"`},
		{`{"canvas_id":"board","node_ids":["note"]}`, `"next_text_offset":2048`, `end`},
		{`{"canvas_id":"board","node_ids":["note"],"text_offset":2048}`, `"text":"end"`, `汉`},
		{`{"canvas_id":"board","view":"edges","node_ids":["img"]}`, `"kind":"derived"`, `"path"`},
		{`{"canvas_id":"board","offset":1,"limit":1}`, `"id":"note"`, `"next_offset"`},
	} {
		got, err := runCanvasTool(t.Context(), call, "read_canvas", json.RawMessage(test.args))
		data, _ := json.Marshal(got)
		if err != nil || !strings.Contains(string(data), test.want) || strings.Contains(string(data), test.exclude) {
			t.Errorf("%s: %.500s err=%v", test.args, data, err)
		}
	}
	for _, bad := range []string{`{"canvas_id":"board","frame_id":"img"}`, `{"canvas_id":"board","node_ids":["missing"]}`, `{"canvas_id":"board","limit":33}`, `{"canvas_id":"board","offset":-1}`} {
		if _, err := runCanvasTool(t.Context(), call, "read_canvas", json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	got, err := runCanvasTool(t.Context(), call, "list_canvases", json.RawMessage(`{"limit":32,"offset":32}`))
	if err != nil || got.(map[string]any)["next_offset"] != 64 {
		t.Fatalf("page: %v err=%v", got, err)
	}
	for i := 0; i < 32; i++ {
		n := c.Nodes[2]
		n.ID = fmt.Sprint("node", i)
		n.Text = strings.Repeat("<", canvasTextRunes)
		c.Nodes = append(c.Nodes, n)
	}
	got, err = runCanvasTool(t.Context(), call, "read_canvas", json.RawMessage(`{"canvas_id":"board","view":"nodes","limit":32}`))
	encoded, _ := json.Marshal(got)
	if err != nil || len(encoded) > canvasPageBytes+1024 || got.(map[string]any)["next_offset"].(int) >= 32 {
		t.Fatalf("byte bound failed: %d bytes, %v", len(encoded), err)
	}
}

func TestCanvasToolAtomicChanges(t *testing.T) {
	original := toolFixture()
	var writes []model.Request
	var dest *model.Destination
	call := func(_ context.Context, req model.Request) (model.Result, error) {
		switch req.Action {
		case "read":
			return model.Result{Canvas: &original}, nil
		case "get_destination":
			return model.Result{Destination: dest}, nil
		case "save":
			writes = append(writes, req)
			req.Canvas.Revision++
			return model.Result{Canvas: req.Canvas}, nil
		default:
			t.Fatalf("unexpected action %s", req.Action)
			return model.Result{}, nil
		}
	}
	run := func(fields string) error {
		_, err := runCanvasTool(t.Context(), call, "update_canvas", json.RawMessage(`{"canvas_id":"board",`+fields+`}`))
		return err
	}
	const explicit = `"intent":"explicit","expected_revision":3,`
	const linked = `"intent":"linked","expected_revision":3,`
	const add = `"add_nodes":[{"id":"proof","kind":"file","name":"Proof","path":"art/Proof.pdf","parent":"box","x":0,"y":8,"w":32,"h":32}]`
	for _, bad := range []string{
		`"intent":"explicit","expected_revision":2,"name":"Stale"`, `"expected_revision":3,"name":"Missing intent"`,
		explicit + `"remove_nodes":["box"]`, explicit + `"remove_nodes":["note"]`,
		explicit + `"edit_nodes":[{"id":"img","x":0},{"id":"img","y":1}]`,
		explicit + `"edit_nodes":[{"id":"img","path":"../secret"}]`,
		explicit + `"edit_nodes":[{"id":"img","x":0}],"add_edges":[{"from":"img","to":"missing","kind":"sequence"}]`,
		explicit + `"add_edges":[{"from":"img","to":"note","kind":"execute"}]`,
		explicit + `"remove_edges":[{"from":"img","to":"note","kind":"derived"}]`,
		linked + add,
	} {
		if err := run(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	dest = &model.Destination{CanvasID: "board", FrameID: ""}
	if run(linked+add) == nil {
		t.Error("wrong parent accepted")
	}
	dest.FrameID = "box"
	if run(linked+strings.Replace(add, "art/Proof.pdf", "images/sample.png", 1)) == nil {
		t.Fatal("linked placement duplicated an existing file")
	}
	if run(linked+`"name":"New"`) == nil {
		t.Error("linked rename accepted")
	}
	if len(writes) != 0 || !slices.Equal(original.Nodes, toolFixture().Nodes) || !slices.Equal(original.Edges, toolFixture().Edges) {
		t.Fatal("failed batch mutated state")
	}
	if err := run(linked + add); err != nil || len(writes) != 1 || writes[0].Destination != dest {
		t.Fatalf("destination: %v", err)
	}
	if err := run(explicit + `"edit_nodes":[{"id":"img","x":0,"parent":""}],"remove_nodes":["box"],"remove_edges":[{"from":"note","to":"img","kind":"derived"}],"add_edges":[{"from":"img","to":"note","kind":"reference"}]`); err != nil {
		t.Fatal(err)
	}
	if len(writes) != 2 {
		t.Fatalf("expected one save per batch; %d", len(writes))
	}
	last := writes[1]
	img := last.Canvas.Nodes[0]
	if last.Expected != 3 || img.ID != "img" || img.X != 0 || img.Parent != "" || img.Path != "images/sample.png" || len(last.Canvas.Nodes) != 2 || len(last.Canvas.Edges) != 1 || last.Canvas.Edges[0].Kind != "reference" {
		t.Fatalf("unexpected changes: %+v", last.Canvas)
	}
}
