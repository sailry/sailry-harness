package creativenode

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func apply(ctx context.Context, db *sql.Conn, req model.Request) (model.Result, error) {
	if req.Patch != nil && (req.Action != "save" || req.Canvas != nil || req.Expected == 0 || !model.ValidID(req.CanvasID)) {
		return model.Result{}, invalid("A patch requires a canvas ID and revision instead of a full canvas")
	}
	if (req.Limit != 0 || req.After != "") && (req.Action != "list" || req.Limit < 1 || req.Limit > 200 || (req.After != "" && !model.ValidID(req.After))) {
		return model.Result{}, invalid("Invalid canvas list pagination")
	}
	if req.DisplayName && req.Action != "get_destination" {
		return model.Result{}, invalid("Unexpected destination label request")
	}
	if req.ReceiptID != "" && req.Action != "retry_output" {
		return model.Result{}, invalid("Unexpected output receipt")
	}
	switch req.Action {
	case "list":
		return listCanvases(ctx, db, req)
	case "read":
		canvas, err := readCanvas(ctx, db, req.Project, req.CanvasID)
		return model.Result{Canvas: canvas}, err
	case "create", "save", "delete":
		return changeCanvas(ctx, db, req)
	case "retry_output":
		return retryReceipt(ctx, db, req)
	case "get_destination", "set_destination":
		return destination(ctx, db, req)
	default:
		return model.Result{}, invalid("Unknown canvas action")
	}
}

func listCanvases(ctx context.Context, db *sql.Conn, req model.Request) (model.Result, error) {
	limit := -1 // Preserve the full result for existing callers.
	if req.Limit > 0 {
		limit = req.Limit + 1
	}
	rows, err := db.QueryContext(ctx, `SELECT summary FROM canvases WHERE project=? AND id>? ORDER BY id LIMIT ?`, req.Project, req.After, limit)
	if err != nil {
		return model.Result{}, err
	}
	defer rows.Close()
	var result model.Result
	for rows.Next() {
		if req.Limit > 0 && len(result.Canvases) == req.Limit {
			result.Next = result.Canvases[req.Limit-1].ID
			break
		}
		var data []byte
		var summary model.Summary
		if err := rows.Scan(&data); err != nil {
			return model.Result{}, err
		}
		if err := json.Unmarshal(data, &summary); err != nil {
			return model.Result{}, err
		}
		result.Canvases = append(result.Canvases, summary)
	}
	return result, rows.Err()
}

func readCanvas(ctx context.Context, db *sql.Conn, project, id string) (*model.Canvas, error) {
	if !model.ValidID(id) {
		return nil, invalid("Invalid canvas ID")
	}
	var data []byte
	err := db.QueryRowContext(ctx, `SELECT body FROM canvases WHERE project=? AND id=?`, project, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Canvas not found"}
	}
	if err != nil {
		return nil, err
	}
	var canvas model.Canvas
	if err := json.Unmarshal(data, &canvas); err != nil {
		return nil, err
	}
	return &canvas, nil
}

func conflict() error {
	return &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "Canvas revision changed. Reload the canvas and try again."}
}

// ModuleDB.Write serializes the comparison, mutation, and destination cleanup
// in one transaction. No canvas ID or file reference is used as a storage path.
func changeCanvas(ctx context.Context, db *sql.Conn, req model.Request) (model.Result, error) {
	id := req.CanvasID
	if req.Action != "delete" && req.Patch == nil {
		if req.Canvas == nil {
			return model.Result{}, invalid("Canvas is required")
		}
		if id != "" && id != req.Canvas.ID {
			return model.Result{}, invalid("Mismatched canvas ID")
		}
		id = req.Canvas.ID
		if id == "" && req.Action == "create" {
			id = model.NewID()
		}
	}
	if req.Action == "create" {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM canvases WHERE project=? AND id=?)`, req.Project, id).Scan(&exists); err != nil {
			return model.Result{}, err
		}
		if exists || req.Expected != 0 {
			return model.Result{}, conflict()
		}
		// A deleted ID can be recreated, but old routes and optimistic writes
		// must never match its new incarnation.
		reset, err := outputReset(ctx, db, req.Project, id)
		if err != nil {
			return model.Result{}, err
		}
		req.Expected = reset
	} else {
		current, err := readCanvas(ctx, db, req.Project, id)
		if err != nil {
			return model.Result{}, err
		}
		if current.Revision != req.Expected {
			return model.Result{}, conflict()
		}
		if req.Patch != nil {
			candidate, err := req.Patch.Apply(*current)
			if err != nil {
				return model.Result{}, invalid(err.Error())
			}
			req.Canvas = &candidate
		}
		// A linked tool call may have waited for approval or raced a desktop
		// unlink. Check its captured destination in the same write transaction.
		if req.Action == "save" && req.Destination != nil {
			link, err := readDestination(ctx, db, req.Project, req.Session)
			if err != nil {
				return model.Result{}, err
			}
			if link == nil || link.CanvasID != id || *link != *req.Destination {
				return model.Result{}, denied()
			}
		}
		if req.Action == "delete" || len(req.Canvas.Nodes) == 0 {
			if _, err := db.ExecContext(ctx, `INSERT INTO output_resets(project,canvas,revision,reset_ms) VALUES(?,?,?,?)
				ON CONFLICT(project,canvas) DO UPDATE SET revision=excluded.revision,reset_ms=MAX(reset_ms,excluded.reset_ms)`,
				req.Project, id, current.Revision+1, time.Now().UnixMilli()); err != nil {
				return model.Result{}, err
			}
			if req.Action == "save" {
				if err := clearReceipts(ctx, db, req.Project, id, ""); err != nil {
					return model.Result{}, err
				}
			}
		}
		if req.Action == "delete" {
			var another bool
			if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM canvases WHERE project=? AND id<>?)`, req.Project, id).Scan(&another); err != nil {
				return model.Result{}, err
			}
			if !another {
				return model.Result{}, invalid("Keep at least one canvas in this project")
			}
			if err := unlinkCanvas(ctx, db, req.Project, id, ""); err != nil {
				return model.Result{}, err
			}
			_, err := db.ExecContext(ctx, `DELETE FROM canvases WHERE project=? AND id=?`, req.Project, id)
			return model.Result{}, err
		}
		for _, n := range current.Nodes {
			if n.Kind == "frame" && !hasFrame(*req.Canvas, n.ID) {
				if err := unlinkCanvas(ctx, db, req.Project, id, n.ID); err != nil {
					return model.Result{}, err
				}
			}
		}
	}
	canvas := *req.Canvas
	canvas.ID, canvas.Revision = id, req.Expected+1
	if err := canvas.Validate(); err != nil {
		return model.Result{}, invalid(err.Error())
	}
	body, err := json.Marshal(canvas)
	if err != nil {
		return model.Result{}, err
	}
	summary, err := json.Marshal(canvas.Summary())
	if err != nil {
		return model.Result{}, err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO canvases(project,id,summary,body) VALUES(?,?,?,?)
		ON CONFLICT(project,id) DO UPDATE SET summary=excluded.summary,body=excluded.body`, req.Project, id, summary, body); err != nil {
		return model.Result{}, err
	}
	// Existing unpaginated clients must still be able to open this project.
	var size int
	if err := db.QueryRowContext(ctx, `SELECT sum(length(summary)+1) FROM canvases WHERE project=?`, req.Project).Scan(&size); err != nil {
		return model.Result{}, err
	}
	if size+len(`{"canvases":[]}`)-1 > protocol.NativeModuleJSONLimit {
		return model.Result{}, &protocol.Fault{Code: protocol.ErrorCodeLimitExceeded, Message: "Canvas list exceeds the native call limit"}
	}
	return model.Result{Canvas: &canvas}, nil
}

func hasFrame(canvas model.Canvas, id string) bool {
	return slices.ContainsFunc(canvas.Nodes, func(node model.Node) bool { return node.ID == id && node.Kind == "frame" })
}

func readDestination(ctx context.Context, db *sql.Conn, project, session string) (*model.Destination, error) {
	var d model.Destination
	err := db.QueryRowContext(ctx, `SELECT canvas,frame FROM destinations WHERE project=? AND session=?`, project, session).Scan(&d.CanvasID, &d.FrameID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

func destination(ctx context.Context, db *sql.Conn, req model.Request) (model.Result, error) {
	if req.Action == "get_destination" {
		d, err := readDestination(ctx, db, req.Project, req.Session)
		if err != nil {
			return model.Result{}, err
		}
		r, err := readReceipt(ctx, db, req.Project, req.Session)
		result := model.Result{Destination: d, Receipt: r}
		if err != nil || d == nil || !req.DisplayName {
			return result, err
		}
		// Only a mounted composer needs a name. Model context requests never
		// read the canvas, and a poll for an unchanged label reads only metadata.
		var summary []byte
		if err := db.QueryRowContext(ctx, `SELECT summary FROM canvases WHERE project=? AND id=?`, req.Project, d.CanvasID).Scan(&summary); err != nil {
			return model.Result{}, err
		}
		var s model.Summary
		if err := json.Unmarshal(summary, &s); err != nil {
			return model.Result{}, err
		}
		result.DestinationRevision = s.Revision
		if req.Expected == s.Revision && req.Destination != nil && *req.Destination == *d {
			return result, nil
		}
		name := s.Name
		if d.FrameID != "" {
			canvas, err := readCanvas(ctx, db, req.Project, d.CanvasID)
			if err != nil {
				return model.Result{}, err
			}
			for _, n := range canvas.Nodes {
				if n.ID == d.FrameID && n.Kind == "frame" {
					name += " / " + n.Name
					break
				}
			}
		}
		result.DestinationName = name
		return result, nil
	}
	d := req.Destination
	if d == nil {
		if _, err := db.ExecContext(ctx, `DELETE FROM output_receipts WHERE project=? AND session=?`, req.Project, req.Session); err != nil {
			return model.Result{}, err
		}
		_, err := db.ExecContext(ctx, `DELETE FROM destinations WHERE project=? AND session=?`, req.Project, req.Session)
		return model.Result{}, err
	}
	canvas, err := readCanvas(ctx, db, req.Project, d.CanvasID)
	if err != nil {
		return model.Result{}, err
	}
	if d.FrameID != "" && !hasFrame(*canvas, d.FrameID) {
		return model.Result{}, invalid("Destination frame not found")
	}
	previous, err := readDestination(ctx, db, req.Project, req.Session)
	if err != nil {
		return model.Result{}, err
	}
	if previous != nil && *previous == *d {
		receipt, err := readReceipt(ctx, db, req.Project, req.Session)
		return model.Result{Destination: d, Receipt: receipt}, err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM output_receipts WHERE project=? AND session=?`, req.Project, req.Session); err != nil {
		return model.Result{}, err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO destinations(project,session,canvas,frame) VALUES(?,?,?,?)
		ON CONFLICT(project,session) DO UPDATE SET canvas=excluded.canvas,frame=excluded.frame`, req.Project, req.Session, d.CanvasID, d.FrameID)
	return model.Result{Destination: d}, err
}
