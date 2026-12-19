package creativenode

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// Resolve one turn, not a new persistent session binding. A unique referenced
// canvas wins; mixed references need the window anchor or normal fallback.
// A known but stale target must never redirect output to another document.
func outputTarget(ctx context.Context, db *sql.Conn, req model.Request, event moduleapi.ProjectOutputEvent) (*model.Canvas, string, error) {
	var target string
	var ambiguous, hashed bool
	for _, ref := range event.Entities {
		if ref.Project != req.Project {
			continue
		}
		switch ref.Type {
		case "creative_node", "creative_frame":
			if strings.HasPrefix(ref.ID, "sha256:") {
				hashed = true
				continue
			}
			board, node, ok := strings.Cut(ref.ID, "/")
			if !ok || !model.ValidID(board) || !model.ValidID(node) {
				return nil, "", invalid("Invalid canvas reference")
			}
			ambiguous = ambiguous || target != "" && target != board
			target = board
		}
	}
	if hashed {
		// Only long IDs use opaque reference keys. Resolve them against the
		// authorized project; never consult another project's canvas or files.
		ids, err := hashedOutputBoards(ctx, db, req.Project, event)
		if err != nil || len(ids) == 0 {
			return nil, "", err
		}
		for id := range ids {
			ambiguous = ambiguous || target != "" && target != id
			target = id
		}
	}
	explicit := target != "" && !ambiguous
	var frame string
	route := event.Route
	if route != nil && (route.Module != model.ModuleID || route.Project != event.Project.String() || !model.ValidID(route.ID) || route.Revision == 0) {
		return nil, "", denied()
	}
	if !explicit {
		target = ""
		if route != nil {
			target = route.ID
		} else {
			linked, err := readDestination(ctx, db, req.Project, req.Session)
			if err != nil {
				return nil, "", err
			}
			if linked != nil {
				target, frame = linked.CanvasID, linked.FrameID
			}
		}
	}
	if (route == nil || route.ID != target) && event.StartedMs > 0 {
		// With no frozen ID, the default or a legacy link may have been
		// removed mid-run. Check project tombstones *before* choosing a new
		// default. With an explicit ID only that canvas can invalidate it.
		var resetMs int64
		err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(reset_ms),0) FROM output_resets WHERE project=? AND (?='' OR canvas=?)`, req.Project, target, target).Scan(&resetMs)
		if err != nil || event.StartedMs <= resetMs {
			return nil, "", err
		}
	}
	if target == "" {
		// Creation order, not name, revision or random ID, determines the
		// stable default. Selection and creation share the writer transaction.
		err := db.QueryRowContext(ctx, `SELECT id FROM canvases WHERE project=? ORDER BY rowid LIMIT 1`, req.Project).Scan(&target)
		if errors.Is(err, sql.ErrNoRows) {
			if ambiguous {
				return nil, "", nil
			}
			return &model.Canvas{ID: model.NewID(), Name: "01"}, "", nil
		}
		if err != nil {
			return nil, "", err
		}
	}
	c, err := readCanvas(ctx, db, req.Project, target)
	if err != nil {
		return nil, "", err
	}
	if route != nil && route.ID == target {
		reset, err := outputReset(ctx, db, req.Project, target)
		if err != nil || route.Revision < reset || route.Revision > c.Revision {
			return nil, "", err
		}
	}
	if explicit {
		sources := outputSources(c, event)
		if len(sources) == 0 {
			return nil, "", nil
		}
		// Follow a common source frame. Sources in different frames on the
		// same board resolve to the board root, never an arbitrary frame.
		for i, source := range sources {
			for _, n := range c.Nodes {
				if n.ID == source {
					parent := n.Parent
					if n.Kind == "frame" {
						parent = n.ID
					}
					if i > 0 && frame != parent {
						return c, "", nil
					}
					frame = parent
					break
				}
			}
		}
	}
	return c, frame, nil
}

func outputReset(ctx context.Context, db *sql.Conn, project, canvas string) (uint64, error) {
	var rev uint64
	err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision),0) FROM output_resets WHERE project=? AND canvas=?`, project, canvas).Scan(&rev)
	return rev, err
}

func hashedOutputBoards(ctx context.Context, db *sql.Conn, project string, event moduleapi.ProjectOutputEvent) (map[string]bool, error) {
	boards := make(map[string]bool)
	list, err := listCanvases(ctx, db, model.Request{Project: project})
	if err != nil {
		return nil, err
	}
	for _, item := range list.Canvases {
		if item.Count == 0 || len(item.ID)+1+96 <= 128 {
			continue
		}
		c, err := readCanvas(ctx, db, project, item.ID)
		if err != nil {
			return nil, err
		}
		if len(outputSources(c, event)) != 0 {
			boards[item.ID] = true
		}
	}
	return boards, nil
}
