package model

import (
	"slices"
	"testing"
)

func TestGroupArrangeSelection(t *testing.T) {
	c := Canvas{ID: "board", Name: "Board", Nodes: []Node{
		{ID: "a", Name: "A", Kind: "text", X: 500, Y: 42, W: 80, H: 140},
		{ID: "fixed", Name: "Fixed", Kind: "text", X: 110, Y: 10, W: 100, H: 70},
		{ID: "b", Name: "B", Kind: "image", Path: "art.png", X: 0, Y: 10, W: 240, H: 60},
		{ID: "f", Name: "Frame", Kind: "frame", X: 1000, Y: 0, W: 560, H: 400},
		{ID: "x", Name: "X", Kind: "text", Parent: "f", X: 1280, Y: 110, W: 200, H: 70},
		{ID: "y", Name: "Y", Kind: "text", Parent: "f", X: 1040, Y: 80, W: 90, H: 140},
	}, Edges: []Edge{{From: "b", To: "x", Kind: "derived"}}}
	before := c.Clone()
	ArrangeSelection(&c, []string{"a"})
	if !slices.Equal(c.Nodes, before.Nodes) {
		t.Fatal("single card rearranged siblings")
	}
	ArrangeSelection(&c, []string{"a", "b"})
	a, b := c.Nodes[0], c.Nodes[2]
	if a.Y < 80 || b.Y != a.Y || b.X != a.X+a.W+cardGap || c.Nodes[1] != before.Nodes[1] || !slices.Equal(c.Nodes[3:], before.Nodes[3:]) {
		t.Fatalf("selection must avoid stationary cards: %+v", c.Nodes)
	}
	roots := slices.Clone(c.Nodes[:3])
	ArrangeSelection(&c, []string{"x", "f", "y"})
	if !slices.Equal(c.Nodes[:3], roots) || c.Nodes[4].X != 1000+cardGap || c.Nodes[4].Y != frameHeader || c.Nodes[5].Y != frameHeader {
		t.Fatalf("frame and selected children must act as one frame: %+v", c.Nodes)
	}
	for _, ids := range [][]string{{"a", "f", "y"}, nil} {
		old := c.Clone()
		ArrangeSelection(&c, ids)
		for i, n := range c.Nodes {
			orig := before.Nodes[i]
			if n.ID != orig.ID || n.W != orig.W || n.H != orig.H || n.Parent != orig.Parent {
				t.Fatalf("identity, membership or aspect changed: %+v", n)
			}
			if n.Parent == "f" && (n.X-c.Nodes[3].X != old.Nodes[i].X-old.Nodes[3].X || n.Y-c.Nodes[3].Y != old.Nodes[i].Y-old.Nodes[3].Y) {
				t.Fatalf("frame offset changed: %+v", n)
			}
		}
		if ids != nil && !slices.Equal(c.Nodes[1:3], old.Nodes[1:3]) {
			t.Fatal("mixed selection moved unrelated cards")
		}
	}
	if !slices.Equal(c.Edges, before.Edges) || c.Validate() != nil {
		t.Fatal("lost relation or invalid canvas")
	}
}
