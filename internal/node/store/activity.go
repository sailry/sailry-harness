package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Running turns are sparse. Probe the status index before ranking completed
// history. Membership (including inherited turns) remains session-specific.
const activeActivityRun = `WITH active AS (
    SELECT turn FROM agent_runs WHERE json_extract(body,'$.status')='running'
    UNION ALL
    SELECT turn FROM agent_runs WHERE json_extract(body,'$.status')='stopping')
    SELECT a.body FROM active
    CROSS JOIN conversation_turns h ON h.turn=active.turn AND h.session=?1
    CROSS JOIN turns t ON t.id=h.turn
    CROSS JOIN agent_runs a ON a.turn=t.id
    WHERE json_extract(a.body,'$.joined') IS NULL
    ORDER BY t.rowid DESC LIMIT 1`

// Most sends follow a recent completed turn. Probe a bounded suffix in
// admission order before ranking the full membership of old/sparse sessions.
// Queued turns must never displace a finished turn, even outside this suffix.
const recentActivityRun = `SELECT a.body FROM turns t
    CROSS JOIN conversation_turns h ON h.turn=t.id AND h.session=?1
    CROSS JOIN agent_runs a ON a.turn=t.id
    WHERE t.rowid>=coalesce((SELECT rowid FROM turns ORDER BY rowid DESC LIMIT 1 OFFSET 63),0)
    AND json_extract(a.body,'$.joined') IS NULL AND json_extract(a.body,'$.status')!='queued'
    ORDER BY t.rowid DESC LIMIT 1`

// An ordinary session can be old relative to other conversations. Walk its
// own admission index backwards, excluding rewound, joined and queued turns.
// Forks can inherit turns and must still rank their complete membership.
const localActivityRun = `SELECT a.body FROM turns t
    CROSS JOIN conversation_turns h ON h.session=t.session AND h.turn=t.id
    CROSS JOIN agent_runs a ON a.turn=t.id
    WHERE t.session=?1 AND NOT EXISTS(SELECT 1 FROM session_forks WHERE session=?1)
    AND json_extract(a.body,'$.joined') IS NULL AND json_extract(a.body,'$.status')!='queued'
    ORDER BY t.rowid DESC LIMIT 1`

const inactiveActivityRun = `SELECT a.body FROM conversation_turns h
    JOIN turns t ON t.id=h.turn JOIN agent_runs a ON a.turn=t.id
    WHERE h.session=?1 AND json_extract(a.body,'$.joined') IS NULL
    ORDER BY (json_extract(a.body,'$.status')='queued'),t.rowid DESC LIMIT 1`

// Match firstPendingReplySQL without probing earlier turns for each row.
// Group replies share a queue item, while ordinary turns always count once.
const activityPendingGroups = ` GROUP BY t.session,t.caller,t.request,
    json_extract(t.roles,'$.group_reply_to'),
    CASE WHEN json_extract(t.roles,'$.group_reply_to') IS NULL THEN t.id END`

const activityPendingCount = `SELECT count(*) FROM (
    SELECT 1 FROM agent_pending p CROSS JOIN turns t ON t.id=p.turn WHERE t.session=?1` + activityPendingGroups + `)`

func readActivity(ctx context.Context, db *sql.Conn, session protocol.SessionID) (protocol.ActivitySummary, error) {
	value := protocol.DefaultActivitySummary()
	sessionText := session.String()
	var titleBody []byte
	var hasBackground bool
	err := db.QueryRowContext(ctx, `SELECT
		coalesce((SELECT revision FROM session_attention WHERE session=?1),0),
		coalesce((SELECT unread FROM session_attention WHERE session=?1),0),
		(SELECT body FROM agent_state WHERE owner=?1 AND key=?2),
		EXISTS(SELECT 1 FROM agent_background WHERE session=?1 AND state IN ('running','pending')),
		EXISTS(SELECT 1 FROM agent_queues WHERE session=?1 AND paused=1)`,
		sessionText, sessionTitleKey).Scan(&value.Attention.Revision, &value.Attention.Unread, &titleBody, &hasBackground, &value.QueuePaused)
	if err != nil {
		return value, err
	}
	run, err := readBody[protocol.ConversationRun](ctx, db, activeActivityRun, sessionText)
	if err != nil {
		return value, err
	}
	if run == nil {
		run, err = readBody[protocol.ConversationRun](ctx, db, recentActivityRun, sessionText)
		if err != nil {
			return value, err
		}
	}
	if run == nil {
		run, err = readBody[protocol.ConversationRun](ctx, db, localActivityRun, sessionText)
		if err != nil {
			return value, err
		}
	}
	if run == nil {
		run, err = readBody[protocol.ConversationRun](ctx, db, inactiveActivityRun, sessionText)
		if err != nil {
			return value, err
		}
	}
	var title string
	if len(titleBody) > 0 {
		if err := json.Unmarshal(titleBody, &title); err != nil {
			return value, err
		}
	} else {
		title, err = activityTitleFallback(ctx, db, sessionText)
		if err != nil {
			return value, err
		}
	}
	value.Title = shortTitle(title)
	// Count active follow-up work and results on their way to an automatic
	// turn. Held results stay available for the next user message.
	if hasBackground {
		err = db.QueryRowContext(ctx, `SELECT count(*) FROM agent_background WHERE session=?1 AND (
			state='running' AND `+backgroundFollowUp+` AND json_extract(body,'$.task.suppressed')=0 OR `+backgroundReady+`
			AND NOT EXISTS(SELECT 1 FROM agent_queues WHERE session=?1 AND paused=1))`, sessionText).Scan(&value.Background)
		if err != nil {
			return value, err
		}
	}
	if run == nil {
		return value, nil
	}
	if run.Session != session {
		origin := run.Session
		run.Origin = &origin
		run.Session = session
	}
	value.Run = run
	if run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusStopping {
		var approval, question bool
		err := db.QueryRowContext(ctx, `SELECT
			EXISTS(SELECT 1 FROM agent_approvals WHERE turn=?2 AND json_extract(body,'$.state')='pending'),
			EXISTS(SELECT 1 FROM agent_questions WHERE turn=?2 AND json_extract(body,'$.state.kind')='pending'),
			(`+activityPendingCount+`)`,
			sessionText, run.Turn.String()).Scan(&approval, &question, &value.Queued)
		if err != nil {
			return value, err
		}
		if approval {
			waiting := protocol.ActivityWaitingApproval
			value.Waiting = &waiting
		} else if question {
			waiting := protocol.ActivityWaitingInput
			value.Waiting = &waiting
		}
		return value, nil
	}
	err = db.QueryRowContext(ctx, activityPendingCount, sessionText).Scan(&value.Queued)
	return value, err
}

func activityTitle(ctx context.Context, db *sql.Conn, session protocol.SessionID) (string, error) {
	sessionText := session.String()
	assigned, err := readBody[string](ctx, db, "SELECT body FROM agent_state WHERE owner=?1 AND key=?2", sessionText, sessionTitleKey)
	if err != nil {
		return "", err
	}
	if assigned != nil {
		return *assigned, nil
	}
	return activityTitleFallback(ctx, db, sessionText)
}

func activityTitleFallback(ctx context.Context, db *sql.Conn, sessionText string) (string, error) {
	var first string
	// An ordinary session's earliest visible task is available in turns_session
	// order. Forks can inherit earlier tasks from a different session.
	err := db.QueryRowContext(ctx, `SELECT t.id FROM turns t
		CROSS JOIN conversation_turns h ON h.session=t.session AND h.turn=t.id
		CROSS JOIN agent_runs a ON a.turn=t.id
		WHERE t.session=?1 AND NOT EXISTS(SELECT 1 FROM session_forks WHERE session=?1)
		AND json_extract(a.body,'$.kind')='task' ORDER BY t.rowid LIMIT 1`, sessionText).Scan(&first)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.QueryRowContext(ctx, `SELECT t.id FROM conversation_turns h JOIN turns t ON t.id=h.turn
			JOIN agent_runs a ON a.turn=t.id WHERE h.session=?1 AND json_extract(a.body,'$.kind')='task'
			ORDER BY t.rowid LIMIT 1`, sessionText).Scan(&first)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// A turn admitted inside a plugin transaction keeps only the digest of
	// its request; its text is the input captured on the run.
	var message sql.NullString
	err = db.QueryRowContext(ctx, `SELECT coalesce(CASE WHEN json_valid(r.body) THEN coalesce(
		json_extract(r.body,'$.command.data.message.text'),
		json_extract(r.body,'$.command.data.response.data.message.text')) END,
		json_extract(a.input,'$.text'))
		FROM turns t LEFT JOIN agent_pending p ON p.turn=t.id JOIN agent_runs a ON a.turn=t.id
		JOIN requests r ON r.id=coalesce(p.request,t.request) AND r.caller=coalesce(p.caller,t.caller)
		WHERE t.id=?1`, first).Scan(&message)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if message.Valid {
		return message.String, nil
	}
	// Canonical input selects its original part index, not its position in content.
	err = db.QueryRowContext(ctx, `SELECT CASE
		WHEN json_extract(record.body,'$.kind')='message' AND json_extract(part.value,'$.type')='text'
		THEN json_extract(part.value,'$.text') END
		FROM (SELECT body FROM agent_events WHERE turn=?1 AND json_extract(body,'$.kind')='message' AND json_extract(body,'$.provenance.author')='user'
		ORDER BY sequence LIMIT 1) record
		LEFT JOIN json_each(record.body,'$.content') part
		ON json_extract(part.value,'$.index')=coalesce(json_extract(record.body,'$.metadata.input.text_part'),0)
		LIMIT 1`, first).Scan(&message)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return message.String, err
}

func readActivitiesBatch(ctx context.Context, db *sql.Conn, sessionTexts []string, sessionsJSON string) (map[string]protocol.ActivitySummary, error) {
	out := make(map[string]protocol.ActivitySummary, len(sessionTexts))
	parsedIDs := make(map[string]protocol.SessionID, len(sessionTexts))
	for _, s := range sessionTexts {
		out[s] = protocol.DefaultActivitySummary()
		id, err := protocol.ParseSessionID(s)
		if err != nil {
			return nil, err
		}
		parsedIDs[s] = id
	}
	attRows, err := db.QueryContext(ctx, "SELECT session,revision,unread FROM session_attention WHERE session IN (SELECT CAST(value AS TEXT) FROM json_each(?1))", sessionsJSON)
	if err != nil {
		return nil, err
	}
	for attRows.Next() {
		var sessionText string
		var rev uint64
		var unread bool
		if err = attRows.Scan(&sessionText, &rev, &unread); err != nil {
			_ = attRows.Close()
			return nil, err
		}
		a := out[sessionText]
		a.Attention.Revision, a.Attention.Unread = rev, unread
		out[sessionText] = a
	}
	if err = errors.Join(attRows.Err(), attRows.Close()); err != nil {
		return nil, err
	}

	titles := make(map[string]string, len(sessionTexts))
	titleRows, err := db.QueryContext(ctx, "SELECT owner,body FROM agent_state WHERE owner IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND key=?2", sessionsJSON, sessionTitleKey)
	if err != nil {
		return nil, err
	}
	for titleRows.Next() {
		var owner string
		var body []byte
		if err = titleRows.Scan(&owner, &body); err != nil {
			_ = titleRows.Close()
			return nil, err
		}
		var title string
		if err = json.Unmarshal(body, &title); err != nil {
			_ = titleRows.Close()
			return nil, err
		}
		titles[owner] = title
	}
	if err = errors.Join(titleRows.Err(), titleRows.Close()); err != nil {
		return nil, err
	}
	var untitled []string
	for _, s := range sessionTexts {
		if _, ok := titles[s]; !ok {
			untitled = append(untitled, s)
		}
	}
	if len(untitled) > 0 {
		untitledJSON, err := json.Marshal(untitled)
		if err != nil {
			return nil, err
		}
		firstRows, err := db.QueryContext(ctx, `SELECT session,id FROM (
			SELECT h.session AS session,t.id AS id,ROW_NUMBER() OVER (PARTITION BY h.session ORDER BY t.rowid) AS rn
			FROM conversation_turns h JOIN turns t ON t.id=h.turn JOIN agent_runs a ON a.turn=t.id
			WHERE h.session IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND json_extract(a.body,'$.kind')='task'
		) WHERE rn=1`, string(untitledJSON))
		if err != nil {
			return nil, err
		}
		firstTurnBySession := map[string]string{}
		firstTurns := make([]string, 0, len(untitled))
		for firstRows.Next() {
			var sessionText, turnID string
			if err = firstRows.Scan(&sessionText, &turnID); err != nil {
				_ = firstRows.Close()
				return nil, err
			}
			firstTurnBySession[sessionText] = turnID
			firstTurns = append(firstTurns, turnID)
		}
		if err = errors.Join(firstRows.Err(), firstRows.Close()); err != nil {
			return nil, err
		}
		if len(firstTurns) > 0 {
			turnsJSON, err := json.Marshal(firstTurns)
			if err != nil {
				return nil, err
			}
			msgRows, err := db.QueryContext(ctx, `SELECT t.id,coalesce(CASE WHEN json_valid(r.body) THEN coalesce(
				json_extract(r.body,'$.command.data.message.text'),
				json_extract(r.body,'$.command.data.response.data.message.text')) END,
				json_extract(a.input,'$.text'))
				FROM turns t LEFT JOIN agent_pending p ON p.turn=t.id JOIN agent_runs a ON a.turn=t.id
				JOIN requests r ON r.id=coalesce(p.request,t.request) AND r.caller=coalesce(p.caller,t.caller)
				WHERE t.id IN (SELECT CAST(value AS TEXT) FROM json_each(?1))`, string(turnsJSON))
			if err != nil {
				return nil, err
			}
			turnMessages := make(map[string]string, len(firstTurns))
			for msgRows.Next() {
				var turnID string
				var message sql.NullString
				if err = msgRows.Scan(&turnID, &message); err != nil {
					_ = msgRows.Close()
					return nil, err
				}
				if message.Valid {
					turnMessages[turnID] = message.String
				}
			}
			if err = errors.Join(msgRows.Err(), msgRows.Close()); err != nil {
				return nil, err
			}
			var missingTurns []string
			missingTurnToSessions := map[string][]string{}
			for sessionText, turnID := range firstTurnBySession {
				if msg, ok := turnMessages[turnID]; ok {
					titles[sessionText] = msg
					continue
				}
				if _, exists := missingTurnToSessions[turnID]; !exists {
					missingTurns = append(missingTurns, turnID)
				}
				missingTurnToSessions[turnID] = append(missingTurnToSessions[turnID], sessionText)
			}
			if len(missingTurns) > 0 {
				missingJSON, err := json.Marshal(missingTurns)
				if err != nil {
					return nil, err
				}
				fbRows, err := db.QueryContext(ctx, `WITH first_user AS (
					SELECT turn,body FROM (
						SELECT turn,body,ROW_NUMBER() OVER (PARTITION BY turn ORDER BY sequence) AS rn
						FROM agent_events
						WHERE turn IN (SELECT CAST(value AS TEXT) FROM json_each(?1))
							AND json_extract(body,'$.kind')='message'
							AND json_extract(body,'$.provenance.author')='user'
					) WHERE rn=1
				)
				SELECT record.turn,CASE
					WHEN json_extract(record.body,'$.kind')='message' AND json_extract(part.value,'$.type')='text'
					THEN json_extract(part.value,'$.text') END
				FROM first_user record
				LEFT JOIN json_each(record.body,'$.content') part
					ON json_extract(part.value,'$.index')=coalesce(json_extract(record.body,'$.metadata.input.text_part'),0)`, string(missingJSON))
				if err != nil {
					return nil, err
				}
				resolved := make(map[string]bool, len(missingTurns))
				for fbRows.Next() {
					var turnID string
					var fallback sql.NullString
					if err = fbRows.Scan(&turnID, &fallback); err != nil {
						_ = fbRows.Close()
						return nil, err
					}
					if resolved[turnID] {
						continue
					}
					resolved[turnID] = true
					if fallback.Valid {
						for _, sessionText := range missingTurnToSessions[turnID] {
							titles[sessionText] = fallback.String
						}
					}
				}
				if err = errors.Join(fbRows.Err(), fbRows.Close()); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, s := range sessionTexts {
		a := out[s]
		a.Title = shortTitle(titles[s])
		out[s] = a
	}

	bgRows, err := db.QueryContext(ctx, `SELECT agent_background.session, count(*)
		FROM agent_background
		WHERE agent_background.session IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND (
			agent_background.state='running' AND `+backgroundFollowUp+` AND json_extract(agent_background.body,'$.task.suppressed')=0
			OR `+backgroundReady+` AND NOT EXISTS(SELECT 1 FROM agent_queues WHERE agent_queues.session=agent_background.session AND agent_queues.paused=1)
		)
		GROUP BY agent_background.session`, sessionsJSON)
	if err != nil {
		return nil, err
	}
	for bgRows.Next() {
		var sessionText string
		var count uint32
		if err = bgRows.Scan(&sessionText, &count); err != nil {
			_ = bgRows.Close()
			return nil, err
		}
		a := out[sessionText]
		a.Background = count
		out[sessionText] = a
	}
	if err = errors.Join(bgRows.Err(), bgRows.Close()); err != nil {
		return nil, err
	}

	pausedRows, err := db.QueryContext(ctx, "SELECT session FROM agent_queues WHERE session IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND paused=1", sessionsJSON)
	if err != nil {
		return nil, err
	}
	for pausedRows.Next() {
		var sessionText string
		if err = pausedRows.Scan(&sessionText); err != nil {
			_ = pausedRows.Close()
			return nil, err
		}
		a := out[sessionText]
		a.QueuePaused = true
		out[sessionText] = a
	}
	if err = errors.Join(pausedRows.Err(), pausedRows.Close()); err != nil {
		return nil, err
	}

	runRows, err := db.QueryContext(ctx, `SELECT session,body FROM (
		SELECT h.session AS session,a.body AS body,
			ROW_NUMBER() OVER (
				PARTITION BY h.session
				ORDER BY (json_extract(a.body,'$.status') IN ('running','stopping')) DESC,
					(json_extract(a.body,'$.status')='queued'),t.rowid DESC
			) AS rn
		FROM conversation_turns h JOIN turns t ON t.id=h.turn JOIN agent_runs a ON a.turn=t.id
		WHERE h.session IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND json_extract(a.body,'$.joined') IS NULL
	) WHERE rn=1`, sessionsJSON)
	if err != nil {
		return nil, err
	}
	var sessionsWithRun []string
	var activeTurnIDs []string
	activeTurnSet := map[string]struct{}{}
	activeTurnToSessions := map[string][]string{}
	for runRows.Next() {
		var sessionText string
		var body []byte
		if err = runRows.Scan(&sessionText, &body); err != nil {
			_ = runRows.Close()
			return nil, err
		}
		var run protocol.ConversationRun
		if err = json.Unmarshal(body, &run); err != nil {
			_ = runRows.Close()
			return nil, err
		}
		sessionID := parsedIDs[sessionText]
		if run.Session != sessionID {
			origin := run.Session
			run.Origin = &origin
			run.Session = sessionID
		}
		a := out[sessionText]
		a.Run = &run
		out[sessionText] = a
		sessionsWithRun = append(sessionsWithRun, sessionText)
		if run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusStopping {
			turnKey := run.Turn.String()
			activeTurnToSessions[turnKey] = append(activeTurnToSessions[turnKey], sessionText)
			if _, ok := activeTurnSet[turnKey]; !ok {
				activeTurnSet[turnKey] = struct{}{}
				activeTurnIDs = append(activeTurnIDs, turnKey)
			}
		}
	}
	if err = errors.Join(runRows.Err(), runRows.Close()); err != nil {
		return nil, err
	}

	if len(activeTurnIDs) > 0 {
		turnsJSON, err := json.Marshal(activeTurnIDs)
		if err != nil {
			return nil, err
		}
		hasApproval := map[string]bool{}
		appRows, err := db.QueryContext(ctx, "SELECT DISTINCT turn FROM agent_approvals WHERE turn IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND json_extract(body,'$.state')='pending'", string(turnsJSON))
		if err != nil {
			return nil, err
		}
		for appRows.Next() {
			var turnKey string
			if err = appRows.Scan(&turnKey); err != nil {
				_ = appRows.Close()
				return nil, err
			}
			hasApproval[turnKey] = true
		}
		if err = errors.Join(appRows.Err(), appRows.Close()); err != nil {
			return nil, err
		}
		hasQuestion := map[string]bool{}
		qRows, err := db.QueryContext(ctx, "SELECT DISTINCT turn FROM agent_questions WHERE turn IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND json_extract(body,'$.state.kind')='pending'", string(turnsJSON))
		if err != nil {
			return nil, err
		}
		for qRows.Next() {
			var turnKey string
			if err = qRows.Scan(&turnKey); err != nil {
				_ = qRows.Close()
				return nil, err
			}
			hasQuestion[turnKey] = true
		}
		if err = errors.Join(qRows.Err(), qRows.Close()); err != nil {
			return nil, err
		}
		for turnKey, owners := range activeTurnToSessions {
			var waiting *protocol.ActivityWaiting
			if hasApproval[turnKey] {
				w := protocol.ActivityWaitingApproval
				waiting = &w
			} else if hasQuestion[turnKey] {
				w := protocol.ActivityWaitingInput
				waiting = &w
			}
			if waiting != nil {
				for _, sessionText := range owners {
					a := out[sessionText]
					w := *waiting
					a.Waiting = &w
					out[sessionText] = a
				}
			}
		}
	}

	if len(sessionsWithRun) > 0 {
		withRunJSON, err := json.Marshal(sessionsWithRun)
		if err != nil {
			return nil, err
		}
		pendRows, err := db.QueryContext(ctx, `SELECT session,count(*) FROM (
            SELECT t.session FROM agent_pending p JOIN turns t ON t.id=p.turn
            WHERE t.session IN (SELECT CAST(value AS TEXT) FROM json_each(?1))`+activityPendingGroups+`) GROUP BY session`, string(withRunJSON))
		if err != nil {
			return nil, err
		}
		for pendRows.Next() {
			var sessionText string
			var queued uint32
			if err = pendRows.Scan(&sessionText, &queued); err != nil {
				_ = pendRows.Close()
				return nil, err
			}
			a := out[sessionText]
			a.Queued = queued
			out[sessionText] = a
		}
		if err = errors.Join(pendRows.Err(), pendRows.Close()); err != nil {
			return nil, err
		}
	}
	return out, nil
}
