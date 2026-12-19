package creativenode

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCreativeDestinationObserver(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "outputs.turso"))
	project := protocol.NewProjectID()
	h.session = protocol.Session{ID: protocol.NewSessionID(), Project: &project}
	observer := Module().(moduleapi.ProjectOutputObserver)
	output := func(paths ...string) {
		observer.OnProjectOutput(t.Context(), h, moduleapi.ProjectOutputEvent{Project: project, Session: h.session.ID, Paths: paths})
	}
	output("../bad", "/private/no.png", " ")
	if len(h.must(t, model.Request{Project: project.String(), Action: "list"}).Canvases) != 0 {
		t.Fatal("created a canvas on invalid delivery")
	}
	manual := model.Node{ID: "manual", Kind: "image", Name: "Custom", Path: "images/render.png", Parent: "f", X: 3, Y: 50, W: 120, H: 80}
	c := &model.Canvas{ID: "board", Name: "Board", Nodes: []model.Node{
		{ID: "f", Kind: "frame", Name: "Scene", W: 780, H: 420}, manual,
	}}
	h.must(t, model.Request{Project: project.String(), Action: "create", Canvas: c})
	read := func() *model.Canvas {
		return h.must(t, model.Request{Project: project.String(), Action: "read", CanvasID: c.ID}).Canvas
	}
	set := model.Request{Project: project.String(), Session: h.session.ID.String(), Action: "set_destination", Destination: &model.Destination{CanvasID: c.ID, FrameID: "f"}}
	h.must(t, set)
	h.blocked = project
	output("denied.png")
	h.blocked = protocol.ProjectID{}
	id := h.session.ID
	h.session.ID = protocol.NewSessionID()
	observer.OnProjectOutput(t.Context(), h, moduleapi.ProjectOutputEvent{Project: project, Session: id, Paths: []string{"other.png"}})
	h.session.ID = id
	output("images/render.png", "../foreign.png", "/etc/passwd")
	if read().Revision != 1 {
		t.Fatal("unexpected update for unrelated, invalid or already linked outputs")
	}
	output("assets/mesh.glb", "assets/mesh.glb", "movie.MP4", "brief.pdf")
	output("movie.MP4")
	result := read()
	if result.Revision != 2 || len(result.Nodes) != 5 || result.Nodes[1] != manual {
		t.Fatalf("unexpected nodes: %+v", result)
	}
	for i, kind := range []string{"model", "video", "file"} {
		if n := result.Nodes[i+2]; n.Parent != "f" || n.Kind != kind || (n.Y < manual.Y+manual.H && n.X < manual.X+manual.W) {
			t.Fatalf("bad output: %+v", n)
		}
	}
	set.Destination.FrameID = ""
	h.must(t, set)
	output("final.png", "track.wav")
	set.Destination = nil
	h.must(t, set)
	output("after.png")
	result = read()
	if result.Revision != 4 || len(result.Nodes) != 8 || result.Nodes[5].Parent != "" || result.Nodes[5].Kind != "image" || result.Nodes[6].Kind != "audio" || result.Nodes[7].Path != "after.png" || result.Nodes[7].Parent != "" {
		t.Fatalf("bad canvas or unlink: %+v", result)
	}
}

func TestOutputFailureRetryAndDerivedEdges(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "outputs.turso"))
	project := protocol.NewProjectID()
	h.session = protocol.Session{ID: protocol.NewSessionID(), Project: &project}
	observer := Module().(moduleapi.ProjectOutputObserver)
	// Valid frame at the world limit, but the next child would be out of bounds.
	c := &model.Canvas{ID: "board", Name: "Board", Nodes: []model.Node{
		{ID: "frame", Kind: "frame", Name: "Scene", X: 1e8, W: 50, H: 40},
		{ID: "source", Kind: "text", Name: "Idea", W: 40, H: 30},
	}}
	h.must(t, model.Request{Project: project.String(), Action: "create", Canvas: c})
	set := model.Request{Project: project.String(), Session: h.session.ID.String(), Action: "set_destination", Destination: &model.Destination{CanvasID: c.ID, FrameID: "frame"}}
	h.must(t, set)
	get := func() *model.OutputReceipt {
		return h.must(t, model.Request{Action: "get_destination", Project: set.Project, Session: set.Session}).Receipt
	}
	read := func() *model.Canvas {
		return h.must(t, model.Request{Action: "read", Project: set.Project, CanvasID: c.ID}).Canvas
	}
	event := moduleapi.ProjectOutputEvent{Project: project, Session: h.session.ID, Paths: []string{"scene.png", "scene.png"}, Entities: []protocol.ConversationReferenceTargetEntityPayload{
		{Type: "creative_node", Project: set.Project, ID: "board/source"},
		{Type: "creative_node", Project: set.Project, ID: "board/source"},
		{Type: "creative_node", Project: set.Project, ID: "other/source"},
		{Type: "creative_node", Project: set.Project, ID: "board/frame"},
		{Type: "creative_frame", Project: protocol.NewProjectID().String(), ID: "board/frame"},
		{Type: "creative_canvas", Project: set.Project, ID: "board", Summary: "board/frame"},
	}}
	observer.OnProjectOutput(t.Context(), h, event)
	r := get()
	if r == nil || r.Status != "failed" || !slices.Equal(r.Paths, []string{"scene.png"}) || !slices.Equal(r.SourceIDs, []string{"source"}) || read().Revision != 1 {
		t.Fatalf("failed placement not retained atomically: %+v", r)
	}
	retry := model.Request{Action: "retry_output", Session: set.Session, Project: set.Project, ReceiptID: r.ID}
	if _, err := h.call(t.Context(), retry); err == nil || get().Status != "failed" || read().Revision != 1 {
		t.Fatal("failed retry changed the canvas or lost the receipt")
	}
	// Returning to the same frame after unlinking must not revive an old ID.
	other := set
	other.Destination = &model.Destination{CanvasID: c.ID}
	h.must(t, other)
	if _, err := h.call(t.Context(), retry); err == nil || read().Revision != 1 {
		t.Fatal("old receipt targeted a different destination")
	}
	h.must(t, set)
	observer.OnProjectOutput(t.Context(), h, event)
	if _, err := h.call(t.Context(), retry); err == nil {
		t.Fatal("old receipt replaced a later delivery")
	}
	retry.ReceiptID = get().ID
	c.Nodes[0].X = 0
	h.must(t, model.Request{Action: "save", Expected: 1, Canvas: c, Project: set.Project})
	r = h.must(t, retry).Receipt
	if r == nil || r.Status != "placed" || r.ID != retry.ReceiptID || get().Status != "placed" {
		t.Fatalf("unexpected retry acknowledgement: %+v", r)
	}
	if _, err := h.call(t.Context(), retry); err == nil {
		t.Fatal("replayed a placed receipt")
	}
	observer.OnProjectOutput(t.Context(), h, event)
	canvas := read()
	if canvas.Revision != 3 || len(canvas.Nodes) != 3 || canvas.Nodes[2].Path != "scene.png" || canvas.Nodes[0].W <= 50 || !slices.Equal(canvas.Edges, []model.Edge{{From: "source", To: canvas.Nodes[2].ID, Kind: "derived"}}) {
		t.Fatalf("missing or duplicated derived output: %+v", canvas)
	}
	set.Destination = nil
	h.must(t, set)
	if get() != nil {
		t.Fatal("receipt survived unlink")
	}
}
