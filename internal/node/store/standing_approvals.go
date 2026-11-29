package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	standingApprovalMaxModuleLen = 64
	standingApprovalMaxNoteRunes = 500
)

func validateStandingApprovalModule(module string) error {
	if module == "" || len(module) > standingApprovalMaxModuleLen {
		return invalid("standing approval module is invalid")
	}
	for i := 0; i < len(module); i++ {
		b := module[i]
		alnum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		extra := i > 0 && (b == '.' || b == '_' || b == '/' || b == '-')
		if !alnum && !extra {
			return invalid("standing approval module is invalid")
		}
	}
	return nil
}

func validateStandingApprovalOperation(operation protocol.ToolOperation) error {
	if operation == "" {
		return invalid("standing approval operation is required")
	}
	var parsed protocol.ToolOperation
	if err := parsed.UnmarshalText([]byte(operation)); err != nil {
		return invalid("standing approval operation is invalid")
	}
	return nil
}

func validateStandingApprovalNote(note string) (string, error) {
	trimmed := strings.TrimSpace(note)
	if utf8.RuneCountInString(trimmed) > standingApprovalMaxNoteRunes {
		return "", invalid("standing approval note is too long")
	}
	for _, r := range trimmed {
		if r == 0 || (unicode.IsControl(r) && r != ' ') {
			return "", invalid("standing approval note contains invalid characters")
		}
	}
	return trimmed, nil
}

func requireLocalStandingApprovalUser(ctx context.Context, db *sql.Conn) (protocol.User, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.User{}, err
	}
	if !user.Local || user.State != "active" {
		return protocol.User{}, fault(protocol.ErrorCodePermissionDenied, "standing approvals are only available to the local user")
	}
	return user, nil
}

// ReadStandingApprovalsRevision returns a monotonic revision counter for the
// current user's standing approvals. It advances on every create, consume, and
// revocation.
func ReadStandingApprovalsRevision(ctx context.Context, db *sql.Conn) (uint64, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return 0, err
	}
	if !user.Local {
		return 0, nil
	}
	var rev uint64
	if err := db.QueryRowContext(ctx, `SELECT coalesce(sum(revision),0) FROM standing_approvals WHERE user=?1`, user.ID.String()).Scan(&rev); err != nil {
		return 0, err
	}
	return rev, nil
}

func scanStandingApproval(row interface{ Scan(...any) error }) (protocol.StandingApproval, error) {
	grant := protocol.DefaultStandingApproval()
	var (
		idText, module, opText, note string
		projectText                  sql.NullString
		revision, uses               uint64
		maxUses                      sql.NullInt64
		expiresAt, revokedAt         sql.NullInt64
		createdAt                    int64
	)
	if err := row.Scan(&idText, &module, &opText, &projectText, &revision, &maxUses, &uses, &expiresAt, &createdAt, &revokedAt, &note); err != nil {
		return grant, err
	}
	id, err := protocol.ParseStandingApprovalID(idText)
	if err != nil {
		return grant, err
	}
	var op protocol.ToolOperation
	if err := op.UnmarshalText([]byte(opText)); err != nil {
		return grant, err
	}
	grant.ID = id
	grant.Revision = revision
	grant.Module = module
	grant.Operation = op
	grant.Uses = uses
	grant.CreatedAtMs = createdAt
	grant.Note = note
	if projectText.Valid {
		pid, err := protocol.ParseProjectID(projectText.String)
		if err != nil {
			return grant, err
		}
		grant.Scope.Project = &pid
	}
	if maxUses.Valid && maxUses.Int64 > 0 {
		v := uint64(maxUses.Int64)
		grant.MaxUses = &v
	}
	if expiresAt.Valid {
		v := expiresAt.Int64
		grant.ExpiresAtMs = &v
	}
	if revokedAt.Valid {
		v := revokedAt.Int64
		grant.RevokedAtMs = &v
	}
	return grant, nil
}

// ListStandingApprovals returns the local user's standing approvals matching
// filter. When filter.Project is set, both grants scoped to that project and
// all-project grants (project IS NULL) are returned because both apply to it.
func ListStandingApprovals(ctx context.Context, db *sql.Conn, filter protocol.CommandListStandingApprovalsPayload, now time.Time) ([]protocol.StandingApproval, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	if !user.Local || user.State != "active" {
		return []protocol.StandingApproval{}, nil
	}
	if filter.Module != "" {
		if err := validateStandingApprovalModule(filter.Module); err != nil {
			return nil, err
		}
	}
	if filter.Project != nil && *filter.Project == (protocol.ProjectID{}) {
		return nil, invalid("standing approval project filter is invalid")
	}
	var (
		clauses []string
		args    []any
	)
	clauses = append(clauses, "user=?1")
	args = append(args, user.ID.String())
	if filter.Module != "" {
		args = append(args, filter.Module)
		clauses = append(clauses, "module=?"+strconv.Itoa(len(args)))
	}
	if filter.Project != nil {
		args = append(args, filter.Project.String())
		clauses = append(clauses, "(project=?"+strconv.Itoa(len(args))+" OR project IS NULL)")
	}
	if !filter.IncludeHistory {
		args = append(args, now.UnixMilli())
		idx := strconv.Itoa(len(args))
		clauses = append(clauses, "revoked_at_ms IS NULL AND (expires_at_ms IS NULL OR expires_at_ms>?"+idx+") AND (max_uses IS NULL OR uses<max_uses)")
	}
	query := `SELECT id,module,operation,project,revision,max_uses,uses,expires_at_ms,created_at_ms,revoked_at_ms,note
FROM standing_approvals
WHERE ` + strings.Join(clauses, " AND ") + `
ORDER BY created_at_ms DESC, id DESC`
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.StandingApproval{}
	for rows.Next() {
		grant, err := scanStandingApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, grant)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateStandingApproval persists a new scoped standing approval grant for the
// local user and emits standing_approvals_changed.
func CreateStandingApproval(ctx context.Context, db *sql.Conn, draft protocol.StandingApprovalDraft, now time.Time) (protocol.StandingApproval, []protocol.Event, error) {
	user, err := requireLocalStandingApprovalUser(ctx, db)
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	if err := validateStandingApprovalModule(draft.Module); err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	if err := validateStandingApprovalOperation(draft.Operation); err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	note, err := validateStandingApprovalNote(draft.Note)
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	var projectArg any
	if draft.Scope.Project != nil {
		if *draft.Scope.Project == (protocol.ProjectID{}) {
			return protocol.StandingApproval{}, nil, invalid("standing approval project scope is invalid")
		}
		if err := checkProjectTaskProject(ctx, db, *draft.Scope.Project, false); err != nil {
			return protocol.StandingApproval{}, nil, err
		}
		projectArg = draft.Scope.Project.String()
	}
	var maxUsesArg any
	if draft.MaxUses != nil {
		if *draft.MaxUses == 0 || *draft.MaxUses > math.MaxInt64 {
			return protocol.StandingApproval{}, nil, invalid("standing approval max uses must be positive")
		}
		maxUsesArg = int64(*draft.MaxUses)
	}
	nowMs := now.UnixMilli()
	var expiresArg any
	if draft.ExpiresAtMs != nil {
		if *draft.ExpiresAtMs <= nowMs {
			return protocol.StandingApproval{}, nil, invalid("standing approval expiry must be in the future")
		}
		expiresArg = *draft.ExpiresAtMs
	}
	id := protocol.NewStandingApprovalID()
	if _, err := db.ExecContext(ctx, `INSERT INTO standing_approvals(id,user,module,operation,project,revision,max_uses,uses,expires_at_ms,created_at_ms,revoked_at_ms,note)
VALUES(?1,?2,?3,?4,?5,1,?6,0,?7,?8,NULL,?9)`,
		id.String(), user.ID.String(), draft.Module, string(draft.Operation), projectArg, maxUsesArg, expiresArg, nowMs, note); err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	grant := protocol.StandingApproval{
		ID:          id,
		Revision:    1,
		Module:      draft.Module,
		Operation:   draft.Operation,
		Scope:       draft.Scope,
		MaxUses:     draft.MaxUses,
		Uses:        0,
		ExpiresAtMs: draft.ExpiresAtMs,
		CreatedAtMs: nowMs,
		Note:        note,
	}
	rev, err := ReadStandingApprovalsRevision(ctx, db)
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	return grant, []protocol.Event{{Kind: "standing_approvals_changed", Data: protocol.EventStandingApprovalsChangedPayload{Revision: rev}}}, nil
}

// RevokeStandingApproval immediately revokes an active standing approval grant,
// requiring a matching expected revision.
func RevokeStandingApproval(ctx context.Context, db *sql.Conn, id protocol.StandingApprovalID, expectedRevision uint64, now time.Time) (protocol.StandingApproval, []protocol.Event, error) {
	user, err := requireLocalStandingApprovalUser(ctx, db)
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	row := db.QueryRowContext(ctx, `SELECT id,module,operation,project,revision,max_uses,uses,expires_at_ms,created_at_ms,revoked_at_ms,note
FROM standing_approvals WHERE id=?1 AND user=?2`, id.String(), user.ID.String())
	grant, err := scanStandingApproval(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.StandingApproval{}, nil, fault(protocol.ErrorCodeNotFound, "standing approval does not exist")
	}
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	if err := checkRevision(grant.Revision, expectedRevision); err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	if grant.RevokedAtMs != nil {
		return protocol.StandingApproval{}, nil, fault(protocol.ErrorCodeConflict, "standing approval is already revoked")
	}
	revokedAt := now.UnixMilli()
	result, err := db.ExecContext(ctx, `UPDATE standing_approvals SET revoked_at_ms=?2, revision=revision+1
WHERE id=?1 AND user=?3 AND revision=?4 AND revoked_at_ms IS NULL`,
		id.String(), revokedAt, user.ID.String(), expectedRevision)
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	if affected != 1 {
		return protocol.StandingApproval{}, nil, fault(protocol.ErrorCodeRevisionConflict, "standing approval changed before revocation")
	}
	grant.RevokedAtMs = &revokedAt
	grant.Revision++
	rev, err := ReadStandingApprovalsRevision(ctx, db)
	if err != nil {
		return protocol.StandingApproval{}, nil, err
	}
	return grant, []protocol.Event{{Kind: "standing_approvals_changed", Data: protocol.EventStandingApprovalsChangedPayload{Revision: rev}}}, nil
}

// resolveStandingApprovalProject extracts the verified target project ID for an
// approval inside the same SQLite write transaction after ConfigureApproval has
// run. It never reads raw unvalidated model arguments.
func resolveStandingApprovalProject(ctx context.Context, db *sql.Conn, value protocol.ConversationApproval, binding *ApprovalBinding) (*protocol.ProjectID, error) {
	if projectTaskApprovalBinding(binding) {
		var prepared []byte
		if err := db.QueryRowContext(ctx, `SELECT prepared FROM agent_approvals WHERE id=?1`, value.ID.String()).Scan(&prepared); err != nil {
			return nil, err
		}
		var snapshot *projectTaskApproval
		if err := json.Unmarshal(prepared, &snapshot); err != nil || snapshot == nil {
			return nil, nil
		}
		if snapshot.Input.Project != (protocol.ProjectID{}) {
			pid := snapshot.Input.Project
			return &pid, nil
		}
		return nil, nil
	}
	var projectText sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT project FROM sessions WHERE id=?1`, value.Session.String()).Scan(&projectText); err != nil {
		return nil, err
	}
	if projectText.Valid {
		pid, err := protocol.ParseProjectID(projectText.String)
		if err != nil {
			return nil, err
		}
		return &pid, nil
	}
	var ns, kind, identity string
	var hasMembers bool
	err := db.QueryRowContext(ctx, `SELECT namespace,kind,identity,group_members IS NOT NULL FROM session_associations WHERE session=?1`, value.Session.String()).Scan(&ns, &kind, &identity, &hasMembers)
	if err == nil && !hasMembers {
		assoc := protocol.ConversationAssociation{Namespace: ns, Kind: kind, ID: identity}
		if leadProject, ok := assoc.ProjectLeadID(); ok {
			return &leadProject, nil
		}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return nil, nil
}

// TryConsumeStandingApproval attempts to satisfy a Pending approval using an
// active user-created standing approval grant inside the caller's active SQLite
// write transaction. Standing approvals are opt-in per tool invocation: the
// binding must set AllowStandingApproval to true. If AllowStandingApproval is
// false, the turn is ineligible (WorkModePlan, non-local user, plugin tool,
// missing module/operation, SSH trust), or no active grant matches, it leaves
// value untouched (Pending) and returns matched=false.
func TryConsumeStandingApproval(ctx context.Context, db *sql.Conn, value protocol.ConversationApproval, binding *ApprovalBinding, now time.Time) (protocol.ConversationApproval, []protocol.Event, bool, error) {
	if value.State != protocol.ConversationApprovalStatePending || value.Ssh != nil {
		return value, nil, false, nil
	}
	if binding == nil || !binding.AllowStandingApproval || binding.Owner != (protocol.PluginReference{}) || binding.Module == "" {
		return value, nil, false, nil
	}
	// A module's custom write tool names the grant operation and its one
	// project explicitly; it never carries an Operation of its own.
	custom := binding.Operation == nil && binding.StandingOperation != nil && binding.StandingProject != nil &&
		*binding.StandingProject != (protocol.ProjectID{})
	operation := binding.Operation
	if custom {
		operation = binding.StandingOperation
	}
	if operation == nil || *operation == "" {
		return value, nil, false, nil
	}
	user, err := CurrentUser(ctx, db)
	if err != nil || !user.Local || user.State != "active" {
		return value, nil, false, nil
	}
	original, err := OriginalTurnUser(ctx, db, value.Turn)
	if err != nil {
		return value, nil, false, err
	}
	resolved, err := ResolveUser(ctx, db, original.ID)
	if err != nil {
		return value, nil, false, err
	}
	if resolved.ID != user.ID {
		return value, nil, false, nil
	}
	capture, err := readTurnCapture(ctx, db, value.Turn)
	if err != nil {
		return value, nil, false, err
	}
	if capture.Config.Mode == protocol.WorkModePlan {
		return value, nil, false, nil
	}
	var targetProject *protocol.ProjectID
	if custom {
		targetProject = binding.StandingProject
	} else if targetProject, err = resolveStandingApprovalProject(ctx, db, value, binding); err != nil {
		return value, nil, false, err
	}
	// project_tasks.start always operates on a validated project; never match if
	// prepared state did not carry one.
	if *operation == protocol.ToolOperationStartProjectTask && targetProject == nil {
		return value, nil, false, nil
	}
	nowMs := now.UnixMilli()
	var grantIDText string
	if targetProject != nil {
		err = db.QueryRowContext(ctx, `SELECT id FROM standing_approvals
WHERE user=?1 AND module=?2 AND operation=?3
  AND (project=?4 OR project IS NULL)
  AND revoked_at_ms IS NULL
  AND (expires_at_ms IS NULL OR expires_at_ms>?5)
  AND (max_uses IS NULL OR uses<max_uses)
ORDER BY CASE WHEN project IS NULL THEN 1 ELSE 0 END, created_at_ms ASC, id ASC
LIMIT 1`, user.ID.String(), binding.Module, string(*operation), targetProject.String(), nowMs).Scan(&grantIDText)
	} else {
		err = db.QueryRowContext(ctx, `SELECT id FROM standing_approvals
WHERE user=?1 AND module=?2 AND operation=?3
  AND project IS NULL
  AND revoked_at_ms IS NULL
  AND (expires_at_ms IS NULL OR expires_at_ms>?4)
  AND (max_uses IS NULL OR uses<max_uses)
ORDER BY created_at_ms ASC, id ASC
LIMIT 1`, user.ID.String(), binding.Module, string(*operation), nowMs).Scan(&grantIDText)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return value, nil, false, nil
	}
	if err != nil {
		return value, nil, false, err
	}
	result, err := db.ExecContext(ctx, `UPDATE standing_approvals
SET uses=uses+1, revision=revision+1
WHERE id=?1 AND user=?2
  AND revoked_at_ms IS NULL
  AND (expires_at_ms IS NULL OR expires_at_ms>?3)
  AND (max_uses IS NULL OR uses<max_uses)`, grantIDText, user.ID.String(), nowMs)
	if err != nil {
		return value, nil, false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return value, nil, false, err
	}
	if affected != 1 {
		return value, nil, false, nil
	}
	grantID, err := protocol.ParseStandingApprovalID(grantIDText)
	if err != nil {
		return value, nil, false, err
	}
	value.State = protocol.ConversationApprovalStateApproved
	value.Source = protocol.ConversationApprovalSourceStandingGrant
	value.StandingGrant = &grantID
	value.CanRemember = false
	value.Prefix = nil
	value.Choice = nil
	if err := putApproval(ctx, db, value); err != nil {
		return value, nil, false, err
	}
	rev, err := ReadStandingApprovalsRevision(ctx, db)
	if err != nil {
		return value, nil, false, err
	}
	return value, []protocol.Event{{Kind: "standing_approvals_changed", Data: protocol.EventStandingApprovalsChangedPayload{Revision: rev}}}, true, nil
}

// ApprovalActivityEvents recomputes session activity events after an approval's
// state settles within the same transaction.
func ApprovalActivityEvents(ctx context.Context, db *sql.Conn, session protocol.SessionID) ([]protocol.Event, error) {
	return activityEvent(ctx, db, session)
}
