package creativenode

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// The core publishes only successful, main-worktree delivery events. Recheck
// live access here; never inspect or rewrite the delivered project files.
func (*module) OnProjectOutput(ctx context.Context, host moduleapi.Host, event moduleapi.ProjectOutputEvent) {
	svc, _ := moduleapi.ServiceFor(host, ModuleID)
	s, ok := svc.(*service)
	if !ok || len(event.Paths) == 0 || event.Project == (protocol.ProjectID{}) || event.Session == (protocol.SessionID{}) || host.CheckProjectAccess(ctx, event.Project, false) != nil {
		return
	}
	session, err := host.ReadSession(ctx, event.Session)
	if err != nil || session.ID != event.Session || session.Archived || session.Delegation != nil || session.Project == nil || *session.Project != event.Project {
		return
	}
	req := model.Request{Project: event.Project.String(), Session: event.Session.String()}
	receipt := model.OutputReceipt{ID: model.NewID(), Status: "placed"}
	for _, file := range event.Paths {
		if model.ValidPath(file) && len(path.Base(file)) <= 512 && strings.TrimSpace(path.Base(file)) != "" && !slices.Contains(receipt.Paths, file) {
			receipt.Paths = append(receipt.Paths, file)
		}
	}
	if len(receipt.Paths) == 0 {
		return
	}
	// Resolve the link, append and acknowledge atomically. In particular a
	// metadata limit failure must not leave a partially changed canvas.
	err = s.db.Write(ctx, func(db *sql.Conn) error {
		canvas, frame, err := outputTarget(ctx, db, req, event)
		if err != nil || canvas == nil {
			return err
		}
		receipt.CanvasID, receipt.FrameID = canvas.ID, frame
		receipt.SourceIDs = outputSources(canvas, event)
		// Keep the failure receipt in the same serialized transaction, so
		// a concurrent clear, retarget or newer delivery cannot race it.
		if _, err := db.ExecContext(ctx, `SAVEPOINT placement`); err != nil {
			return err
		}
		if _, err := placeOutput(ctx, db, req, canvas, receipt); err != nil {
			if canvas.Revision == 0 {
				return err
			}
			if _, rollbackErr := db.ExecContext(ctx, `ROLLBACK TO placement`); rollbackErr != nil {
				return rollbackErr
			}
			receipt.Status = "failed"
		}
		if _, err := db.ExecContext(ctx, `RELEASE placement`); err != nil {
			return err
		}
		return putReceipt(ctx, db, req, receipt)
	})
	if err != nil {
		slog.Warn("Could not record canvas placement", "error", err)
	}
}

// Resolve only typed, explicit references in the current input. Never infer
// IDs from prompt text, a display label, or a summary (which can be stale).
func outputSources(c *model.Canvas, event moduleapi.ProjectOutputEvent) []string {
	refs := make(map[string]string)
	for _, e := range event.Entities {
		if e.Project == event.Project.String() && (e.Type == "creative_node" || e.Type == "creative_frame") {
			refs[e.ID] = e.Type
		}
	}
	var ids []string
	for _, n := range c.Nodes {
		key := c.ID + "/" + n.ID
		if len(key) > 128 {
			key = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(key)))
		}
		if kind := refs[key]; kind != "" && (kind == "creative_frame") == (n.Kind == "frame") {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// The caller resolves the original receipt under the session authorization
// check and updates its status in the same transaction. Never retry on error.
func retryOutput(ctx context.Context, db *sql.Conn, req model.Request, receipt model.OutputReceipt) (model.Result, error) {
	d := req.Destination
	if d == nil || receipt.Status != "failed" || receipt.ID != req.ReceiptID || receipt.CanvasID != d.CanvasID || receipt.FrameID != d.FrameID {
		return model.Result{}, denied()
	}
	canvas, err := readCanvas(ctx, db, req.Project, d.CanvasID)
	if err != nil {
		return model.Result{}, err
	}
	return placeOutput(ctx, db, req, canvas, receipt)
}

func placeOutput(ctx context.Context, db *sql.Conn, req model.Request, c *model.Canvas, receipt model.OutputReceipt) (model.Result, error) {
	if receipt.FrameID != "" && !hasFrame(*c, receipt.FrameID) {
		return model.Result{}, invalid("Missing destination frame")
	}
	if !appendOutputs(c, receipt) {
		return model.Result{}, nil
	}
	action := "save"
	if c.Revision == 0 {
		action = "create"
	}
	_, err := changeCanvas(ctx, db, model.Request{Action: action, Project: req.Project, Canvas: c, Expected: c.Revision})
	return model.Result{}, err
}

// Only reference files; never copy bytes, move existing nodes or overwrite
// user-provided labels. Media already presented in this frame is idempotent.
func appendOutputs(c *model.Canvas, receipt model.OutputReceipt) bool {
	seen := make(map[string]string)
	known := make(map[string]bool)
	for _, n := range c.Nodes {
		known[n.ID] = true
		if n.Parent == receipt.FrameID && n.Path != "" {
			seen[n.Path] = n.ID
		}
	}
	edges := make(map[model.Edge]bool, len(c.Edges))
	for _, e := range c.Edges {
		edges[e] = true
	}
	count := len(c.Nodes) + len(c.Edges)
	for _, file := range receipt.Paths {
		id := seen[file]
		if id == "" {
			n := model.Node{ID: model.NewID(), Kind: model.FileKind(file), Name: path.Base(file), Path: file, Parent: receipt.FrameID}
			model.Place(c, &n)
			c.Nodes = append(c.Nodes, n)
			id, seen[file] = n.ID, n.ID
		}
		for _, source := range receipt.SourceIDs {
			edge := model.Edge{From: source, To: id, Kind: "derived"}
			if source != id && known[source] && !edges[edge] {
				c.Edges = append(c.Edges, edge)
				edges[edge] = true
			}
		}
	}
	return len(c.Nodes)+len(c.Edges) != count
}
