package model

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func sample() Canvas {
	return Canvas{ID: NewID(), Name: "Storyboard", Revision: 7, Nodes: []Node{
		{ID: "notes", Name: "Storyboard notes", Kind: "text", Text: "Pan left", X: -45, W: 200, H: 180},
		{ID: "photo", Name: "Ref", Kind: "image", Path: "art/山 景.png", Parent: "frame", W: 210, H: 156},
		{ID: "frame", Name: "Shot 1", Kind: "frame", W: 420, H: 300},
	}, Edges: []Edge{{From: "notes", To: "photo", Kind: "reference"}}}
}

func TestCanvasInvariants(t *testing.T) {
	c := sample()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for label, mutate := range map[string]func(*Canvas){
		"no id":            func(c *Canvas) { c.ID = "" },
		"empty title":      func(c *Canvas) { c.Name = " \t" },
		"id collision":     func(c *Canvas) { c.Nodes[2].ID = "notes" },
		"non-frame parent": func(c *Canvas) { c.Nodes[1].Parent = "notes" },
		"nested frame":     func(c *Canvas) { c.Nodes[2].Parent = "frame" },
		"no parent":        func(c *Canvas) { c.Nodes[1].Parent = "gone" },
		"loop":             func(c *Canvas) { c.Edges[0].To = "notes" },
		"dangling":         func(c *Canvas) { c.Edges[0].From = "old" },
		"duplicate":        func(c *Canvas) { c.Edges = append(c.Edges, c.Edges[0]) },
		"non-finite":       func(c *Canvas) { c.Nodes[0].W = math.NaN() },
		"too large":        func(c *Canvas) { c.Nodes[0].Text = strings.Repeat("<", MaxCanvasBytes/4) },
	} {
		t.Run(label, func(t *testing.T) {
			draft := c.Clone()
			mutate(&draft)
			if draft.Validate() == nil {
				t.Fatal("accepted malformed canvas")
			}
		})
	}
	for _, path := range []string{"", ".", "/tmp/file", "../art.png", "files/../art", `C:\tmp\file`, `\\host\asset`, "file://local", "foo:bar", "a\n.png"} {
		if ValidPath(path) {
			t.Errorf("accepted %q", path)
		}
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("draft mutated source: %v", err)
	}
}

func TestNativeTransport(t *testing.T) {
	project := protocol.NewProjectID()
	c := sample()
	for action, read := range map[string]bool{"list": true, "read": true, "get_destination": true, "set_destination": false, "create": false, "save": false, "delete": false} {
		cmd, err := Command(Request{Project: project.String(), Action: action})
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(cmd)
		if err != nil {
			t.Fatal(err)
		}
		var got protocol.Command
		if err := json.Unmarshal(wire, &got); err != nil {
			t.Fatal(err)
		}
		call := got.Data.(*protocol.NativeModuleCall)
		if call.ProjectID != project || call.ReadOnly != read || call.Module != ModuleID || call.Action != action {
			t.Fatal(call)
		}
	}
	out, _ := json.Marshal(Result{Canvas: &c})
	result, err := Decode(protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: out}})
	if err != nil || result.Canvas == nil || result.Canvas.Summary() != c.Summary() {
		t.Fatal(result, err)
	}
	if _, err := Command(Request{Action: "list"}); err == nil {
		t.Fatal("enabled projectless access")
	}
	if _, err := Decode(protocol.Output{}); err == nil {
		t.Fatal("accepted unexpected response")
	}
}
