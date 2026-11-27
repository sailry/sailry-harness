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
	rows, err := db.QueryContext(ctx, `SELECT task.session, origin.session,task.source_turn,task.turn FROM project_tasks task
JOIN turns origin ON origin.id=task.source_turn JOIN sessions s ON s.id=task.session
JOIN sessions src ON src.id=origin.session JOIN projects p ON p.id=s.project
WHERE task.session IN (SELECT value FROM json_each(?1)) AND s.owner=?2 AND src.owner=?2 AND s.state!='removed' AND src.state!='removed'
AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id) AND `+sessionAccessPredicate, ids, user.String())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, source, parent, turn string
		if err := rows.Scan(&id, &source, &parent, &turn); err != nil {
			return err
		}
		value := new(protocol.ProjectTaskOrigin)
		if value.Source, err = protocol.ParseSessionID(source); err != nil {
			return err
		}
		if value.SourceTurn, err = protocol.ParseTurnID(parent); err != nil {
			return err
		}
		if value.Turn, err = protocol.ParseTurnID(turn); err != nil {
			return err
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
