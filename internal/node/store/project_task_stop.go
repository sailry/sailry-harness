package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func stopProjectTask(ctx context.Context, db *sql.Conn, input protocol.StopProjectTaskInput, now time.Time) (protocol.Output, []protocol.Event, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	work, err := readProjectTaskWorkForSession(ctx, db, user.ID, input.Session)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if work == nil || work.ID != input.Task {
		return protocol.Output{}, nil, projectTaskDenied()
	}
	if _, err := db.ExecContext(ctx, "UPDATE project_task_work SET execution_stopped=1 WHERE id=?", work.ID.String()); err != nil {
		return protocol.Output{}, nil, err
	}
	sessions, err := sessionRemovalTree(ctx, db, []protocol.SessionID{input.Session}, nil)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	scope, err := encode(sessions)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	turns, err := readBodies[protocol.ConversationRun](ctx, db, `SELECT a.body FROM agent_runs a JOIN turns t ON t.id=a.turn
		WHERE t.session IN (SELECT CAST(value AS TEXT) FROM json_each(?)) AND json_extract(a.body,'$.status') IN ('running','queued','stopping') ORDER BY t.rowid`, string(scope))
	if err != nil {
		return protocol.Output{}, nil, err
	}
	update := protocol.ConversationQueueUpdate{Session: input.Session}
	changed := map[protocol.SessionID]bool{input.Session: true}
	for _, turn := range turns {
		if turn.Session != input.Session {
			if _, err := db.ExecContext(ctx, "UPDATE agent_delegations SET stop_requested=1 WHERE turn=?", turn.Turn.String()); err != nil {
				return protocol.Output{}, nil, err
			}
		}
		run, err := interruptAgentTurn(ctx, db, turn.Turn, now)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		update.Runs = append(update.Runs, run)
		changed[turn.Session] = true
	}
	update.Queue, err = ReadQueue(ctx, db, input.Session)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	var events []protocol.Event
	for _, session := range sessions {
		if changed[session] {
			activity, err := activityEvent(ctx, db, session)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			events = append(events, activity...)
		}
	}
	return protocol.Output{Kind: "queue", Data: update}, events, nil
}
