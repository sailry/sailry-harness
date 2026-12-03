package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type ProjectTaskRoute struct {
	Input       protocol.StartProjectTaskInput
	Outbound    protocol.Request
	Name        string
	Revision    uint64
	Source      *protocol.SessionID
	SourceTurn  *protocol.TurnID
	Stop        *protocol.RequestID
	StopSession protocol.SessionID
}

const routeSelect = "SELECT input,outbound,name,revision,source,source_turn,stop_id,stop_session FROM project_task_routes"

func scanTaskRoute(row interface{ Scan(...any) error }) (ProjectTaskRoute, error) {
	var route ProjectTaskRoute
	var input, outbound []byte
	var source, turn, stop, session *string
	if err := row.Scan(&input, &outbound, &route.Name, &route.Revision, &source, &turn, &stop, &session); err != nil {
		return route, err
	}
	if stop != nil {
		id, err := protocol.ParseRequestID(*stop)
		if err != nil {
			return route, err
		}
		route.Stop = &id
		if session == nil {
			return route, invalid("missing task stop session")
		}
		if route.StopSession, err = protocol.ParseSessionID(*session); err != nil {
			return route, err
		}
	}
	if err := json.Unmarshal(input, &route.Input); err != nil {
		return route, err
	}
	if err := json.Unmarshal(outbound, &route.Outbound); err != nil {
		return route, err
	}
	if source != nil {
		id, err := protocol.ParseSessionID(*source)
		if err != nil {
			return route, err
		}
		route.Source = &id
		parent, err := protocol.ParseTurnID(*turn)
		if err != nil {
			return route, err
		}
		route.SourceTurn = &parent
	}
	return route, nil
}

func ReadTaskRoute(ctx context.Context, db *sql.Conn, input protocol.StartProjectTaskInput) (*ProjectTaskRoute, error) {
	if input.Task == nil || *input.Task == (protocol.RequestID{}) || input.ExecutionNode == nil {
		return nil, invalid("routed work requires a task and executor")
	}
	u, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	route, err := scanTaskRoute(db.QueryRowContext(ctx, routeSelect+" WHERE id=? AND owner=?", input.Task.String(), u.ID.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !sameProjectTaskInput(route.Input, input) {
		return nil, fault(protocol.ErrorCodeConflict, "task ID is associated with different routed work")
	}
	return &route, nil
}

func TaskRouteOwnerKeys(ctx context.Context, db *sql.Conn, input protocol.StartProjectTaskInput) (role, team, group string, err error) {
	if input.Role != nil {
		v, e := readSelectedRole(ctx, db, *input.Role)
		if e != nil {
			return "", "", "", e
		}
		role = v.Key
	}
	if input.Team != nil {
		v, e := readSelectedTeam(ctx, db, *input.Team)
		if e != nil {
			return "", "", "", e
		}
		team = v.Key
	}
	if input.SourceGroup != nil {
		v, e := ReadTeam(ctx, db, *input.SourceGroup)
		if e != nil {
			return "", "", "", e
		}
		if v == nil {
			return "", "", "", invalid("source team is unavailable")
		}
		group = v.Key
	}
	return
}

// The desktop's provider ID can belong to a different user on this executor.
// Resolve it with the same mapping as configuration sync, then use the local grant.
func routedTaskModelConfig(ctx context.Context, db *sql.Conn, config protocol.SessionConfig, selection protocol.RoleModel) (protocol.SessionConfig, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return config, err
	}
	id, err := mirrorID(ctx, db, user, "providers", selection.Provider)
	if err != nil {
		return config, err
	}
	provider, err := listedRoleProvider(ctx, db, id)
	if err != nil {
		return config, err
	}
	config.Provider, config.Model, config.Credential = provider.ID, selection.Model, provider.Credential
	if selection.Effort != nil {
		config.Effort = *selection.Effort
	}
	if selection.Features != nil {
		config.Features = *selection.Features
	}
	return config, nil
}

func ReserveTaskRoute(ctx context.Context, db *sql.Conn, route ProjectTaskRoute) (ProjectTaskRoute, error) {
	old, err := ReadTaskRoute(ctx, db, route.Input)
	if err != nil {
		return route, err
	}
	if old != nil {
		if !sameTaskPointer(route.Source, old.Source) || !sameTaskPointer(route.SourceTurn, old.SourceTurn) {
			return route, projectTaskDenied()
		}
		return *old, nil
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return route, err
	}
	if !user.Local {
		return route, projectTaskDenied()
	}
	var exists bool
	if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM project_task_work WHERE id=?)", route.Input.Task.String()).Scan(&exists); err != nil {
		return route, err
	}
	if exists {
		return route, fault(protocol.ErrorCodeConflict, "task ID already belongs to local work")
	}
	input, err := json.Marshal(route.Input)
	if err != nil {
		return route, err
	}
	outbound, err := json.Marshal(route.Outbound)
	if err != nil {
		return route, err
	}
	var source, turn any
	if route.Source != nil {
		source = route.Source.String()
		turn = route.SourceTurn.String()
	}
	_, err = db.ExecContext(ctx, "INSERT INTO project_task_routes(id,owner,peer,name,input,outbound,source,source_turn) VALUES(?,?,?,?,?,?,?,?)", route.Input.Task.String(), user.ID.String(), route.Outbound.Target[:], route.Name, input, outbound, source, turn)
	return route, err
}

func ListTaskRoutes(ctx context.Context, db *sql.Conn, peer protocol.NodeID) ([]ProjectTaskRoute, error) {
	u, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, routeSelect+" WHERE owner=? AND peer=? AND (tracking='stopping' OR (tracking='active' AND revision=0)) ORDER BY rowid", u.ID.String(), peer[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var routes []ProjectTaskRoute
	for rows.Next() {
		r, e := scanTaskRoute(rows)
		if e != nil {
			return nil, e
		}
		routes = append(routes, r)
	}
	return routes, rows.Err()
}

// Changed receipts reuse the event journal and its monotonic watermark. An
// inactive task can receive new work without making controllers poll its history.
func changedProjectTaskWork(ctx context.Context, db *sql.Conn, after uint64) (protocol.ProjectTaskWorkPage, error) {
	page := protocol.ProjectTaskWorkPage{Tasks: []protocol.ProjectTaskWork{}}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return page, err
	}
	through, err := EventCursor(ctx, db)
	if err != nil {
		return page, err
	}
	if after > through {
		// Restoring an executor backup may rewind its event counter.
		after = 0
	}
	page.ThroughEvent = &through
	rows, err := db.QueryContext(ctx, `SELECT cursor,json_extract(body,'$.data.task') FROM events
		WHERE json_extract(body,'$.kind')='project_task_work_changed' AND (CASE WHEN json_valid(audience) THEN json_extract(audience,'$.owner') END)=?
		AND cursor>? AND cursor<=? ORDER BY cursor LIMIT 65`, user.ID.String(), after, through)
	if err != nil {
		return page, err
	}
	type change struct {
		cursor uint64
		id     *string
	}
	var changes []change
	for rows.Next() {
		var e change
		if err := rows.Scan(&e.cursor, &e.id); err != nil {
			rows.Close()
			return page, err
		}
		changes = append(changes, e)
	}
	if err := rows.Close(); err != nil {
		return page, err
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	seen := map[string]bool{}
	size, last := 0, after
	for i, e := range changes {
		if i == 64 || size >= protocol.MAX_FRAME_BYTES/4 {
			page.ThroughEvent = &last
			break
		}
		last = e.cursor
		if e.id == nil || seen[*e.id] {
			continue
		}
		seen[*e.id] = true
		var raw []byte
		err := db.QueryRowContext(ctx, `SELECT `+projectTaskWorkBody+projectTaskWorkAccess+` AND w.id=?2 AND w.session IS NOT NULL`, user.ID.String(), *e.id).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return page, err
		}
		var work protocol.ProjectTaskWork
		if err := json.Unmarshal(raw, &work); err != nil {
			return page, err
		}
		size += len(raw)
		page.Tasks = append(page.Tasks, work)
	}
	return page, nil
}

func ReportRoute(ctx context.Context, db *sql.Conn, owner protocol.UserID, peer protocol.NodeID, task protocol.RequestID) (*ProjectTaskRoute, error) {
	r, err := scanTaskRoute(db.QueryRowContext(ctx, routeSelect+` WHERE owner=? AND peer=? AND id=? AND tracking IN ('active','idle')`, owner.String(), peer[:], task.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

func routedTaskReceipt(ctx context.Context, db *sql.Conn, node protocol.NodeID, task protocol.RequestID, includeStopping bool) (protocol.ProjectTaskWork, error) {
	var work protocol.ProjectTaskWork
	owner, err := CurrentUser(ctx, db)
	if err != nil {
		return work, err
	}
	if !owner.Local {
		return work, projectTaskDenied()
	}
	var body, peer []byte
	err = db.QueryRowContext(ctx, `SELECT w.body,r.peer FROM project_task_routes r
		JOIN project_task_work w ON w.id=r.id AND w.owner=r.owner
		WHERE r.id=? AND r.owner=? AND (? OR r.stop_id IS NULL) AND w.project IS NULL AND w.session IS NULL`, task.String(), owner.ID.String(), includeStopping).Scan(&body, &peer)
	if errors.Is(err, sql.ErrNoRows) {
		return work, fault(protocol.ErrorCodeNotFound, "routed task delivery is unavailable")
	}
	if err != nil {
		return work, err
	}
	if err = json.Unmarshal(body, &work); err != nil {
		return work, err
	}
	if work.ID != task || work.ExecutionNode == nil || !bytes.Equal(work.ExecutionNode[:], peer) || work.Session == nil {
		return work, projectTaskDenied()
	}
	_, err = SyncPeer(ctx, db, node, *work.ExecutionNode, "executor")
	return work, err
}

// RoutedTaskSession resolves the saved execution session on its current pairing.
// A stop request ends execution without removing the owner's access to history.
func RoutedTaskSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, task protocol.RequestID, session protocol.SessionID) (protocol.NodeID, error) {
	work, err := routedTaskReceipt(ctx, db, node, task, true)
	if err != nil {
		return protocol.NodeID{}, err
	}
	if *work.Session != session {
		return protocol.NodeID{}, projectTaskDenied()
	}
	return *work.ExecutionNode, nil
}

// RoutedTaskDelivery resolves a local owner's receipt to the paired executor
// and session. Older revisions may be presented for exact admission replay.
func RoutedTaskDelivery(ctx context.Context, db *sql.Conn, node protocol.NodeID, task protocol.RequestID, revision uint64) (protocol.ProjectTaskWork, error) {
	work, err := routedTaskReceipt(ctx, db, node, task, false)
	if err != nil {
		return work, err
	}
	if revision == 0 || work.Revision < revision || work.Revision == revision && work.State != protocol.ProjectTaskWorkSubmitted {
		return work, fault(protocol.ErrorCodeRevisionConflict, "the project task delivery has changed")
	}
	return work, nil
}

// Keep the desktop's recipient references and the executor's receipt and last
// report. An old or repeated report cannot replace a newer acknowledgement.
func SaveRoutedWork(ctx context.Context, db *sql.Conn, route ProjectTaskRoute, work protocol.ProjectTaskWork) (protocol.ProjectTaskWork, bool, error) {
	u, err := CurrentUser(ctx, db)
	if err != nil {
		return work, false, err
	}
	if !u.Local || route.Input.Task == nil || work.ID != *route.Input.Task || work.Project != route.Input.Project || work.Session == nil || work.Turn == nil || work.Revision == 0 || !work.State.Valid() {
		return work, false, invalid("invalid routed task receipt")
	}
	work.Source, work.SourceTurn, work.SourceGroup, work.ParentTask = route.Source, route.SourceTurn, route.Input.SourceGroup, route.Input.ParentTask
	work.ExecutionNode, work.ExecutionName = route.Input.ExecutionNode, route.Name
	work.Role, work.Team = route.Input.Role, route.Input.Team
	outbound, err := json.Marshal(route.Outbound)
	if err != nil {
		return work, false, err
	}
	var current, previous []byte
	var revision uint64
	if err = db.QueryRowContext(ctx, `SELECT r.outbound,r.revision,w.body FROM project_task_routes r
		LEFT JOIN project_task_work w ON w.id=r.id AND w.owner=r.owner AND w.project IS NULL AND w.session IS NULL
		WHERE r.id=? AND r.owner=? AND r.peer=?`, work.ID.String(), u.ID.String(), route.Outbound.Target[:]).Scan(&current, &revision, &previous); err != nil {
		return work, false, err
	}
	if !bytes.Equal(current, outbound) {
		return work, false, projectTaskDenied()
	}
	if revision > 0 {
		var stored protocol.ProjectTaskWork
		if err := json.Unmarshal(previous, &stored); err != nil {
			return work, false, err
		}
		if !sameTaskPointer(stored.Session, work.Session) || !sameTaskPointer(stored.Turn, work.Turn) {
			return work, false, invalid("task report refers to a different execution")
		}
		if work.Revision <= revision {
			return stored, false, nil
		}
	}
	body, err := json.Marshal(work)
	if err != nil {
		return work, false, err
	}
	input, err := json.Marshal(route.Input)
	if err != nil {
		return work, false, err
	}
	var source any
	if work.Source != nil {
		source = work.Source.String()
	}
	_, err = db.ExecContext(ctx, `INSERT INTO project_task_work(id,owner,source,input,body) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body WHERE owner=excluded.owner AND project IS NULL AND session IS NULL`, work.ID.String(), u.ID.String(), source, input, body)
	if err != nil {
		return work, false, err
	}
	tracking := "active"
	if work.State == protocol.ProjectTaskWorkSubmitted || work.State == protocol.ProjectTaskWorkNeedsInput || work.State == protocol.ProjectTaskWorkFailed {
		tracking = "idle"
	}
	_, err = db.ExecContext(ctx, `UPDATE project_task_routes SET revision=?,tracking=CASE WHEN stop_id IS NULL THEN ? ELSE tracking END
		WHERE id=? AND owner=?`, work.Revision, tracking, work.ID.String(), u.ID.String())
	return work, err == nil, err
}

// QueueTaskRouteStop persists one receipt ID for all deliveries of this stop.
func QueueTaskRouteStop(ctx context.Context, db *sql.Conn, task protocol.RequestID, session protocol.SessionID) (protocol.NodeID, error) {
	var peer protocol.NodeID
	owner, err := CurrentUser(ctx, db)
	if err != nil {
		return peer, err
	}
	if !owner.Local {
		return peer, projectTaskDenied()
	}
	var raw []byte
	err = db.QueryRowContext(ctx, `SELECT r.peer FROM project_task_routes r JOIN project_task_work w ON w.id=r.id AND w.owner=r.owner
		WHERE r.id=? AND r.owner=? AND w.project IS NULL AND w.session IS NULL AND json_extract(w.body,'$.session')=?`,
		task.String(), owner.ID.String(), session.String()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return peer, fault(protocol.ErrorCodeNotFound, "routed task is unavailable")
	}
	if err != nil {
		return peer, err
	}
	if len(raw) != len(peer) {
		return peer, invalid("invalid task execution peer")
	}
	copy(peer[:], raw)
	_, err = db.ExecContext(ctx, `UPDATE project_task_routes SET tracking='stopping',stop_id=?,stop_session=? WHERE id=? AND owner=? AND stop_id IS NULL`,
		protocol.NewRequestID().String(), session.String(), task.String(), owner.ID.String())
	return peer, err
}
