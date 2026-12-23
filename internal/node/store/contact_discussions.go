package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// DefaultTeamContactID identifies the built-in default group directory contact
// whose members automatically track all configured roles.
const DefaultTeamContactID = "default"

func isDefaultTeamDirectory(a *protocol.ConversationAssociation) bool {
	return a != nil && a.IsDirectoryDiscussion() && a.Directory == DirectoryTeam && a.ID == DefaultTeamContactID
}

// Read the current authenticated user's contact. A deleted contact remains a
// readable transcript, but cannot admit turns or start a new assignment.
func contactSelection(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation) (protocol.ProjectTaskOwnerSelection, string, *protocol.RoleModel, error) {
	var target protocol.ProjectTaskOwnerSelection
	if !a.IsDirectoryDiscussion() || a.Members != nil || a.Channel != nil {
		return target, "", nil, invalid("invalid contact association")
	}
	if _, err := directoryRule(ctx, a); err != nil {
		return target, "", nil, err
	}
	if isDefaultTeamDirectory(a) {
		roles, err := ReadRoles(ctx, db)
		if err != nil {
			return target, "", nil, err
		}
		if len(roles) == 0 {
			return target, "", nil, fault(protocol.ErrorCodePermissionDenied, "no roles are configured")
		}
		var model *protocol.RoleModel
		for _, role := range roles {
			if isValidRoleModel(role.Model) {
				cp := *role.Model
				model = &cp
				break
			}
		}
		return target, "Default group", model, nil
	}
	roleID, err := protocol.ParseRoleID(a.ID)
	if err != nil || roleID == (protocol.RoleID{}) || roleID.String() != a.ID {
		return target, "", nil, invalid("invalid contact identity")
	}
	if a.Directory == DirectoryRole {
		role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", a.ID)
		if err != nil {
			return target, "", nil, err
		}
		if role != nil {
			target.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
			return target, role.Name, role.Model, nil
		}
	} else {
		team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", a.ID)
		if err != nil {
			return target, "", nil, err
		}
		if team != nil {
			target.Team = &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}
			displayName := team.Name
			if team.Lead != nil {
				leadRole, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", team.Lead.String())
				if err != nil {
					return target, "", nil, err
				}
				if leadRole == nil {
					return target, "", nil, fault(protocol.ErrorCodePermissionDenied, "the group coordinator was removed")
				}
				displayName = leadRole.Name
			}
			model, err := resolveTeamLeadModel(ctx, db, *team, nil)
			if err != nil {
				return target, "", nil, err
			}
			return target, displayName, model, nil
		}
	}
	return target, "", nil, fault(protocol.ErrorCodePermissionDenied, "this contact was removed; its conversation is read-only")
}

// Admission and provider preflight resolve the same recipient and model. When
// reuseExisting is true (module/channel wakes), a second start reuses the
// newest active conversation; interactive user starts create a fresh session.
func prepareContactStart(ctx context.Context, db *sql.Conn, draft *protocol.ConversationStart, reuseExisting bool) (protocol.SessionID, error) {
	var zero protocol.SessionID
	if draft.Project != nil || draft.Worktree != nil || draft.Config != nil && (draft.Config.Assistant != nil || draft.Config.Resource != nil) {
		return zero, invalid("a contact discussion must be private and project independent")
	}
	target, name, model, err := contactSelection(ctx, db, draft.Association)
	if err != nil {
		return zero, err
	}
	if draft.Role != nil && (target.Role == nil || draft.Role.ID != target.Role.ID) || draft.Team != nil && (target.Team == nil || draft.Team.ID != target.Team.ID) {
		return zero, invalid("the conversation participant must match its directory entry")
	}
	if len(draft.Models) > 0 {
		if target.Role == nil || len(draft.Models) > 1 {
			return zero, invalid("the conversation participant must match its directory entry")
		}
		override, ok := draft.Models[target.Role.ID]
		if !ok {
			return zero, invalid("the conversation participant must match its directory entry")
		}
		// Keep draft.Config as the inherited base when defaults exist so clearing
		// the override later restores inheritance; fall back to the override only
		// when no defaults or role model exist for preflight.
		if model == nil && draft.Config == nil {
			defaults, err := ReadDefaults(ctx, db)
			if err != nil {
				return zero, err
			}
			if defaults.Config == nil {
				model = &override
			}
		}
	}
	if reuseExisting {
		rule, err := directoryRule(ctx, draft.Association)
		if err != nil {
			return zero, err
		}
		if rule.MultiSession {
			// Repeat the lookup inside the writer transaction so concurrent first
			// deliveries cannot create multiple default discussions.
			a := draft.Association
			returnID, lookupErr := DefaultDirectorySession(ctx, db, a.Namespace, a.Kind, a.ID)
			if lookupErr != nil || returnID != zero {
				return returnID, lookupErr
			}
		} else {
			existing, err := activeContact(ctx, db, draft.Association)
			if err != nil || existing != zero {
				return existing, err
			}
		}
	}
	draft.Execution, draft.Role, draft.Team = protocol.ConversationExecutionTeam, target.Role, target.Team
	if draft.Title == "" {
		if target.Team != nil {
			team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", draft.Association.ID)
			if err != nil {
				return zero, err
			}
			if team != nil && team.Name != "" {
				draft.Title = team.Name
			} else {
				draft.Title = name
			}
		} else {
			draft.Title = name
		}
	}
	if draft.Model != nil {
		model = draft.Model
	} else if draft.UseExplicitConfig {
		return zero, nil
	}
	if model != nil {
		base := protocol.DefaultSessionConfig()
		base.Mode, base.Permission = protocol.WorkModeCode, protocol.PermissionAsk
		if FullConversationDiscussion(ctx, draft.Association) {
			base.Permission = protocol.PermissionSmart
		}
		if draft.Config != nil {
			base = *draft.Config
		}
		cfg, err := startModelConfig(ctx, db, base, *model)
		if err != nil {
			return zero, err
		}
		draft.Config, draft.UseExplicitConfig, draft.Model = &cfg, true, nil
	}
	return zero, nil
}

func activeContact(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation) (protocol.SessionID, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.SessionID{}, err
	}
	var id string
	err = db.QueryRowContext(ctx, `SELECT s.id FROM session_associations a JOIN sessions s ON s.id=a.session WHERE a.namespace=?1 AND a.kind=?2 AND a.identity=?3 AND s.owner=?4 AND s.project IS NULL AND a.channel IS NULL AND s.state='active' ORDER BY s.rowid DESC LIMIT 1`, a.Namespace, a.Kind, a.ID, user.ID.String()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.SessionID{}, nil
	}
	if err != nil {
		return protocol.SessionID{}, err
	}
	return protocol.ParseSessionID(id)
}

// Check the destination in the write transaction. A resolver may have read
// the old conversation just before a switch, or found multiple active rows.
func currentDirectoryDestination(ctx context.Context, db *sql.Conn, session protocol.Session) (bool, error) {
	if session.Archived {
		return false, nil
	}
	current, err := activeContact(ctx, db, session.Association)
	return current == session.ID, err
}

// resumeContactOnSend runs only in the user message writer transaction.
// A refused turn rolls back both sides of the switch. Keep the same session
// ID, worktree and history, and capture the turn against the new revision.
func resumeContactOnSend(ctx context.Context, db *sql.Conn, session *protocol.Session) ([]protocol.Event, error) {
	a := session.Association
	if a.Directory != DirectoryRole || a.Channel != nil || a.Members != nil || session.Project != nil || session.Delegation != nil {
		return nil, nil
	}
	rule, err := directoryRule(ctx, a)
	if err != nil || !rule.ResumeHistoryOnSend || !rule.ReadOnlyHistory || rule.MultiSession {
		return nil, err
	}
	if err := CheckSessionAccess(ctx, db, session.ID); err != nil {
		return nil, err
	}
	// Older nodes may have left more than one active session. Retire the
	// other rows even when the chosen session is already marked active.
	events, err := archivePreviousDirectorySessions(ctx, db, a, session.ID)
	if err != nil || !session.Archived {
		return events, err
	}
	session.Activity, err = readActivity(ctx, db, session.ID)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, "UPDATE sessions SET state='active' WHERE id=?1", session.ID.String()); err != nil {
		return nil, err
	}
	session.Archived = false
	projectDiscussionSession(ctx, session)
	out, changed, err := reviseSession(ctx, db, *session)
	if err != nil {
		return nil, err
	}
	*session = out.Data.(protocol.Session)
	return append(events, changed...), nil
}

// archivePreviousDirectorySessions enforces single-session directories.
// Independent project task execution sessions are unaffected.
func archivePreviousDirectorySessions(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation, keep protocol.SessionID) ([]protocol.Event, error) {
	if a == nil || !a.IsDirectoryDiscussion() || keep == (protocol.SessionID{}) {
		return nil, nil
	}
	rule, err := directoryRule(ctx, a)
	if err != nil || rule.MultiSession {
		return nil, err
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id FROM session_associations a
		JOIN sessions s ON s.id=a.session
		WHERE a.namespace=?1 AND a.kind=?2 AND a.identity=?3 AND s.owner=?4 AND s.project IS NULL AND a.channel IS NULL AND s.state='active' AND s.id!=?5
		ORDER BY s.rowid ASC`, a.Namespace, a.Kind, a.ID, user.ID.String(), keep.String())
	if err != nil {
		return nil, err
	}
	var ids []protocol.SessionID
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		sid, err := protocol.ParseSessionID(raw)
		if err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, sid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var events []protocol.Event
	for _, sid := range ids {
		prev, err := ReadSession(ctx, db, sid)
		if err != nil {
			return nil, err
		}
		if rule.ReadOnlyHistory {
			// Use the normal archive checks in the same writer transaction.
			// A pending turn, approval or background task must stay reachable.
			_, ev, err := archiveSession(ctx, db, protocol.CommandSetSessionArchivedPayload{
				Session: sid, ExpectedRevision: prev.Revision, Archived: true,
			})
			if err != nil {
				return nil, err
			}
			events = append(events, ev...)
			continue
		}
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET state='archived' WHERE id=?1", sid.String()); err != nil {
			return nil, err
		}
		prev.Archived = true
		_, ev, err := reviseSession(ctx, db, prev)
		if err != nil {
			return nil, err
		}
		events = append(events, ev...)
	}
	return events, nil
}

// A directory group plans one reply per distinct addressed member in mention
// order. The original input is retained in the request ledger for all replies.
func contactReplyInputs(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation, input protocol.ConversationInput) ([]protocol.ConversationInput, int, error) {
	return contactReplyInputsWithMode(ctx, db, a, input, false)
}

func contactReplyInputsWithMode(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation, input protocol.ConversationInput, allowSequentialWithLead bool) ([]protocol.ConversationInput, int, error) {
	if !a.IsDirectoryDiscussion() {
		return []protocol.ConversationInput{input}, 0, nil
	}
	var members []protocol.RoleID
	var lead protocol.RoleID
	if a.Directory == DirectoryTeam {
		if a.ID == DefaultTeamContactID {
			roles, err := ReadRoles(ctx, db)
			if err != nil {
				return nil, 0, err
			}
			members = make([]protocol.RoleID, 0, len(roles))
			for _, role := range roles {
				members = append(members, role.ID)
			}
		} else {
			team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", a.ID)
			if err != nil {
				return nil, 0, err
			}
			if team != nil && team.Lead != nil {
				members, lead = team.Members, *team.Lead
			}
		}
	}
	var addressed []protocol.ConversationReference
	var contextRefs []protocol.ConversationReference
	ownerIndex := 0
	seen := map[protocol.RoleID]bool{}
	for _, ref := range input.References {
		switch ref.Target.Kind {
		case "agent":
			role, ok := protocol.DataAs[protocol.RoleReference](ref.Target.Data)
			if ok && slices.Contains(members, role.ID) && !seen[role.ID] {
				if role.ID == lead {
					ownerIndex = len(addressed)
				}
				addressed = append(addressed, ref)
				seen[role.ID] = true
			}
		case "team":
		default:
			contextRefs = append(contextRefs, ref)
		}
	}
	input.References = contextRefs
	if len(addressed) == 0 {
		return []protocol.ConversationInput{input}, 0, nil
	}
	// When a coordinator-led group message addresses 2+ non-lead members
	// (e.g. "@Reviewer @Security review @repo" or "@Lead @Reviewer @Security ..."),
	// route a single orchestration turn directly to the coordinator so it can
	// interpret intent, dispatch parallel tasks, or request opinions—while the
	// stored message retains all original @member references for context.
	// Module-queued multi-turn discussions (allowSequentialWithLead) preserve
	// explicit [member..., lead] sequential reply sequences.
	nonLeadCount := len(addressed)
	if seen[lead] {
		nonLeadCount--
	}
	if lead != (protocol.RoleID{}) && nonLeadCount >= 2 && (!allowSequentialWithLead || !seen[lead]) {
		return []protocol.ConversationInput{input}, 0, nil
	}
	inputs := make([]protocol.ConversationInput, len(addressed))
	for i, ref := range addressed {
		inputs[i] = input
		inputs[i].References = append(slices.Clip(contextRefs), ref)
	}
	return inputs, ownerIndex, nil
}

// The initial turn determines the login preflight and the new session's
// starting model. Each follower's own model is checked during admission.
func contactMessage(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation, input protocol.ConversationInput) (protocol.ConversationInput, error) {
	inputs, _, err := contactReplyInputs(ctx, db, a, input)
	if err != nil {
		return input, err
	}
	return inputs[0], nil
}

// DiscussionTaskOwner applies the declaring product's policy to the same
// live personal directory entry at preparation and approval validation.
func DiscussionTaskOwner(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation, selection protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
	return DiscussionTurnTaskOwner(ctx, db, a, nil, selection)
}

// DiscussionTurnTaskOwner applies the declaring product's policy with an
// optional turn speaker when preparing a tool call in a coordinator-led group.
func DiscussionTurnTaskOwner(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation, speaker *protocol.RoleReference, selection protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
	if !a.IsDirectoryDiscussion() {
		return selection, nil
	}
	target, _, _, err := contactSelection(ctx, db, a)
	if err != nil {
		return target, err
	}
	rule, err := directoryRule(ctx, a)
	if err != nil {
		return target, err
	}
	if a.Directory == DirectoryTeam && rule.ResolveGroupTaskOwner != nil {
		team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", a.ID)
		if err != nil {
			return target, err
		}
		if team != nil && team.Lead != nil && target.Team != nil {
			members := make([]protocol.RoleReference, 0, len(team.Members))
			hasLead := false
			for _, id := range team.Members {
				role, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", id.String())
				if err != nil {
					return target, err
				}
				if role == nil {
					continue
				}
				if role.ID == *team.Lead {
					hasLead = true
				}
				members = append(members, protocol.RoleReference{ID: role.ID, Revision: role.Revision})
			}
			if !hasLead {
				return target, fault(protocol.ErrorCodePermissionDenied, "the group coordinator was removed")
			}
			return rule.ResolveGroupTaskOwner(GroupTaskAssignment{
				Team:      *target.Team,
				Lead:      *team.Lead,
				Members:   members,
				Speaker:   speaker,
				Requested: selection,
			})
		}
	}
	if rule.ResolveTaskOwner == nil {
		return target, fault(protocol.ErrorCodePermissionDenied, "this discussion has no task assignment policy")
	}
	return rule.ResolveTaskOwner(target, selection)
}

func turnSpeakerReference(roles protocol.RoleSnapshot) *protocol.RoleReference {
	if roles.SelectedRole == (protocol.RoleID{}) {
		return nil
	}
	for _, profile := range roles.Profiles {
		if profile.ID == roles.SelectedRole {
			return &protocol.RoleReference{ID: profile.ID, Revision: profile.Revision}
		}
	}
	return &protocol.RoleReference{ID: roles.SelectedRole}
}

func contactApprovalOwner(ctx context.Context, db *sql.Conn, session protocol.SessionID, turn protocol.TurnID, selection protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
	s, err := ReadSession(ctx, db, session)
	if err != nil {
		return selection, err
	}
	if s.Archived && s.Association.IsDirectoryDiscussion() {
		return selection, fault(protocol.ErrorCodePermissionDenied, "this conversation is read-only history")
	}
	var speaker *protocol.RoleReference
	if turn != (protocol.TurnID{}) {
		captured, err := readTurnCapture(ctx, db, turn)
		if err != nil {
			return selection, err
		}
		speaker = turnSpeakerReference(captured.Roles)
	}
	return DiscussionTurnTaskOwner(ctx, db, s.Association, speaker, selection)
}

func archiveDeletedContacts(ctx context.Context, db *sql.Conn, directory, identity string, now time.Time) ([]protocol.Event, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	ids, err := readBodies[protocol.SessionID](ctx, db, `SELECT json_quote(s.id) FROM sessions s JOIN session_associations a ON a.session=s.id
		WHERE s.owner=?1 AND s.project IS NULL AND a.directory=?2 AND a.identity=?3
		AND (s.state='active' OR EXISTS(
			SELECT 1 FROM turns t JOIN agent_runs ar ON ar.turn=t.id
			WHERE t.session=s.id AND json_extract(ar.body,'$.status') IN ('queued','running','stopping')
		))`, user.ID.String(), directory, identity)
	if err != nil {
		return nil, err
	}
	var events []protocol.Event
	for _, id := range ids {
		session, err := ReadSession(ctx, db, id)
		if err != nil {
			return nil, err
		}
		if !session.Association.IsDirectoryDiscussion() {
			continue
		}
		// Only this discussion loses its speaker. Project work already handed
		// off runs in independent sessions with its captured executor.
		runs, err := readBodies[protocol.ConversationRun](ctx, db, `SELECT a.body FROM agent_runs a JOIN turns t ON t.id=a.turn WHERE t.session=?1 AND json_extract(a.body,'$.status') IN ('queued','running','stopping') ORDER BY t.rowid`, id.String())
		if err != nil {
			return nil, err
		}
		for _, run := range runs {
			run, err = interruptAgentTurn(ctx, db, run.Turn, now)
			if err != nil {
				return nil, err
			}
			if err = closeInteractions(ctx, db, run.Turn, "cancelled"); err != nil {
				return nil, err
			}
		}
		if len(runs) == 0 && session.Archived {
			continue
		}
		if session.Activity, err = readActivity(ctx, db, id); err != nil {
			return nil, err
		}
		if !session.Archived {
			if _, err = db.ExecContext(ctx, "UPDATE sessions SET state='archived' WHERE id=?1", id.String()); err != nil {
				return nil, err
			}
			session.Archived = true
		}
		_, changes, err := reviseSession(ctx, db, session)
		if err != nil {
			return nil, err
		}
		events = append(events, changes...)
	}
	return events, nil
}
