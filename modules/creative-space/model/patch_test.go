package model

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCanvasPatchCompactRoundTrip(t *testing.T) {
	base := Canvas{ID: "board", Name: "Board", Revision: 7, Nodes: []Node{
		{ID: "a", Kind: "text", Name: "Notes", Text: strings.Repeat("content", 4096), W: 10, H: 20},
		{ID: "b", Kind: "text", Name: "Move", W: 30, H: 40},
		{ID: "c", Kind: "text", Name: "Leave", W: 50, H: 60},
	}, Edges: []Edge{{From: "a", To: "b", Kind: "reference"}}}
	original := base.Clone()
	for _, edit := range []func(*Canvas){
		func(c *Canvas) { c.Nodes[1].X = 150 },
		func(c *Canvas) { c.Name = "Renamed" },
		func(c *Canvas) { c.Nodes = c.Nodes[:2] },
		func(c *Canvas) { c.Nodes[1], c.Nodes[2] = c.Nodes[2], c.Nodes[1] },
		func(c *Canvas) { c.Edges[0].Kind = "sequence"; c.Nodes[1].Name = "Edited" },
		func(c *Canvas) { c.Nodes = append(c.Nodes, Node{ID: "d", Kind: "text", Name: "New", W: 70, H: 80}) },
	} {
		next := base.Clone()
		edit(&next)
		req := PatchRequest(Request{Action: "save", Expected: base.Revision, Canvas: &next}, base)
		if req.Patch == nil || req.Canvas != nil || req.CanvasID != base.ID {
			t.Fatal("missing patch")
		}
		data, err := json.Marshal(req)
		if err != nil || len(data) > 1024 || bytes.Contains(data, []byte("content")) {
			t.Fatalf("sent unchanged nodes: %d bytes, %v", len(data), err)
		}
		var wire Request
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		got, err := wire.Patch.Apply(base)
		if err != nil || !reflect.DeepEqual(got, next) || !reflect.DeepEqual(base, original) {
			t.Fatalf("patch round trip: %v", err)
		}
	}
}

func TestCanvasPatchGuardrails(t *testing.T) {
	base := Canvas{ID: "c", Revision: 1, Name: "Base"}
	next := base
	next.Name = "Edited"
	for _, req := range []Request{
		{Action: "create", Canvas: &next},
		{Action: "save", Canvas: &next, Expected: 2},
		{Action: "save", Canvas: &next, Expected: 1, CanvasID: "other"},
		{Action: "save", Canvas: &base, Expected: 1},
	} {
		if got := PatchRequest(req, base); !reflect.DeepEqual(got, req) {
			t.Fatalf("converted incompatible request: %+v", req)
		}
	}
	for _, patch := range []CanvasPatch{
		{}, {Nodes: &Splice[Node]{}}, {Nodes: &Splice[Node]{At: -1, Remove: 1}},
		{Edges: &Splice[Edge]{At: 1, Remove: 1}}, {Nodes: &Splice[Node]{Remove: -1}},
		{Nodes: &Splice[Node]{Remove: int(^uint(0) >> 1)}},
	} {
		if _, err := patch.Apply(base); err == nil {
			t.Fatalf("accepted invalid patch: %+v", patch)
		}
	}
}
