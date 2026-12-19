package creativenode

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// Exercise the controller boundary including the native command ledger, not a
// direct service call. The private project belongs to a paired user, not local.
func TestCanvasPairedController(t *testing.T) {
	ctx := t.Context()
	profile := filepath.Join(t.TempDir(), "profile")
	p, err := node.OpenProfile(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	owner, other := protocol.NodeID{41}, protocol.NodeID{42}
	err = p.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.PairLinkPeer(ctx, db, owner, link.DirectionController); err != nil {
			return err
		}
		return store.PairLinkPeer(ctx, db, other, link.DirectionController)
	})
	if err := errors.Join(err, p.Close()); err != nil {
		t.Fatal(err)
	}
	n, err := node.StartWithOptions(ctx, profile, node.Options{Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{Module()}, DisableManagementRoutes: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := n.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	dispatch := func(caller protocol.NodeID, req protocol.Request) (protocol.Output, error) {
		t.Helper()
		accepted, err := n.Dispatch(ctx, caller, req)
		if err != nil {
			return protocol.Output{}, err
		}
		response, ok := <-accepted.Completion
		if !ok {
			t.Fatal("missing controller response")
		}
		if response.Fault != nil {
			return protocol.Output{}, response.Fault
		}
		return response.Output, nil
	}
	draft := protocol.DefaultProjectsDraft()
	draft.Name, draft.Path, draft.Visibility = "Private canvas", t.TempDir(), protocol.ProjectVisibilityPrivate
	draft.Source = protocol.ProjectsSource{Kind: "local"}
	out, err := dispatch(owner, protocol.NewRequest(n.ID(), protocol.Command{Kind: "create_project", Data: draft}))
	if err != nil {
		t.Fatal(err)
	}
	project, ok := protocol.DataAs[protocol.Project](out.Data)
	if !ok {
		t.Fatal("missing project")
	}
	command := func(req model.Request) protocol.Request {
		t.Helper()
		req.Project = project.ID.String()
		cmd, err := model.Command(req)
		if err != nil {
			t.Fatal(err)
		}
		return protocol.NewRequest(n.ID(), cmd)
	}
	source := filepath.Join(draft.Path, "art.png")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	create := command(model.Request{Action: "create", Canvas: &model.Canvas{
		ID: "board", Name: "Board",
		Nodes: []model.Node{{ID: "image", Name: "Art", Kind: "image", Path: "art.png", W: 20, H: 10}},
	}})
	for range 2 {
		out, err := dispatch(owner, create)
		if err != nil {
			t.Fatal(err)
		}
		res, err := model.Decode(out)
		if err != nil || res.Canvas == nil || res.Canvas.Revision != 1 {
			t.Fatalf("paired create/replay: %+v %v", res, err)
		}
	}
	read := command(model.Request{Action: "read", CanvasID: "board"})
	_, err = dispatch(other, read)
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
	out, err = dispatch(owner, read)
	if err != nil {
		t.Fatal(err)
	}
	res, err := model.Decode(out)
	if err != nil || res.Canvas == nil || res.Canvas.Name != "Board" {
		t.Fatalf("paired read: %+v %v", res, err)
	}
	next := res.Canvas.Clone()
	next.Nodes[0].X = 130
	patch := model.PatchRequest(model.Request{Action: "save", Expected: 1, Canvas: &next}, *res.Canvas)
	if patch.Patch == nil {
		t.Fatal("expected a patch")
	}
	_, err = dispatch(other, command(patch))
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
	out, err = dispatch(owner, command(patch))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := model.Decode(out)
	if err != nil || updated.Canvas == nil || updated.Canvas.Revision != 2 || updated.Canvas.Nodes[0].X != 130 {
		t.Fatalf("paired patch: %+v %v", updated, err)
	}
	_, err = dispatch(owner, command(model.Request{Action: "delete", CanvasID: "board", Expected: 1}))
	requireCanvasFault(t, err, protocol.ErrorCodeRevisionConflict)
	_, err = dispatch(owner, command(model.Request{Action: "delete", CanvasID: "board", Expected: 2}))
	requireCanvasFault(t, err, protocol.ErrorCodeInvalidRequest)
	if _, err := dispatch(owner, command(model.Request{Action: "create", Canvas: &model.Canvas{ID: "keep", Name: "Keep"}})); err != nil {
		t.Fatal(err)
	}
	if _, err := dispatch(owner, command(model.Request{Action: "delete", CanvasID: "board", Expected: 2})); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "original" {
		t.Fatalf("canvas deletion changed source: %q %v", data, err)
	}
}
