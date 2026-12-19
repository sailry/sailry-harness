package creativenode

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCanvasReceiptPersistenceAndRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipts.turso")
	project := protocol.NewProjectID()
	session := protocol.Session{ID: protocol.NewSessionID(), Project: &project}
	get := model.Request{Project: project.String(), Session: session.ID.String(), Action: "get_destination"}
	set := get
	set.Action = "set_destination"
	set.Destination = &model.Destination{CanvasID: "board", FrameID: "scene"}
	failed := model.OutputReceipt{ID: model.NewID(), CanvasID: "board", FrameID: "scene", Status: "failed", Paths: []string{"art/image.png"}, SourceIDs: []string{"prompt"}}
	t.Run("persist", func(t *testing.T) {
		h := newCanvasServiceHost(t, path)
		h.session = session
		h.must(t, model.Request{Project: get.Project, Action: "create", Canvas: &model.Canvas{ID: "board", Name: "Board", Nodes: []model.Node{
			{ID: "scene", Kind: "frame", Name: "Scene", W: 800, H: 500},
			{ID: "prompt", Kind: "text", Name: "Prompt", W: 100, H: 40},
		}}})
		h.must(t, set)
		err := h.db.Write(t.Context(), func(conn *sql.Conn) error { return putReceipt(t.Context(), conn, set, failed) })
		if err != nil {
			t.Fatal(err)
		}
	})
	h := newCanvasServiceHost(t, path)
	h.session = session
	if got := h.must(t, get); !reflect.DeepEqual(got.Receipt, &failed) || !reflect.DeepEqual(got.Destination, set.Destination) {
		t.Fatalf("reopened: %+v", got)
	}
	retry := get
	retry.Action, retry.ReceiptID = "retry_output", failed.ID
	if retry.ReadOnly() {
		t.Fatal("retry must be a mutation")
	}
	for _, alter := range []func(*model.Request){
		func(r *model.Request) { r.ReceiptID = "" },
		func(r *model.Request) { r.ReceiptID = "../invalid" },
		func(r *model.Request) { r.Destination = set.Destination },
		func(r *model.Request) { r.CanvasID = "different" },
		func(r *model.Request) { r.Session = "" },
	} {
		bad := retry
		alter(&bad)
		_, err := h.call(t.Context(), bad)
		requireCanvasFault(t, err, protocol.ErrorCodeInvalidRequest)
	}
	stale := retry
	stale.ReceiptID = model.NewID()
	_, err := h.call(t.Context(), stale)
	requireCanvasFault(t, err, protocol.ErrorCodeRevisionConflict)
	h.session.Archived = true
	_, err = h.call(t.Context(), retry)
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
	h.session = session
	wrongProject := retry
	wrongProject.Project = protocol.NewProjectID().String()
	_, err = h.call(t.Context(), wrongProject)
	requireCanvasFault(t, err, protocol.ErrorCodePermissionDenied)
	h.session.ID = protocol.NewSessionID()
	other := set
	other.Session = h.session.ID.String()
	h.must(t, other)
	other.Action = "get_destination"
	other.Destination = nil
	if h.must(t, other).Receipt != nil {
		t.Fatal("receipt leaked to another session")
	}
	other.Action, other.ReceiptID = retry.Action, retry.ReceiptID
	_, err = h.call(t.Context(), other)
	requireCanvasFault(t, err, protocol.ErrorCodeRevisionConflict)
	h.session = session
	if got := h.must(t, get); !reflect.DeepEqual(got.Receipt, &failed) {
		t.Fatalf("failed receipt changed: %+v", got)
	}

	// Simulate a failed acknowledgement after the producer has placed nodes.
	// Both the canvas edit and the status transition must roll back together.
	trigger := func(query string) {
		t.Helper()
		if err := h.db.Write(t.Context(), func(conn *sql.Conn) error { _, err := conn.ExecContext(t.Context(), query); return err }); err != nil {
			t.Fatal(err)
		}
	}
	trigger(`CREATE TRIGGER reject_receipt BEFORE UPDATE ON output_receipts BEGIN SELECT RAISE(ABORT, 'test failure'); END`)
	if _, err := h.call(t.Context(), retry); err == nil {
		t.Fatal("failed acknowledgement committed")
	}
	trigger(`DROP TRIGGER reject_receipt`)
	read := model.Request{Action: "read", Project: get.Project, CanvasID: failed.CanvasID}
	if c := h.must(t, read).Canvas; c.Revision != 1 || len(c.Nodes) != 2 {
		t.Fatalf("partial retry: %+v", c)
	}
	if !reflect.DeepEqual(h.must(t, get).Receipt, &failed) {
		t.Fatal("retry failure lost receipt")
	}

	type attempt struct {
		result model.Result
		err    error
	}
	out := make(chan attempt, 2)
	for range 2 {
		go func() { r, err := h.call(t.Context(), retry); out <- attempt{r, err} }()
	}
	win, lose := <-out, <-out
	if win.err != nil {
		win, lose = lose, win
	}
	if win.err != nil || win.result.Receipt == nil || win.result.Receipt.Status != "placed" || win.result.Receipt.ID != failed.ID {
		t.Fatalf("retry: %+v %v", win.result, win.err)
	}
	requireCanvasFault(t, lose.err, protocol.ErrorCodeRevisionConflict)
	if !reflect.DeepEqual(h.must(t, get).Receipt, win.result.Receipt) {
		t.Fatal("successful retry status not stored")
	}
	c := h.must(t, read).Canvas
	if c.Revision != 2 || len(c.Nodes) != 3 || c.Nodes[2].Path != failed.Paths[0] || c.Nodes[2].Parent != "scene" || len(c.Edges) != 1 || c.Edges[0].From != "prompt" || c.Edges[0].To != c.Nodes[2].ID {
		t.Fatalf("retry changed the wrong document: %+v", c)
	}
	if h.must(t, set).Receipt == nil {
		t.Fatal("no-op relink dropped the receipt")
	}
	retarget := set
	retarget.Destination = &model.Destination{CanvasID: "board"}
	h.must(t, retarget)
	h.must(t, set)
	if h.must(t, get).Receipt != nil {
		t.Fatal("stale receipt survived a destination change")
	}
}
