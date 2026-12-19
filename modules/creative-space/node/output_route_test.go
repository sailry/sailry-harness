package creativenode

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestAutomaticOutputRoute(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "automatic.turso"))
	project := protocol.NewProjectID()
	h.session = protocol.Session{ID: protocol.NewSessionID(), Project: &project}
	observer := Module().(moduleapi.ProjectOutputObserver)
	e := moduleapi.ProjectOutputEvent{Project: project, Session: h.session.ID}
	get := model.Request{Project: project.String(), Session: e.Session.String(), Action: "get_destination"}
	read := func(id string) *model.Canvas {
		return h.must(t, model.Request{Action: "read", Project: get.Project, CanvasID: id}).Canvas
	}
	deliver := func(file string) *model.OutputReceipt {
		e.Paths = []string{file}
		observer.OnProjectOutput(t.Context(), h, e)
		got := h.must(t, get)
		if got.Destination != nil {
			t.Fatal("automatic delivery granted a session link")
		}
		return got.Receipt
	}
	first := deliver("a.png")
	if first == nil || first.Status != "placed" || read(first.CanvasID).Revision != 1 {
		t.Fatalf("no first output: %+v", first)
	}
	create := model.Request{Action: "create", Project: get.Project, Canvas: &model.Canvas{ID: "0", Name: "Another", Nodes: []model.Node{
		{ID: "frame", Kind: "frame", Name: "Frame", W: 500, H: 400},
		{ID: "item", Kind: "text", Name: "Prompt", Parent: "frame", W: 100, H: 50},
	}}}
	h.must(t, create)
	if got := deliver("b.png"); got.CanvasID != first.CanvasID {
		t.Fatal("default changed on creation of another document")
	}
	e.Route = &protocol.ProjectOutputRoute{Module: model.ModuleID, Project: get.Project, ID: first.CanvasID, Revision: 2}
	e.Entities = []protocol.ConversationReferenceTargetEntityPayload{{Project: get.Project, Type: "creative_node", ID: "0/item"}}
	if got := deliver("c.png"); got.CanvasID != "0" || got.FrameID != "frame" || !slices.Equal(got.SourceIDs, []string{"item"}) {
		t.Fatalf("explicit source did not override route: %+v", got)
	}
	e.Entities = nil
	e.Route.ID, e.Route.Revision = "0", 2
	for _, file := range []string{"d.png", "e.png"} {
		if got := deliver(file); got.CanvasID != "0" || got.FrameID != "" || len(got.SourceIDs) != 0 {
			t.Fatalf("wrong window target: %+v", got)
		}
	}
	canvas := read("0")
	canvas.Nodes, canvas.Edges = nil, nil
	clear := h.must(t, model.Request{Action: "save", Project: get.Project, Canvas: canvas, Expected: canvas.Revision}).Canvas
	if got := deliver("stale.png"); got != nil || read("0").Revision != clear.Revision {
		t.Fatalf("in-flight delivery repopulated cleared canvas: %+v", got)
	}
	e.Route.Revision = clear.Revision
	if got := deliver("fresh.png"); got == nil || got.Status != "placed" || got.CanvasID != "0" {
		t.Fatalf("fresh delivery after clear rejected: %+v", got)
	}
	h.must(t, model.Request{Action: "delete", Project: get.Project, CanvasID: "0", Expected: clear.Revision + 1})
	if got := deliver("late.png"); got != nil || read(first.CanvasID).Revision != 2 {
		t.Fatal("deleted window route fell back to another canvas")
	}
	h.must(t, create)
	if got := deliver("reused.png"); got != nil || len(read("0").Nodes) != 2 {
		t.Fatal("reused ID accepted an old route")
	}
	e.Route.Project = protocol.NewProjectID().String()
	if got := deliver("foreign.png"); got != nil || read(first.CanvasID).Revision != 2 {
		t.Fatal("foreign route leaked into a local board")
	}
}

func TestAutomaticOutputRetryWithoutLink(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "automatic.turso"))
	project := protocol.NewProjectID()
	h.session = protocol.Session{ID: protocol.NewSessionID(), Project: &project}
	observer := Module().(moduleapi.ProjectOutputObserver)
	get := model.Request{Project: project.String(), Session: h.session.ID.String(), Action: "get_destination"}
	id, frame := strings.Repeat("x", 80), strings.Repeat("f", 80)
	c := &model.Canvas{ID: id, Name: "Board", Nodes: []model.Node{{ID: frame, Kind: "frame", Name: "Scene", X: 1e8, W: 80, H: 80}}}
	h.must(t, model.Request{Action: "create", Project: get.Project, Canvas: c})
	event := moduleapi.ProjectOutputEvent{Session: h.session.ID, Project: project, Paths: []string{"image.png"}, Entities: []protocol.ConversationReferenceTargetEntityPayload{
		{Type: "creative_frame", Project: get.Project, ID: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(id+"/"+frame)))},
	}}
	observer.OnProjectOutput(t.Context(), h, event)
	failed := h.must(t, get)
	if failed.Destination != nil || failed.Receipt == nil || failed.Receipt.Status != "failed" || failed.Receipt.FrameID != frame {
		t.Fatalf("missing automatic failure: %+v", failed)
	}
	c.Nodes[0].X = 0
	h.must(t, model.Request{Action: "save", Project: get.Project, Expected: 1, Canvas: c})
	retry := model.Request{Project: get.Project, Session: get.Session, Action: "retry_output", ReceiptID: failed.Receipt.ID}
	result := h.must(t, retry)
	if result.Destination != nil || result.Receipt == nil || result.Receipt.Status != "placed" || result.Receipt.CanvasID != id || result.Receipt.FrameID != frame {
		t.Fatalf("wrong automatic retry: %+v", result)
	}
	if _, err := h.call(t.Context(), retry); err == nil {
		t.Fatal("replayed receipt")
	}
	c.Nodes = nil
	h.must(t, model.Request{Action: "save", Project: get.Project, Expected: 3, Canvas: c})
	observer.OnProjectOutput(t.Context(), h, event)
	if got := h.must(t, get); got.Receipt != nil {
		t.Fatal("stale frame output after clear")
	}
}
