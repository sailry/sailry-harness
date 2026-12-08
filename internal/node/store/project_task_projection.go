package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Never put private Bot origins in a canonical event shared by the target
// project. Join the authoritative record for the recipient at delivery time.
func projectTaskOrigins(ctx context.Context, db *sql.Conn, user protocol.UserID, ids string, add func(string, *protocol.ProjectTaskOrigin)) error {
	rows, err := db.QueryContext(ctx, `SELECT s.id,
CASE WHEN src.owner=?2 AND src.state!='removed' THEN origin.session END,
CASE WHEN src.owner=?2 AND src.state!='removed' THEN task.source_turn END,
coalesce(w.turn,task.turn),w.id
FROM sessions s JOIN projects p ON p.id=s.project
LEFT JOIN project_task_work w ON w.session=s.id AND w.owner=s.owner
LEFT JOIN project_tasks task ON task.session=s.id
LEFT JOIN turns origin ON origin.id=task.source_turn
LEFT JOIN sessions src ON src.id=origin.session
WHERE s.id IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND s.owner=?2 AND s.state!='removed'
AND (w.id IS NOT NULL OR src.owner=?2 AND src.state!='removed')
AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id) AND `+sessionAccessPredicate, ids, user.String())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, turn string
		var source, parent, task sql.NullString
		if err := rows.Scan(&id, &source, &parent, &turn, &task); err != nil {
			return err
		}
		value := new(protocol.ProjectTaskOrigin)
		if source.Valid && parent.Valid {
			if value.Source, err = protocol.ParseSessionID(source.String); err != nil {
				return err
			}
			if value.SourceTurn, err = protocol.ParseTurnID(parent.String); err != nil {
				return err
			}
		}
		if value.Turn, err = protocol.ParseTurnID(turn); err != nil {
			return err
		}
		if task.Valid {
			parsed, err := protocol.ParseRequestID(task.String)
			if err != nil {
				return err
			}
			value.Task = &parsed
		}
		add(id, value)
	}
	return rows.Err()
}

func projectTaskEvent(ctx context.Context, db *sql.Conn, event protocol.Event, user protocol.UserID) (protocol.Event, error) {
	var s *protocol.Session
	switch v := event.Data.(type) {
	case *protocol.Session:
		s = v
	case *protocol.EventTaskStartedPayload:
		s = v.Session
	case *protocol.EventSessionRewoundPayload:
		s = v.Session
	default:
		return event, nil
	}
	if s == nil || s.Project == nil || s.Delegation != nil {
		return event, nil
	}
	s.ProjectTask = nil
	ids, err := json.Marshal([]string{s.ID.String()})
	if err != nil {
		return event, err
	}
	err = projectTaskOrigins(ctx, db, user, string(ids), func(_ string, v *protocol.ProjectTaskOrigin) { s.ProjectTask = v })
	return event, err
}
