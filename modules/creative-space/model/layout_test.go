package model

import (
	"fmt"
	"slices"
	"testing"
)

func TestAutoPlacementAndArrange(t *testing.T) {
	c := Canvas{ID: "project", Name: "Mixed board", Nodes: []Node{
		{ID: "frame", Kind: "frame", Name: "Shots", X: -240, Y: -112, W: 530, H: 210},
		{ID: "right", Kind: "text", Name: "Pinned right", Parent: "frame", X: 40, Y: -68, W: 222, H: 145},
		{ID: "left", Kind: "text", Name: "Pinned left", Parent: "frame", X: -224, Y: -68, W: 220, H: 145},
		{ID: "outside", Kind: "file", Path: "shared/a.txt", Name: "Source", X: 850, Y: 340, W: 135, H: 150},
	}, Edges: []Edge{{From: "left", To: "right", Kind: "reference"}}}
	original := c.Clone()
	for i := 0; i < 35; i++ {
		n := Node{ID: fmt.Sprintf("note%d", i), Kind: "text", Name: "Note", Parent: "frame", W: float64(156 + i%5*20), H: float64(95 + i%3*16)}
		Place(&c, &n)
		f := c.Nodes[0]
		if n.X < f.X || n.Y < f.Y+frameHeader || n.X+n.W > f.X+f.W || n.Y+n.H > f.Y+f.H {
			t.Fatal("outside frame", n, f)
		}
		for _, o := range c.Nodes[1:] {
			if o.Parent == n.Parent && o.X < n.X+n.W && o.X+o.W > n.X && o.Y < n.Y+n.H && o.Y+o.H > n.Y {
				t.Fatal("overlap", n, o)
			}
		}
		c.Nodes = append(c.Nodes, n)
	}
	if !slices.Equal(c.Nodes[1:4], original.Nodes[1:]) {
		t.Fatal("auto-placement moved existing nodes")
	}
	Arrange(&c, "frame")
	if c.Nodes[3] != original.Nodes[3] {
		t.Fatal("moved unrelated node")
	}
	before := c.Clone()
	Arrange(&c, "")
	for i, n := range c.Nodes {
		if n.Parent == "frame" && (n.X-c.Nodes[0].X != before.Nodes[i].X-before.Nodes[0].X || n.Y-c.Nodes[0].Y != before.Nodes[i].Y-before.Nodes[0].Y) {
			t.Fatal("lost frame offset")
		}
	}
	if !slices.Equal(original.Edges, c.Edges) || c.Validate() != nil {
		t.Fatal(c.Validate())
	}
}

func TestPlacementAvoidsOtherFrames(t *testing.T) {
	c := Canvas{Nodes: []Node{
		{ID: "target", Kind: "frame", W: 256, H: 210},
		{ID: "existing", Parent: "target", X: 16, Y: 44, W: 208, H: 144},
		{ID: "neighbor", Kind: "frame", Y: 220, W: 300, H: 200},
		{ID: "below", Y: 435, W: 240, H: 145},
	}}
	before := c.Clone()
	n := Node{ID: "new", Parent: "target"}
	Place(&c, &n)
	if n.Y < 580+cardGap || !slices.Equal(before.Nodes[1:], c.Nodes[1:]) {
		t.Fatal("new card obscures another frame or moved unrelated cards", n)
	}
}

func TestFileKind(t *testing.T) {
	for p, want := range map[string]string{"art/p.PNG": "image", "音频/song.flac": "audio", "assets/f.GLB": "model", "cut.mOv": "video", "other.bin": "file"} {
		if FileKind(p) != want {
			t.Fatal(p)
		}
	}
}
