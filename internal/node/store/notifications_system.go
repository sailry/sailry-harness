package store

import (
	"context"
	"database/sql"
	"errors"
	"runtime"
	"strings"
	"time"
	"unicode"

	link "github.com/sailry/sailry-harness/internal/link/contract"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// System notices are committed with the state transition that produced them.

// insertNotice stores one durable notice and keeps the newest entries.
func insertNotice(ctx context.Context, db *sql.Conn, packageName string, content protocol.NotificationDraft, timestamp int64) (protocol.NotificationNotice, error) {
	return upsertNotice(ctx, db, packageName, "", content, timestamp)
}

func upsertNotice(ctx context.Context, db *sql.Conn, packageName, moduleID string, content protocol.NotificationDraft, timestamp int64) (protocol.NotificationNotice, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.NotificationNotice{}, err
	}
	if content.Key != "" && moduleID != "" {
		var existingBody []byte
		err := db.QueryRowContext(ctx, `SELECT body FROM notifications WHERE (owner=?1 OR (owner IS NULL AND ?1=(SELECT id FROM users WHERE local=1))) AND module_id=?2 AND notice_key=?3 ORDER BY sequence DESC LIMIT 1`, user.ID.String(), moduleID, content.Key).Scan(&existingBody)
		if err == nil {
			var existing protocol.NotificationNotice
			if err := decodeNotice(existingBody, &existing); err != nil {
				return protocol.NotificationNotice{}, err
			}
			sequence, err := NextCounter(ctx, db, CounterNotifications)
			if err != nil {
				return protocol.NotificationNotice{}, err
			}
			existing.Sequence = sequence
			existing.Content = content
			existing.TimestampMs = timestamp
			existing.Read = false
			body, err := encode(existing)
			if err != nil {
				return existing, err
			}
			if _, err := db.ExecContext(ctx, "UPDATE notifications SET sequence=?2, body=?3 WHERE id=?1", existing.ID.String(), sequence, body); err != nil {
				return existing, err
			}
			_, err = db.ExecContext(ctx, "DELETE FROM notifications WHERE sequence NOT IN (SELECT sequence FROM notifications ORDER BY sequence DESC LIMIT ?1)", protocol.NotificationLimit)
			return existing, err
		} else if !errors.Is(err, sql.ErrNoRows) {
			return protocol.NotificationNotice{}, err
		}
	}
	sequence, err := NextCounter(ctx, db, CounterNotifications)
	if err != nil {
		return protocol.NotificationNotice{}, err
	}
	value := protocol.NotificationNotice{ID: protocol.NewNotificationID(), Sequence: sequence, Package: packageName, Content: content, TimestampMs: timestamp}
	body, err := encode(value)
	if err != nil {
		return value, err
	}
	var modVal, keyVal any
	if moduleID != "" {
		modVal = moduleID
	}
	if content.Key != "" {
		keyVal = content.Key
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO notifications(sequence,id,body,owner,module_id,notice_key) VALUES(?1,?2,?3,?4,?5,?6)", sequence, value.ID.String(), body, user.ID.String(), modVal, keyVal); err != nil {
		return value, err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM notifications WHERE sequence NOT IN (SELECT sequence FROM notifications ORDER BY sequence DESC LIMIT ?1)", protocol.NotificationLimit)
	return value, err
}

func decodeNotice(body []byte, target *protocol.NotificationNotice) error {
	return protocol.DecodeAs(protocol.PeerData, body, target)
}

// runNoticed is the one rule for which finished run raises an outcome
// notice. A cancelled run was stopped by its user and a delegated run reports
// to its parent, so neither has one. A turn the user started reports every
// other outcome, and so does the turn a dispatch job admitted, whose user may
// be away. An automatic turn, one the Node started to deliver a background
// result or a package started as a continuation the user did not ask for,
// reports only a failure or an interruption: its success is a step of a chain
// whose owner reports the outcome, and a chain that broke is not silent.
func runNoticed(run protocol.ConversationRun, delegated, scheduled bool) bool {
	switch run.Status {
	case protocol.ConversationStatusCompleted:
		return !delegated && (scheduled || !automaticRun(run))
	case protocol.ConversationStatusFailed, protocol.ConversationStatusInterrupted:
		return !delegated
	}
	return false
}

// automaticRun reports whether nobody asked for the run's turn: a notice turn
// or a package continuation other than one the user asked for.
func automaticRun(run protocol.ConversationRun) bool {
	return run.Notice || run.Continuation != nil && !run.Continuation.User
}

// runNotice stores the outcome notice of a finished run that runNoticed
// admits. A failure that a diagnostic of the same turn already explains is
// not reported twice.
func runNotice(ctx context.Context, db *sql.Conn, run protocol.ConversationRun) ([]protocol.Event, error) {
	if !runNoticed(run, false, true) {
		return nil, nil
	}
	session, err := ReadSession(ctx, db, run.Session)
	if err != nil {
		return nil, err
	}
	if session.Config.Silent {
		return nil, nil
	}
	scheduled := false
	if automaticRun(run) && run.Status == protocol.ConversationStatusCompleted {
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM dispatch_jobs j JOIN requests r ON r.id=json_extract(j.body,'$.request')
			WHERE r.status='completed' AND json_extract(r.result,'$.Ok.kind')='queued_turn'
			AND json_extract(r.result,'$.Ok.data.id')=?1)`, run.Turn.String()).Scan(&scheduled); err != nil {
			return nil, err
		}
	}
	if !runNoticed(run, session.Delegation != nil, scheduled) {
		return nil, nil
	}
	kind := protocol.NotificationKindSuccess
	if run.Status != protocol.ConversationStatusCompleted {
		kind = protocol.NotificationKindError
		explained, err := runExplained(ctx, db, run)
		if err != nil || explained {
			return nil, err
		}
	}
	details := protocol.NotificationDetailsTask{Turn: run.Turn, Status: run.Status, StartedMs: run.StartedMs, FinishedMs: run.FinishedMs}
	if run.Error != nil {
		details.Error = &run.Error.Code
	}
	timestamp := int64(0)
	if run.FinishedMs != nil {
		timestamp = *run.FinishedMs
	}
	notice, err := insertNotice(ctx, db, "", protocol.NotificationDraft{
		Title: session.Activity.Title, Kind: kind, Session: &run.Session,
		Details: &protocol.NotificationDetails{Kind: "task", Data: &details},
	}, timestamp)
	if err != nil {
		return nil, err
	}
	return []protocol.Event{{Kind: "notification_changed", Data: notice}}, nil
}

// runExplained reports whether a compaction failure that stopped the turn or
// a system diagnostic of the run's own incident already told this failure.
func runExplained(ctx context.Context, db *sql.Conn, run protocol.ConversationRun) (bool, error) {
	failures, err := readBodies[protocol.ConversationCompactionFailure](ctx, db, `SELECT json_extract(body,'$.metadata.compaction.failure') FROM agent_events
		WHERE turn=?1 AND json_extract(body,'$.provenance.author')='system' AND json_type(body,'$.metadata.compaction.failure')='object'`, run.Turn.String())
	if err != nil {
		return false, err
	}
	for _, failure := range failures {
		if !failure.Continued {
			return true, nil
		}
	}
	if run.Error == nil || run.Error.Details == nil || run.Error.Details.Kind != "system_diagnostic" {
		return false, nil
	}
	report, valid := protocol.DataAs[protocol.NotificationSystemSystemDiagnostic](run.Error.Details.Data)
	if !valid {
		return false, nil
	}
	notices, err := ReadNotifications(ctx, db)
	if err != nil {
		return false, err
	}
	for _, notice := range notices {
		if notice.Content.Details == nil || notice.Content.Details.Kind != "system" {
			continue
		}
		existing, valid := protocol.DataAs[protocol.NotificationSystemSystemDiagnostic](notice.Content.Details.Data)
		if valid && existing.Incident == report.Incident && existing.Turn != nil && *existing.Turn == run.Turn {
			return true, nil
		}
	}
	return false, nil
}

// compactionNotice reports a compaction failure the system recorded in the
// conversation as a diagnostic of that entry.
func compactionNotice(ctx context.Context, db *sql.Conn, session protocol.SessionID, record canonical.Record, sequence uint64) ([]protocol.Event, error) {
	if record.Provenance.Author != "system" || record.Metadata.Compaction == nil || record.Metadata.Compaction.Failure == nil {
		return nil, nil
	}
	notice, err := insertNotice(ctx, db, "", protocol.NotificationDraft{
		Kind: protocol.NotificationKindError, Session: &session,
		Details: &protocol.NotificationDetails{Kind: "diagnostic", Data: &protocol.NotificationDetailsDiagnostic{
			Event: record.ID, Sequence: sequence, Turn: record.Turn,
			Cause:   protocol.NotificationDetailsCause{Kind: "compaction", Data: record.Metadata.Compaction.Failure},
			Version: link.CurrentProductVersion(), Platform: runtime.GOOS + "-" + runtime.GOARCH,
		}},
	}, record.Created.UnixMilli())
	if err != nil {
		return nil, err
	}
	return []protocol.Event{{Kind: "notification_changed", Data: notice}}, nil
}

// waitingNotice keeps one durable notice while a turn that a dispatch job
// started waits for an approval or an answer: nobody may be connected when a
// scheduled run stops for its user. The notice is a task notice whose status
// is still running; its kind is warning for an approval and info for input,
// and it has no finish time while the wait is open. When the wait ends the
// notice gets its finish time. An answer or a stop settles it as read; a
// request that expired or was interrupted with nobody there stays unread for
// its user's return.
func waitingNotice(ctx context.Context, db *sql.Conn, session protocol.SessionID, summary protocol.ActivitySummary) ([]protocol.Event, error) {
	open, err := readBodies[protocol.NotificationNotice](ctx, db, `SELECT body FROM notifications
		WHERE json_extract(body,'$.content.session')=?1 AND json_extract(body,'$.content.details.type')='task'
		AND json_extract(body,'$.content.details.data.status')='running' AND json_extract(body,'$.content.details.data.finished_ms') IS NULL
		ORDER BY sequence`, session.String())
	if err != nil {
		return nil, err
	}
	waiting := summary.Run != nil && summary.Run.Status == protocol.ConversationStatusRunning && summary.Waiting != nil
	kind := protocol.NotificationKindInfo
	if waiting && *summary.Waiting == protocol.ActivityWaitingApproval {
		kind = protocol.NotificationKindWarning
	}
	now := time.Now().UnixMilli()
	events := []protocol.Event{}
	told := false
	for _, notice := range open {
		task, valid := protocol.DataAs[protocol.NotificationDetailsTask](notice.Content.Details.Data)
		if !valid {
			continue
		}
		if waiting && task.Turn == summary.Run.Turn && notice.Content.Kind == kind {
			told = true
			continue
		}
		var unanswered bool
		if err := db.QueryRowContext(ctx, `SELECT (EXISTS(SELECT 1 FROM agent_approvals WHERE turn=?1 AND json_extract(body,'$.state') IN ('cancelled','interrupted'))
			OR EXISTS(SELECT 1 FROM agent_questions WHERE turn=?1 AND json_extract(body,'$.state.kind') IN ('timed_out','interrupted')))
			AND NOT EXISTS(SELECT 1 FROM agent_runs WHERE turn=?1 AND json_extract(body,'$.status') IN ('stopping','cancelled'))`, task.Turn.String()).Scan(&unanswered); err != nil {
			return nil, err
		}
		task.FinishedMs = &now
		notice.Content.Details.Data = &task
		notice.Read = notice.Read || !unanswered
		if err := putNotice(ctx, db, notice); err != nil {
			return nil, err
		}
		events = append(events, protocol.Event{Kind: "notification_changed", Data: notice})
	}
	if !waiting || told {
		return events, nil
	}
	if sess, err := ReadSession(ctx, db, session); err == nil {
		if sess.Config.Silent {
			return events, nil
		}
		if kind == protocol.NotificationKindWarning {
			perm := sess.Config.Permission
			if settings, serr := readTurnSettings(ctx, db, summary.Run.Turn); serr == nil && settings.turn.Config.Permission != "" {
				perm = settings.turn.Config.Permission
			}
			if perm == protocol.PermissionSmart {
				return events, nil
			}
		}
	}
	if summary.Run.TurnOrigin == nil {
		var dispatched bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM dispatch_jobs j JOIN requests r ON r.id=json_extract(j.body,'$.request')
		WHERE j.status='running' AND r.status='completed' AND json_extract(r.result,'$.Ok.kind')='queued_turn'
		AND json_extract(r.result,'$.Ok.data.id')=?1)
		OR EXISTS(SELECT 1 FROM project_task_work WHERE session=?2)`, summary.Run.Turn.String(), session.String()).Scan(&dispatched); err != nil || !dispatched {
			return events, err
		}
	}
	notice, err := insertNotice(ctx, db, "", protocol.NotificationDraft{
		Title: summary.Title, Kind: kind, Session: &session,
		Details: &protocol.NotificationDetails{Kind: "task", Data: &protocol.NotificationDetailsTask{
			Turn: summary.Run.Turn, Status: protocol.ConversationStatusRunning, StartedMs: summary.Run.StartedMs,
		}},
	}, now)
	if err != nil {
		return nil, err
	}
	return append(events, protocol.Event{Kind: "notification_changed", Data: notice}), nil
}

// NotifyWaitingApproval records a durable approval notice when an automated
// reviewer (such as Smart Permission) could not reach a verdict and fell back
// to manual human approval.
func NotifyWaitingApproval(ctx context.Context, db *sql.Conn, session protocol.SessionID, turn protocol.TurnID, now time.Time) ([]protocol.Event, error) {
	sess, err := ReadSession(ctx, db, session)
	if err != nil || sess.Config.Silent {
		return nil, err
	}
	summary, err := readActivity(ctx, db, session)
	if err != nil {
		return nil, err
	}
	if summary.Run == nil || summary.Run.Turn != turn || summary.Run.Status != protocol.ConversationStatusRunning ||
		summary.Waiting == nil || *summary.Waiting != protocol.ActivityWaitingApproval {
		return nil, nil
	}
	open, err := readBodies[protocol.NotificationNotice](ctx, db, `SELECT body FROM notifications
		WHERE json_extract(body,'$.content.session')=?1 AND json_extract(body,'$.content.details.type')='task'
		AND json_extract(body,'$.content.details.data.status')='running' AND json_extract(body,'$.content.details.data.finished_ms') IS NULL`, session.String())
	if err != nil {
		return nil, err
	}
	for _, n := range open {
		if task, ok := protocol.DataAs[protocol.NotificationDetailsTask](n.Content.Details.Data); ok && task.Turn == turn && n.Content.Kind == protocol.NotificationKindWarning {
			return nil, nil
		}
	}
	notice, err := insertNotice(ctx, db, "", protocol.NotificationDraft{
		Title: summary.Title, Kind: protocol.NotificationKindWarning, Session: &session,
		Details: &protocol.NotificationDetails{Kind: "task", Data: &protocol.NotificationDetailsTask{
			Turn: turn, Status: protocol.ConversationStatusRunning, StartedMs: summary.Run.StartedMs,
		}},
	}, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	return []protocol.Event{{Kind: "notification_changed", Data: notice}}, nil
}

// dispatchNotice reports a callback that failed or whose outcome is unknown,
// once per job. A job that admitted a turn is reported by that turn's own
// run notice instead.
func dispatchNotice(ctx context.Context, db *sql.Conn, job protocol.DispatchJob, reference *protocol.PluginReference, timestamp int64) ([]protocol.Event, error) {
	if job.Error == nil || job.Status != protocol.DispatchStatusFailed && job.Status != protocol.DispatchStatusUnknown {
		return nil, nil
	}
	var admitted bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM requests WHERE id=?1 AND status='completed' AND json_extract(result,'$.Ok.kind')='queued_turn')", job.Request.String()).Scan(&admitted); err != nil || admitted {
		return nil, err
	}
	report := protocol.NotificationSystemSystemDiagnostic{
		Incident: job.Request, Source: protocol.NotificationSystemSystemSourcePluginCallback,
		Phase: protocol.NotificationSystemDiagnosticPhaseCallback, Reason: protocol.NotificationSystemDiagnosticReasonFailure,
		Code: job.Error.Code, Request: &job.Request, Operation: &job.Handler,
		Version: link.CurrentProductVersion(), Platform: runtime.GOOS + "-" + runtime.GOARCH,
	}
	if reference != nil {
		version := "unknown"
		if err := db.QueryRowContext(ctx, "SELECT coalesce(json_extract(body,'$.summary.version'),'unknown') FROM plugin_packages WHERE digest=?1 AND name=?2", reference.Digest, reference.Name).Scan(&version); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		report.Plugin = &protocol.NotificationSystemDiagnosticPlugin{Name: reference.Name, Version: version}
	}
	// A handler name is the package's own text and need not be a report token.
	if !pluginStatusDiagnosticValid(report) {
		report.Operation = nil
	}
	if !pluginStatusDiagnosticValid(report) {
		report.Plugin = nil
	}
	return RecordPluginStatusDiagnostic(ctx, db, report, timestamp)
}

// PublishSystemNotification stores one durable user-scoped notification inside
// the caller's transaction and returns its notification_changed event.
func PublishSystemNotification(ctx context.Context, db *sql.Conn, draft protocol.NotificationDraft, now time.Time) (protocol.NotificationNotice, protocol.Event, error) {
	return PublishModuleNotification(ctx, db, "", draft, now)
}

// PublishModuleNotification stores or updates (when draft.Key is set) one
// durable user-scoped notification scoped to moduleID and returns its
// notification_changed event.
func PublishModuleNotification(ctx context.Context, db *sql.Conn, moduleID string, draft protocol.NotificationDraft, now time.Time) (protocol.NotificationNotice, protocol.Event, error) {
	if draft.Key != "" && moduleID == "" {
		return protocol.NotificationNotice{}, protocol.Event{}, fault(protocol.ErrorCodePermissionDenied, "notification key requires module identity")
	}
	if err := validateNotificationDraft(ctx, db, draft); err != nil {
		return protocol.NotificationNotice{}, protocol.Event{}, err
	}
	notice, err := upsertNotice(ctx, db, "", moduleID, draft, now.UnixMilli())
	if err != nil {
		return protocol.NotificationNotice{}, protocol.Event{}, err
	}
	return notice, protocol.Event{Kind: "notification_changed", Data: notice}, nil
}

// ResolveModuleNotification removes any durable notification matching
// (localUser, moduleID, key) and returns notifications_dismissed when any were
// deleted. Resolving a missing key is a no-op.
func ResolveModuleNotification(ctx context.Context, db *sql.Conn, moduleID, key string) ([]protocol.Event, error) {
	if moduleID == "" {
		return nil, fault(protocol.ErrorCodePermissionDenied, "module identity is required")
	}
	if key == "" || len(key) > 256 || strings.TrimSpace(key) != key || strings.ContainsFunc(key, unicode.IsControl) {
		return nil, invalid("invalid notification key")
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id FROM notifications WHERE (owner=?1 OR (owner IS NULL AND ?1=(SELECT id FROM users WHERE local=1))) AND module_id=?2 AND notice_key=?3`, user.ID.String(), moduleID, key)
	if err != nil {
		return nil, err
	}
	var ids []protocol.NotificationID
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		var id protocol.NotificationID
		if err := id.UnmarshalText([]byte(raw)); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	for _, id := range ids {
		if err := retainResourceAudience(ctx, db, "notification", id.String()); err != nil {
			return nil, err
		}
		if _, err := db.ExecContext(ctx, "DELETE FROM notifications WHERE id=?1", id.String()); err != nil {
			return nil, err
		}
	}
	return []protocol.Event{{Kind: "notifications_dismissed", Data: protocol.EventNotificationsDismissedPayload{IDs: ids}}}, nil
}

// ProjectTaskReportNotice records a durable fallback notification when an
// executing task explicitly requests user input or submits a formal delivery
// and no product-level board observer claimed notification delivery.
func ProjectTaskReportNotice(ctx context.Context, db *sql.Conn, work protocol.ProjectTaskWork, now time.Time) ([]protocol.Event, error) {
	var heading string
	var kind protocol.NotificationKind
	switch work.State {
	case protocol.ProjectTaskWorkNeedsInput:
		heading, kind = "Waiting for reply", protocol.NotificationKindWarning
	case protocol.ProjectTaskWorkSubmitted:
		heading, kind = "Ready for review", protocol.NotificationKindInfo
	default:
		return nil, nil
	}
	title := strings.TrimSpace(work.Title)
	if title == "" {
		title = heading
	}
	title = truncateUTF8Bytes(title, 512)
	message := work.Detail
	if runes := []rune(message); len(runes) > 200 {
		message = string(runes[:200]) + "…"
	}
	draft := protocol.NotificationDraft{
		Title:        title,
		Message:      message,
		Kind:         kind,
		Session:      work.Session,
		Presentation: &protocol.NotificationPresentation{Heading: heading},
	}
	notice, err := insertNotice(ctx, db, "", draft, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	return []protocol.Event{{Kind: "notification_changed", Data: notice}}, nil
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	return strings.TrimSpace(s[:cut])
}
