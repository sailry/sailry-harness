package creativenode

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestLateOutputWithoutFrozenRevision(t *testing.T) {
	h := newCanvasServiceHost(t, filepath.Join(t.TempDir(), "timed.turso"))
	project := protocol.NewProjectID()
	h.session = protocol.Session{ID: protocol.NewSessionID(), Project: &project}
	observer := Module().(moduleapi.ProjectOutputObserver)
	get := model.Request{Project: project.String(), Session: h.session.ID.String(), Action: "get_destination"}
	e := moduleapi.ProjectOutputEvent{Project: project, Session: h.session.ID, StartedMs: 1}
	deliver := func(file string) *model.OutputReceipt {
		e.Paths = []string{file}
		observer.OnProjectOutput(t.Context(), h, e)
		return h.must(t, get).Receipt
	}
	read := func(id string) *model.Canvas {
		return h.must(t, model.Request{Action: "read", Project: get.Project, CanvasID: id}).Canvas
	}
	first := deliver("first.png")
	if first == nil || read(first.CanvasID).Name != "01" {
		t.Fatalf("first automatic board: %+v", first)
	}
	id := first.CanvasID
	clear := h.must(t, model.Request{Action: "save", Project: get.Project, Expected: 1, Canvas: &model.Canvas{ID: id, Name: "Cleared"}}).Canvas
	if r := deliver("old.png"); r != nil || len(read(id).Nodes) != 0 {
		t.Fatal("unrouted old delivery repopulated cleared canvas")
	}
	// A frozen revision is stronger evidence than the timestamp.
	e.Route = &protocol.ProjectOutputRoute{Module: model.ModuleID, Project: get.Project, ID: id, Revision: clear.Revision}
	if r := deliver("current.png"); r == nil || r.CanvasID != id {
		t.Fatal("current revision was overridden by a stale timestamp")
	}
	n := model.Node{ID: "item", Kind: "text", Name: "Idea", W: 80, H: 32}
	other := h.must(t, model.Request{Action: "create", Project: get.Project, Canvas: &model.Canvas{ID: "other", Name: "Other", Nodes: []model.Node{n}}}).Canvas
	h.must(t, model.Request{Action: "save", Project: get.Project, Expected: 1, Canvas: &model.Canvas{ID: other.ID, Name: other.Name}})
	h.must(t, model.Request{Action: "save", Project: get.Project, Expected: 2, Canvas: other})
	e.Entities = []protocol.ConversationReferenceTargetEntityPayload{{Type: "creative_node", ID: "other/item", Project: get.Project}}
	if r := deliver("cross.png"); r == nil || r.CanvasID != id || read(other.ID).Revision != 3 || read(id).Revision != 3 {
		t.Fatal("stale explicit reference was applied to a different or reset board")
	}
	e.Route, e.Entities = nil, nil
	h.must(t, model.Request{Action: "delete", Project: get.Project, CanvasID: id, Expected: 3})
	if r := deliver("after-delete.png"); r != nil || read(other.ID).Revision != 3 {
		t.Fatal("old delivery redirected to a different default")
	}
	e.StartedMs = time.Now().UnixMilli() + 1
	if r := deliver("new.png"); r == nil || r.CanvasID != other.ID || read(other.ID).Revision != 4 {
		t.Fatal("a fresh run could not use the surviving default")
	}
	e.StartedMs = 0
	if r := deliver("unknown.png"); r == nil || read(other.ID).Revision != 5 {
		t.Fatal("missing time was treated as stale")
	}
}

func TestTimedOutputResetMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.turso")
	t.Run("old profile", func(t *testing.T) {
		h := newCanvasServiceHost(t, path)
		if err := h.db.Write(t.Context(), func(db *sql.Conn) error {
			for _, query := range []string{
				`DROP TABLE output_resets`,
				`CREATE TABLE output_resets(project TEXT NOT NULL,canvas TEXT NOT NULL,revision INTEGER NOT NULL,PRIMARY KEY(project,canvas))`,
				`INSERT INTO output_resets VALUES ('project','board',9)`,
			} {
				if _, err := db.ExecContext(t.Context(), query); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	h := newCanvasServiceHost(t, path)
	var revision, reset int64
	if err := h.db.Read(t.Context(), func(db *sql.Conn) error {
		return db.QueryRowContext(t.Context(), `SELECT revision,reset_ms FROM output_resets WHERE project='project' AND canvas='board'`).Scan(&revision, &reset)
	}); err != nil || revision != 9 || reset != 0 {
		t.Fatalf("lost existing reset: %d %d %v", revision, reset, err)
	}
}
