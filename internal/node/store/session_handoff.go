package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// SessionContextStats summarizes a session's current context footprint and
// lifecycle state for Bot handoff decisions.
type SessionContextStats struct {
	ContextTokens uint64
	ContextLimit  uint32
	Compacted     bool
	Running       bool
	Archived      bool
}

// SessionBotSwitch describes an in-place Bot (role) switch on an idle session,
// with optional mode override and idle worktree switch.
type SessionBotSwitch struct {
	Session  protocol.SessionID
	Role     protocol.RoleReference
	Mode     protocol.WorkMode
	Worktree protocol.WorktreeID
}

func sessionHasActiveRun(session protocol.Session) bool {
	run := session.Activity.Run
	if run == nil {
		return false
	}
	switch run.Status {
	case protocol.ConversationStatusQueued, protocol.ConversationStatusRunning, protocol.ConversationStatusStopping:
		return true
	default:
		return false
	}
}

// ReadSessionContextStats returns the latest context token usage, compaction
// status, and active-run status for a session.
func ReadSessionContextStats(ctx context.Context, db *sql.Conn, sessionID protocol.SessionID) (SessionContextStats, error) {
	session, err := ReadSession(ctx, db, sessionID)
	if err != nil {
		return SessionContextStats{}, err
	}
	out := SessionContextStats{
		Running:  sessionHasActiveRun(session),
		Archived: session.Archived,
	}
	if out.Running || out.Archived {
		return out, nil
	}
	var stats protocol.ConversationStatistics
	if err := agentStatisticsContext(ctx, db, sessionID, &stats); err != nil {
		return SessionContextStats{}, err
	}
	if stats.ContextEstimate != nil {
		out.ContextTokens = *stats.ContextEstimate
	} else if stats.ContextTokens != nil {
		out.ContextTokens = *stats.ContextTokens
	}
	if stats.ContextLimit != nil {
		out.ContextLimit = *stats.ContextLimit
	}
	var compacted int
	err = db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM conversation_events h
		JOIN agent_events e ON e.sequence = h.sequence
		WHERE h.session = ?1 AND json_extract(e.body, '$.kind') = 'compaction'
	)`, sessionID.String()).Scan(&compacted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SessionContextStats{}, err
	}
	out.Compacted = compacted != 0
	return out, nil
}

// ReadRoleContextWindow resolves the effective context window (in tokens) for
// a role's configured model, falling back to the node's default model. Returns
// 0 when unknown.
func ReadRoleContextWindow(ctx context.Context, db *sql.Conn, roleRef protocol.RoleReference) (uint32, error) {
	return ReadRoleContextWindowInTeam(ctx, db, roleRef, nil)
}

// ReadRoleContextWindowInTeam resolves the effective context window (in tokens)
// for a role using the unified model inheritance chain (Team.MemberModels[role]
// > Role.Model > Team Lead model), falling back to the node's default model.
// Returns 0 when unknown.
func ReadRoleContextWindowInTeam(ctx context.Context, db *sql.Conn, roleRef protocol.RoleReference, teamID *protocol.TeamID) (uint32, error) {
	type modelTarget struct {
		provider protocol.ProviderID
		model    string
	}
	var candidates [2]modelTarget
	n := 0
	var team *protocol.TeamProfile
	if teamID != nil && *teamID != (protocol.TeamID{}) {
		var err error
		team, err = readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", teamID.String())
		if err != nil {
			return 0, err
		}
	}
	if resolved, err := resolveTeamMemberModel(ctx, db, team, roleRef.ID, nil); err != nil {
		return 0, err
	} else if isValidRoleModel(resolved) {
		candidates[n] = modelTarget{provider: resolved.Provider, model: resolved.Model}
		n++
	}
	if defaults, err := ReadDefaults(ctx, db); err != nil {
		return 0, err
	} else if defaults.Config != nil {
		candidates[n] = modelTarget{provider: defaults.Config.Provider, model: defaults.Config.Model}
		n++
	}
	for _, c := range candidates[:n] {
		if c.provider == (protocol.ProviderID{}) || c.model == "" {
			continue
		}
		if ctxLimit, err := readProviderModelContext(ctx, db, c.provider, c.model); err == nil && ctxLimit > 0 {
			return ctxLimit, nil
		}
	}
	return 0, nil
}

func readProviderModelContext(ctx context.Context, db *sql.Conn, providerID protocol.ProviderID, modelID string) (uint32, error) {
	provider, err := listedRoleProvider(ctx, db, providerID)
	if err != nil {
		return 0, err
	}
	for _, m := range provider.Models {
		if m.ID == modelID && m.Context > 0 {
			return m.Context, nil
		}
	}
	return 0, nil
}

// SwitchModuleSessionBot switches an idle session's active Bot role in-place,
// upgrading mode from plan to a writable mode when moving to a writable role,
// and optionally switching the session's worktree within the same project.
func SwitchModuleSessionBot(ctx context.Context, db *sql.Conn, node protocol.NodeID, moduleID string, req SessionBotSwitch) (protocol.Session, []protocol.Event, error) {
	if moduleID == "" {
		return protocol.Session{}, nil, fault(protocol.ErrorCodePermissionDenied, "module identity is required")
	}
	if caller, ok := UserFromContext(ctx); ok && !caller.Local {
		return protocol.Session{}, nil, fault(protocol.ErrorCodePermissionDenied, "operation is restricted to the local user")
	}
	local, err := LocalUser(ctx, db)
	if err != nil {
		return protocol.Session{}, nil, err
	}
	ctx = WithCapturedUser(WithUser(ctx, local), local.ID)

	session, err := ReadSession(ctx, db, req.Session)
	if err != nil {
		return protocol.Session{}, nil, err
	}
	if session.Archived {
		return protocol.Session{}, nil, fault(protocol.ErrorCodeInvalidRequest, "cannot switch Bot on an archived session")
	}
	if session.Delegation != nil {
		return protocol.Session{}, nil, fault(protocol.ErrorCodePermissionDenied, "child conversation is read-only")
	}
	if session.Association.IsDirectoryDiscussion() {
		return protocol.Session{}, nil, fault(protocol.ErrorCodePermissionDenied, "the contact determines its own conversation roster")
	}
	if session.Association != nil && session.Association.Kind == protocol.NamedGroupChatAssociationKind {
		return protocol.Session{}, nil, fault(protocol.ErrorCodePermissionDenied, "named group chats select recipients per turn")
	}
	if sessionHasActiveRun(session) {
		return protocol.Session{}, nil, fault(protocol.ErrorCodeBusy, "session has an active turn; wait or stop it before switching Bot")
	}

	roleReadOnly := false
	if req.Role.ID != (protocol.RoleID{}) {
		initial := protocol.DefaultRoleSnapshot()
		roles, err := SelectSessionRoles(ctx, db, node, initial, []protocol.RoleReference{req.Role})
		if err != nil {
			return protocol.Session{}, nil, err
		}
		if len(roles.Profiles) != 1 {
			return protocol.Session{}, nil, invalid("target role selection must resolve to one role")
		}
		roles.SelectedRole = req.Role.ID
		session.Roles = roles

		profile := roles.Profiles[0]
		roleReadOnly = profile.ReadOnly
		config, _, err := groupRoleConfig(session.Config, session.Roles, profile)
		if err != nil {
			return protocol.Session{}, nil, err
		}
		if session.Project != nil {
			if work, werr := readProjectTaskWorkForSession(ctx, db, local.ID, session.ID); werr == nil && work != nil && work.SourceGroup != nil {
				if team, terr := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", work.SourceGroup.String()); terr == nil && team != nil {
					if resolved, rerr := resolveTeamMemberModel(ctx, db, team, profile.ID, roles.Profiles); rerr == nil && isValidRoleModel(resolved) {
						provider, perr := listedRoleProvider(ctx, db, resolved.Provider)
						if perr != nil {
							return protocol.Session{}, nil, perr
						}
						config, err = roleModelConfig(config, provider, *resolved)
						if err != nil {
							return protocol.Session{}, nil, err
						}
						if profile.ReadOnly {
							config.Mode = protocol.WorkModePlan
						}
					}
				}
			}
		}
		session.Config = config
	} else {
		for _, p := range session.Roles.Profiles {
			if p.ID == session.Roles.SelectedRole {
				roleReadOnly = p.ReadOnly
				break
			}
		}
	}
	if !roleReadOnly {
		if req.Mode != "" {
			if req.Mode == protocol.WorkModePlan {
				session.Config.Mode = protocol.WorkModePlan
				session.Config.Options = nil
			} else {
				resolvedMode, resolvedOpts, merr := resolveProjectTaskMode(ctx, db, string(req.Mode))
				if merr != nil {
					return protocol.Session{}, nil, merr
				}
				session.Config.Mode = resolvedMode
				session.Config.Options = resolvedOpts
			}
		} else if req.Role.ID != (protocol.RoleID{}) && session.Config.Mode == protocol.WorkModePlan {
			session.Config.Mode = protocol.WorkModeCode
		}
	}

	if req.Worktree != (protocol.WorktreeID{}) && req.Worktree != session.Worktree {
		if session.Project == nil {
			return protocol.Session{}, nil, invalid("cannot switch worktree on a session without a project")
		}
		var present int
		err := db.QueryRowContext(ctx,
			"SELECT EXISTS(SELECT 1 FROM worktrees w WHERE w.id=?1 AND w.project=?2 AND NOT EXISTS(SELECT 1 FROM removed_worktrees r WHERE r.worktree=w.id))",
			req.Worktree.String(), session.Project.String(),
		).Scan(&present)
		if err != nil {
			return protocol.Session{}, nil, err
		}
		if present == 0 {
			return protocol.Session{}, nil, invalid("target worktree does not exist in this session's project")
		}
		session.Worktree = req.Worktree
	}

	out, events, err := reviseSession(ctx, db, session)
	if err != nil {
		return protocol.Session{}, nil, err
	}
	revised, ok := out.Data.(protocol.Session)
	if !ok {
		return protocol.Session{}, nil, fault(protocol.ErrorCodeInternal, "unexpected session revision output")
	}
	if req.Role.ID != (protocol.RoleID{}) || req.Worktree != (protocol.WorktreeID{}) {
		var workID string
		var workBody []byte
		qerr := db.QueryRowContext(ctx, `SELECT id, body FROM project_task_work WHERE session=?1`, revised.ID.String()).Scan(&workID, &workBody)
		if qerr == nil {
			var work protocol.ProjectTaskWork
			if err := json.Unmarshal(workBody, &work); err != nil {
				return protocol.Session{}, nil, err
			}
			if req.Role.ID != (protocol.RoleID{}) {
				recordProjectTaskExecutor(&work, revised.Roles)
			}
			if req.Worktree != (protocol.WorktreeID{}) {
				work.Worktree = revised.Worktree
			}
			enc, err := encode(work)
			if err != nil {
				return protocol.Session{}, nil, err
			}
			if _, err := db.ExecContext(ctx, `UPDATE project_task_work SET body=?2 WHERE id=?1`, workID, enc); err != nil {
				return protocol.Session{}, nil, err
			}
		} else if !errors.Is(qerr, sql.ErrNoRows) {
			return protocol.Session{}, nil, qerr
		}
	}
	return revised, events, nil
}

// RebindProjectTaskWorkSession rebinds an existing project_task_work record
// from previousSession to nextSession when a native module continues a task in
// a fresh session, preserving SourceGroup and project task metadata.
func RebindProjectTaskWorkSession(ctx context.Context, db *sql.Conn, moduleID string, previousSession, nextSession protocol.SessionID, role *protocol.RoleReference, worktree protocol.WorktreeID) error {
	if moduleID == "" {
		return fault(protocol.ErrorCodePermissionDenied, "module identity is required")
	}
	if caller, ok := UserFromContext(ctx); ok && !caller.Local {
		return fault(protocol.ErrorCodePermissionDenied, "operation is restricted to the local user")
	}
	if previousSession == (protocol.SessionID{}) || nextSession == (protocol.SessionID{}) || previousSession == nextSession {
		return nil
	}
	local, err := LocalUser(ctx, db)
	if err != nil {
		return err
	}
	ctx = WithCapturedUser(WithUser(ctx, local), local.ID)
	target, err := ReadSession(ctx, db, nextSession)
	if err != nil {
		return err
	}
	if target.Archived || target.Project == nil || (worktree != (protocol.WorktreeID{}) && target.Worktree != worktree) ||
		(role != nil && target.Roles.SelectedRole != role.ID) {
		return fault(protocol.ErrorCodeRevisionConflict, "task handoff session changed")
	}
	// Module-supplied session creation keys cannot contain control characters.
	key := "\x1ftask-handoff:" + previousSession.String()
	now := time.Now()
	var workID string
	var workBody []byte
	qerr := db.QueryRowContext(ctx, `SELECT id, body FROM project_task_work WHERE owner=?1 AND session=?2`, local.ID.String(), previousSession.String()).Scan(&workID, &workBody)
	if errors.Is(qerr, sql.ErrNoRows) {
		// Only replay the exact handoff while its reply may still be pending.
		// A stale source alone does not prove that this destination was bound.
		var replay bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM module_session_idempotency i
			JOIN project_task_work w ON w.owner=i.user AND w.session=i.session
			WHERE i.user=?1 AND i.module=?2 AND i.key=?3 AND i.session=?4 AND i.expires_ms>?5)`,
			local.ID.String(), moduleID, key, nextSession.String(), now.UnixMilli()).Scan(&replay); err != nil {
			return err
		}
		if replay {
			return nil
		}
		return fault(protocol.ErrorCodeRevisionConflict, "task execution session changed")
	}
	if qerr != nil {
		return qerr
	}
	var work protocol.ProjectTaskWork
	if err := json.Unmarshal(workBody, &work); err != nil {
		return err
	}
	if *target.Project != work.Project {
		return invalid("task handoff session belongs to another project")
	}
	next := nextSession
	work.Session = &next
	work.State = protocol.ProjectTaskWorkInProgress
	if role != nil && role.ID != (protocol.RoleID{}) {
		ref := *role
		work.Role, work.Team, work.ModelExecutor = &ref, nil, false
	}
	if worktree != (protocol.WorktreeID{}) {
		work.Worktree = worktree
	}
	enc, err := encode(work)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE project_task_work SET session=?2, execution_stopped=0, body=?3 WHERE id=?1`, workID, nextSession.String(), enc); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO module_session_idempotency(user,module,key,session,expires_ms) VALUES(?1,?2,?3,?4,?5)
		ON CONFLICT(user,module,key) DO UPDATE SET session=excluded.session,expires_ms=excluded.expires_ms`,
		local.ID.String(), moduleID, key, nextSession.String(), now.Add(moduleIdempotencyTTL).UnixMilli())
	return err
}
