package desktop

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
)

func TestCreativeReferencesLazyReadOnly(t *testing.T) {
	const project = "12345678-1234-4234-8234-123456789012"
	var requests []model.Request
	do := func(ctx context.Context, cmd protocol.Command) (protocol.Output, error) {
		call := cmd.Data.(*protocol.NativeModuleCall)
		var req model.Request
		if !call.ReadOnly || json.Unmarshal(call.Input, &req) != nil || req.Project != project || req.Session != "" || req.Destination != nil || req.Canvas != nil {
			t.Fatalf("not a project read: %+v", call)
		}
		requests = append(requests, req)
		result := model.Result{Canvases: []model.Summary{{ID: "a", Name: "Launch"}, {ID: "b", Name: "Other"}}}
		if req.Action == "read" {
			result = model.Result{Canvas: &model.Canvas{ID: "a", Name: "Launch", Revision: 3, Nodes: []model.Node{
				{ID: "cover", Name: "Cover", Kind: "frame"}, {ID: "hero", Name: "Hero", Kind: "image", Parent: "cover", Path: "art/hero.png"},
			}}}
		}
		data, err := json.Marshal(result)
		return protocol.Output{Kind: "native_module_result", Data: protocol.NativeModuleResult{Output: data}}, err
	}
	list := creativeReferences(nil, protocol.NodeID{}, project, "")
	if len(requests) != 0 {
		t.Fatal("preloaded canvases")
	}
	rows, err := list(t.Context(), do)
	if err != nil || len(requests) != 1 || requests[0].Action != "list" || len(rows) != 2 || rows[0].Page != "a" {
		t.Fatal(requests, rows, err)
	}
	rows, err = creativeReferences(nil, protocol.NodeID{}, project, rows[0].Page)(t.Context(), do)
	if err != nil || len(requests) != 2 || requests[1].Action != "read" || requests[1].CanvasID != "a" || len(rows) != 3 {
		t.Fatal(requests, rows, err)
	}
	if !rows[0].Current || rows[0].Type != "creative_canvas" || rows[1].Type != "creative_frame" || rows[2].Type != "creative_node" || rows[2].ID != "a/hero" || rows[2].Label != "Launch / Cover / Hero" || !strings.Contains(rows[2].Summary, "art/hero.png") {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}

func TestCreativeReferenceCommittedSelection(t *testing.T) {
	p, tab := fixture(t)
	tab.canvas.Nodes[1].Name = "not yet saved"
	tab.canvas.Nodes = append(tab.canvas.Nodes, model.Node{ID: "new", Kind: "text", Text: "draft only"})
	tab.selected = "new"
	tab.editor.primary, tab.editor.canvasID = "new", tab.canvas.ID
	tab.editor.selected = map[string]bool{"cover": true, "hero": true, "new": true}
	read := creativeReferences(p.app, p.node, p.project, "")
	// The worker must not consult the editor again after the UI-thread snapshot.
	tab.selected = ""
	rows, err := read(t.Context(), func(_ context.Context, cmd protocol.Command) (protocol.Output, error) {
		var req model.Request
		call := cmd.Data.(*protocol.NativeModuleCall)
		if !call.ReadOnly || json.Unmarshal(call.Input, &req) != nil || req.Action != "list" || req.Project != p.project {
			t.Fatalf("selection triggered more than a list: %+v", req)
		}
		data, err := json.Marshal(model.Result{Canvases: p.summaries})
		return protocol.Output{Kind: "native_module_result", Data: &protocol.NativeModuleResult{Output: data}}, err
	})
	if err != nil || len(rows) != 2 || rows[0].Label != "creative_reference_selection" || rows[0].Badge != "2" || rows[1].Page != "launch" {
		t.Fatalf("missing current selection: %+v, %v", rows, err)
	}
	tab.selected = "new"
	items := rows[0].Selection
	if len(items) != 2 || items[0].Type != "creative_frame" || !strings.HasSuffix(items[0].ID, "/cover") || !strings.HasSuffix(items[1].ID, "/hero") || !strings.HasSuffix(items[1].Label, " / Hero") {
		t.Fatalf("selection did not match saved nodes: %+v", items)
	}
	if committedSelection(p.app, protocol.NodeID{9}, p.project) != nil || committedSelection(p.app, p.node, "another") != nil {
		t.Fatal("selection escaped project scope")
	}
	tab.committed.Revision = 0
	if referenceableTab(tab) || committedSelection(p.app, p.node, p.project) != nil {
		t.Fatal("accepted unsaved canvas")
	}
}

func TestCreativeReferenceLongIdentity(t *testing.T) {
	c := &model.Canvas{ID: strings.Repeat("a", 96), Name: strings.Repeat("大", 170)}
	n := model.Node{ID: strings.Repeat("b", 96), Name: c.Name, Kind: "text", Text: strings.Repeat("文", 500)}
	r := nodeReference("p", c, n, nil)
	if !strings.HasPrefix(r.ID, "sha256:") || len(r.ID) > 128 || len(r.Summary) > 512 || !utf8.ValidString(r.Summary) || !utf8.ValidString(r.Label) || !strings.Contains(r.Summary, n.ID) || !strings.Contains(r.Summary, c.ID) {
		t.Fatalf("invalid bounded reference: %+v", r)
	}
	n.Name = "Rename"
	c.Revision++
	if renamed := nodeReference("p", c, n, nil); renamed.ID != r.ID {
		t.Fatal("identity changed on rename/save")
	}
}
