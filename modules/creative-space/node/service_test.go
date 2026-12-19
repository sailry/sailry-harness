package creativenode

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

type canvasServiceHost struct {
	moduleapi.Host
	db      *store.Handle
	svc     moduleapi.ModuleService
	session protocol.Session
	blocked protocol.ProjectID
}

func (h *canvasServiceHost) OpenModuleDB(_ context.Context, name string) (moduleapi.ModuleDB, error) {
	if name != ModuleID {
		return nil, errors.New("unexpected module database")
	}
	return h.db, nil
}

func (h *canvasServiceHost) ModuleService(name string) (moduleapi.ModuleService, bool) {
	return h.svc, name == ModuleID
}

func (h *canvasServiceHost) CheckProjectAccess(_ context.Context, id protocol.ProjectID, _ bool) error {
	if id == h.blocked {
		return denied()
	}
	return nil
}

func (h *canvasServiceHost) ReadSession(_ context.Context, id protocol.SessionID) (protocol.Session, error) {
	if h.session.ID != id {
		return protocol.Session{}, denied()
	}
	return h.session, nil
}

func newCanvasServiceHost(t *testing.T, dbPath string) *canvasServiceHost {
	t.Helper()
	db, err := store.OpenHandle(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	h := &canvasServiceHost{db: db}
	ctx := moduleapi.WithCallEnvironment(t.Context(), h, "")
	h.svc, err = Module().(moduleapi.ModuleServiceProvider).OpenModuleService(ctx, filepath.Dir(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.svc.Close(); err != nil {
			t.Error(err)
		}
	})
	return h
}

func (h *canvasServiceHost) call(ctx context.Context, req model.Request) (model.Result, error) {
	cmd, err := model.Command(req)
	if err != nil {
		return model.Result{}, err
	}
	call, _ := protocol.DataAs[protocol.NativeModuleCall](cmd.Data)
	data, err := h.svc.Call(ctx, protocol.NodeID{1}, protocol.NewRequestID(), call)
	if err != nil {
		return model.Result{}, err
	}
	return model.Decode(protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: data}})
}

func (h *canvasServiceHost) must(t *testing.T, req model.Request) model.Result {
	t.Helper()
	out, err := h.call(t.Context(), req)
	if err != nil {
		t.Fatal(req.Action, err)
	}
	return out
}

func requireCanvasFault(t *testing.T, err error, code protocol.ErrorCode) {
	t.Helper()
	var fault *protocol.Fault
	if !errors.As(err, &fault) || fault.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}

func TestCanvasServiceRevisionAndIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canvas.turso")
	a, b := protocol.NewProjectID().String(), protocol.NewProjectID().String()
	t.Run("concurrent writers", func(t *testing.T) {
		h := newCanvasServiceHost(t, path)
		create := model.Request{Project: a, Action: "create", Canvas: &model.Canvas{ID: "same", Name: "First"}}
		if c := h.must(t, create).Canvas; c == nil || c.Revision != 1 {
			t.Fatalf("create: %+v", c)
		}
		_, err := h.call(t.Context(), create)
		requireCanvasFault(t, err, protocol.ErrorCodeRevisionConflict)
		if len(h.must(t, model.Request{Project: b, Action: "list"}).Canvases) != 0 {
			t.Fatal("leaked canvas list")
		}
		_, err = h.call(t.Context(), model.Request{Project: b, Action: "read", CanvasID: "same"})
		requireCanvasFault(t, err, protocol.ErrorCodeNotFound)
		create.Project, create.Canvas.Name = b, "Other"
		h.must(t, create)
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, name := range []string{"Left", "Right"} {
			save := model.Request{Project: a, Action: "save", Expected: 1, Canvas: &model.Canvas{ID: "same", Name: name, Revision: 1}}
			if name == "Left" {
				save = model.PatchRequest(save, model.Canvas{ID: "same", Name: "First", Revision: 1})
			}
			go func() {
				<-start
				_, err := h.call(t.Context(), save)
				results <- err
			}()
		}
		close(start)
		one, two := <-results, <-results
		if one != nil {
			one, two = two, one
		}
		if one != nil {
			t.Fatalf("no successful write: %v, %v", one, two)
		}
		requireCanvasFault(t, two, protocol.ErrorCodeRevisionConflict)
		_, err = h.call(t.Context(), model.Request{Project: a, Action: "delete", CanvasID: "same", Expected: 1})
		requireCanvasFault(t, err, protocol.ErrorCodeRevisionConflict)
	})
	h := newCanvasServiceHost(t, path)
	list := h.must(t, model.Request{Project: a, Action: "list"}).Canvases
	if len(list) != 1 || list[0].Revision != 2 || (list[0].Name != "Left" && list[0].Name != "Right") {
		t.Fatalf("reopen: %+v", list)
	}
	remove := model.Request{Project: a, Action: "delete", CanvasID: "same", Expected: 2}
	_, err := h.call(t.Context(), remove)
	requireCanvasFault(t, err, protocol.ErrorCodeInvalidRequest)
	h.must(t, model.Request{Project: a, Action: "create", Canvas: &model.Canvas{ID: "keep", Name: "Keep"}})
	h.must(t, remove)
	if c := h.must(t, model.Request{Project: b, Action: "read", CanvasID: "same"}).Canvas; c.Name != "Other" || c.Revision != 1 {
		t.Fatalf("other project: %+v", c)
	}
}

func TestCanvasServiceDestinationAndAccess(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "canvas.turso"))
	project := protocol.NewProjectID()
	h.session = protocol.Session{ID: protocol.NewSessionID(), Project: &project}
	inv := &contract.AgentInvocation{Session: h.session}
	create := model.Request{Action: "create", Canvas: &model.Canvas{
		ID: "abc", Name: "Canvas", Nodes: []model.Node{
			{ID: "frame", Kind: "frame", Name: "Frame", W: 100, H: 100},
			{ID: "file", Kind: "image", Path: "art.png", Name: "Art", W: 50, H: 50},
		},
	}}
	result, err := invoke(t.Context(), h, inv, create)
	if err != nil {
		t.Fatal(err)
	}
	get := model.Request{Action: "get_destination", Project: project.String(), Session: h.session.ID.String()}
	set := get
	set.Action = "set_destination"
	set.Destination = &model.Destination{CanvasID: "abc", FrameID: "file"}
	_, err = h.call(t.Context(), set)
	requireCanvasFault(t, err, protocol.ErrorCodeInvalidRequest)
	set.Destination.FrameID = "frame"
	h.must(t, set)
	if got := h.must(t, get); got.Destination == nil || *got.Destination != *set.Destination || got.DestinationName != "" || got.Canvas != nil {
		t.Fatalf("destination: %+v", got)
	}
	poll := get
	poll.DisplayName = true
	if got := h.must(t, poll); got.DestinationName != "Canvas / Frame" || got.DestinationRevision != 1 || got.Canvas != nil {
		t.Fatalf("destination label: %+v", got)
	}
	poll.Expected, poll.Destination = 1, set.Destination
	if got := h.must(t, poll); got.DestinationName != "" || got.DestinationRevision != 1 || got.Canvas != nil {
		t.Fatalf("redundant label response: %+v", got)
	}
	save := model.Request{Project: project.String(), Action: "save", Expected: 1, Canvas: result.Canvas}
	save.Canvas.Nodes = save.Canvas.Nodes[1:]
	save.Canvas.Nodes[0].Path = "../escape.png"
	_, err = h.call(t.Context(), save)
	requireCanvasFault(t, err, protocol.ErrorCodeInvalidRequest)
	if h.must(t, get).Destination == nil {
		t.Fatal("invalid save unlinked frame")
	}
	save.Canvas.Nodes[0].Path = "art.png"
	h.must(t, save)
	if h.must(t, get).Destination != nil {
		t.Fatal("stale frame link")
	}
	set.Destination.FrameID = ""
	h.must(t, set)
	unlink := set
	unlink.Destination = nil
	h.must(t, unlink)
	if h.must(t, get).Destination != nil {
		t.Fatal("explicit unlink failed")
	}
	save.Expected, save.Canvas.Revision = 2, 2
	save.Destination = set.Destination
	_, err = invoke(t.Context(), h, inv, save)
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
	h.must(t, set)
	if linked, err := invoke(t.Context(), h, inv, save); err != nil || linked.Canvas.Revision != 3 {
		t.Fatalf("linked save: %+v %v", linked, err)
	}
	h.must(t, model.Request{Project: project.String(), Action: "create", Canvas: &model.Canvas{ID: "keep", Name: "Keep"}})
	h.must(t, model.Request{Project: project.String(), Action: "delete", CanvasID: "abc", Expected: 3})
	if h.must(t, get).Destination != nil {
		t.Fatal("stale canvas link")
	}
	foreign := protocol.NewProjectID()
	get.Project = foreign.String()
	_, err = h.call(t.Context(), get)
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
	_, err = invoke(t.Context(), h, inv, get)
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
	h.blocked = project
	_, err = invoke(t.Context(), h, inv, create)
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
}

func TestCanvasServicePatch(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "patch.turso"))
	project := protocol.NewProjectID().String()
	base := h.must(t, model.Request{Action: "create", Project: project, Canvas: &model.Canvas{ID: "board", Name: "Board", Nodes: []model.Node{
		{ID: "file", Kind: "image", Name: "Art", Path: "source.png", W: 10, H: 10},
		{ID: "text", Kind: "text", Name: "Caption", Text: "Title", W: 80, H: 30},
	}, Edges: []model.Edge{{From: "file", To: "text", Kind: "reference"}}}}).Canvas
	next := base.Clone()
	next.Nodes[1].X = 75
	save := model.PatchRequest(model.Request{Project: project, Action: "save", Expected: 1, Canvas: &next}, *base)
	for _, change := range []func(*model.Request){
		func(r *model.Request) { r.Canvas = &next },
		func(r *model.Request) { r.Action = "delete" },
		func(r *model.Request) { r.Expected = 0 },
		func(r *model.Request) { r.CanvasID = "" },
		func(r *model.Request) { r.Patch = &model.CanvasPatch{} },
		func(r *model.Request) {
			r.Patch = &model.CanvasPatch{Nodes: &model.Splice[model.Node]{At: 2, Remove: 1}}
		},
		func(r *model.Request) { r.Patch = &model.CanvasPatch{Nodes: &model.Splice[model.Node]{Remove: 1}} },
		func(r *model.Request) {
			bad := base.Nodes[0]
			bad.Path = "../escape"
			r.Patch = &model.CanvasPatch{Nodes: &model.Splice[model.Node]{Remove: 1, Insert: []model.Node{bad}}}
		},
	} {
		bad := save
		change(&bad)
		_, err := h.call(t.Context(), bad)
		requireCanvasFault(t, err, protocol.ErrorCodeInvalidRequest)
	}
	if got := h.must(t, save).Canvas; got.Revision != 2 || got.Nodes[0] != base.Nodes[0] || got.Nodes[1] != next.Nodes[1] || got.Edges[0] != base.Edges[0] {
		t.Fatalf("invalid stored patch: %+v", got)
	}
	_, err := h.call(t.Context(), save)
	requireCanvasFault(t, err, protocol.ErrorCodeRevisionConflict)
}

func TestCanvasServiceListPages(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "page.turso"))
	list := model.Request{Project: protocol.NewProjectID().String(), Action: "list"}
	for _, id := range []string{"c", "a", "b"} {
		h.must(t, model.Request{Project: list.Project, Action: "create", Canvas: &model.Canvas{ID: id, Name: id}})
	}
	if all := h.must(t, list); len(all.Canvases) != 3 || all.Next != "" {
		t.Fatalf("complete list: %+v", all)
	}
	list.Limit = 2
	page := h.must(t, list)
	if len(page.Canvases) != 2 || page.Canvases[0].ID != "a" || page.Next != "b" {
		t.Fatalf("first page: %+v", page)
	}
	list.After = page.Next
	h.must(t, model.Request{Project: list.Project, Action: "delete", CanvasID: page.Next, Expected: 1})
	page = h.must(t, list)
	if len(page.Canvases) != 1 || page.Canvases[0].ID != "c" || page.Next != "" {
		t.Fatalf("last page: %+v", page)
	}
	for _, limit := range []int{-1, 0, 201} {
		list.Limit = limit
		_, err := h.call(t.Context(), list)
		requireCanvasFault(t, err, protocol.ErrorCodeInvalidRequest)
	}
}

func TestCanvasServiceRejectsForgedEnvelope(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "canvas.turso"))
	project := protocol.NewProjectID()
	req := model.Request{Project: project.String(), Action: "create", Canvas: &model.Canvas{ID: "abc", Name: "Canvas"}}
	cmd, err := model.Command(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*protocol.NativeModuleCall){
		func(c *protocol.NativeModuleCall) { c.ProjectID = protocol.NewProjectID() },
		func(c *protocol.NativeModuleCall) { c.Scope = protocol.NativeModuleScopeProfile },
		func(c *protocol.NativeModuleCall) { c.Action = "read" },
		func(c *protocol.NativeModuleCall) { c.ReadOnly = true },
		func(c *protocol.NativeModuleCall) {
			c.Input = json.RawMessage(`{"project":"` + req.Project + `","action":"create","canvas":{"id":"abc","name":"Canvas"},"path":"/tmp/raw"}`)
		},
	} {
		call, _ := protocol.DataAs[protocol.NativeModuleCall](cmd.Data)
		change(&call)
		if _, err := h.svc.Call(t.Context(), protocol.NodeID{1}, protocol.NewRequestID(), call); err == nil {
			t.Fatalf("accepted forged envelope: %+v", call)
		}
	}
	if len(h.must(t, model.Request{Project: req.Project, Action: "list"}).Canvases) != 0 {
		t.Fatal("unauthorized change committed")
	}
}
