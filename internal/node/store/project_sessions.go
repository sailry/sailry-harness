package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProjectSessionSummary is one top-level project conversation with the
// leading text of its latest public assistant reply.
type ProjectSessionSummary struct {
	Session protocol.Session
	Reply   string
}

// ListProjectSessions returns up to limit accessible, non-removed top-level
// conversations of project, newest first. Subagent children are omitted and
// the reply is the same bounded preview the activity list shows.
func ListProjectSessions(ctx context.Context, db *sql.Conn, project protocol.ProjectID, limit int) ([]ProjectSessionSummary, error) {
	if project == (protocol.ProjectID{}) || limit < 1 || limit > 32 {
		return nil, invalid("project session list requires a project and a limit of 1 to 32")
	}
	if err := CheckProjectAccess(ctx, db, project, false); err != nil {
		return nil, err
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id FROM sessions s LEFT JOIN projects p ON p.id=s.project
	WHERE s.project=?1 AND s.state!='removed' AND (`+sessionAccessPredicate+`)
	AND NOT EXISTS(SELECT 1 FROM agent_delegations d JOIN turns t ON t.id=d.turn WHERE t.session=s.id)
	ORDER BY s.rowid DESC LIMIT ?3`, project.String(), user.ID.String(), limit)
	if err != nil {
		return nil, err
	}
	var ids []protocol.SessionID
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			rows.Close()
			return nil, err
		}
		id, err := protocol.ParseSessionID(text)
		if err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := make([]ProjectSessionSummary, 0, len(ids))
	for _, id := range ids {
		session, err := ReadSession(ctx, db, id)
		if err != nil {
			return nil, err
		}
		preview, err := readSessionActivityPreview(ctx, db, session)
		if err != nil {
			return nil, err
		}
		summary := ProjectSessionSummary{Session: session}
		if preview.Text != nil {
			summary.Reply = *preview.Text
		}
		out = append(out, summary)
	}
	return out, nil
}
