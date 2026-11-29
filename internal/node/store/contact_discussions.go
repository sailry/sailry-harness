package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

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
			if len(team.Members) == 0 {
				return target, team.Name, team.Model, nil
			}
			model := team.Model
			lead, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", team.EffectiveLead().String())
			if err != nil {
				return target, "", nil, err
			}
			if lead == nil {
				return target, "", nil, invalid("the squad lead is unavailable")
			}
			if lead.Model != nil {
				model = lead.Model
			}
			return target, team.Name, model, nil
		}
	}
	return target, "", nil, fault(protocol.ErrorCodePermissionDenied, "this contact was removed; its conversation is read-only")
}

// Admission and provider preflight resolve the same recipient and model. A
// second start submits its own message to the existing conversation.
func prepareContactStart(ctx context.Context, db *sql.Conn, draft *protocol.ConversationStart) (protocol.SessionID, error) {
	var zero protocol.SessionID
	if draft.Project != nil || draft.Worktree != nil || draft.Config != nil && (draft.Config.Assistant != nil || draft.Config.Resource != nil) {
		return zero, invalid("a contact discussion must be private and project independent")
	}
	target, name, model, err := contactSelection(ctx, db, draft.Association)
	if err != nil {
		return zero, err
	}
	if draft.Role != nil && (target.Role == nil || draft.Role.ID != target.Role.ID) || draft.Team != nil && (target.Team == nil || draft.Team.ID != target.Team.ID) || len(draft.Models) != 0 {
		return zero, invalid("the conversation participant must match its directory entry")
	}
	existing, err := activeContact(ctx, db, draft.Association)
	if err != nil || existing != zero {
		return existing, err
	}
	draft.Execution, draft.Role, draft.Team = protocol.ConversationExecutionTeam, target.Role, target.Team
	if draft.Title == "" {
		draft.Title = name
	}
	if draft.Model != nil {
		model = draft.Model
	} else if draft.UseExplicitConfig {
		return zero, nil
	}
	if model != nil {
		base := protocol.DefaultSessionConfig()
		base.Mode, base.Permission = protocol.WorkModeCode, protocol.PermissionAsk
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
	err = db.QueryRowContext(ctx, `SELECT s.id FROM session_associations a JOIN sessions s ON s.id=a.session WHERE a.namespace=?1 AND a.kind=?2 AND a.identity=?3 AND s.owner=?4 AND s.project IS NULL AND s.state='active' ORDER BY s.rowid DESC LIMIT 1`, a.Namespace, a.Kind, a.ID, user.ID.String()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.SessionID{}, nil
	}
	if err != nil {
		return protocol.SessionID{}, err
	}
	return protocol.ParseSessionID(id)
}

// Contact mentions remain in the user's message text. They never switch its
// speaker or its dispatch authority; structured project references still bind.
func contactMessage(a *protocol.ConversationAssociation, input protocol.ConversationInput) protocol.ConversationInput {
	if a.IsDirectoryDiscussion() {
		input.References = slices.DeleteFunc(slices.Clone(input.References), func(r protocol.ConversationReference) bool {
			return r.Target.Kind == "agent" || r.Target.Kind == "team"
		})
	}
	return input
}

// DiscussionTaskOwner applies the declaring product's policy to the same
// live personal directory entry at preparation and approval validation.
func DiscussionTaskOwner(ctx context.Context, db *sql.Conn, a *protocol.ConversationAssociation, selection protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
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
	if rule.ResolveTaskOwner == nil {
		return target, fault(protocol.ErrorCodePermissionDenied, "this discussion has no task assignment policy")
	}
	return rule.ResolveTaskOwner(target, selection)
}

func contactApprovalOwner(ctx context.Context, db *sql.Conn, session protocol.SessionID, selection protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
	s, err := ReadSession(ctx, db, session)
	if err != nil {
		return selection, err
	}
	if s.Archived && s.Association.IsDirectoryDiscussion() {
		return selection, fault(protocol.ErrorCodePermissionDenied, "this conversation is read-only history")
	}
	return DiscussionTaskOwner(ctx, db, s.Association, selection)
}

func archiveDeletedContacts(ctx context.Context, db *sql.Conn, directory, identity string, now time.Time) ([]protocol.Event, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	ids, err := readBodies[protocol.SessionID](ctx, db, `SELECT json_quote(s.id) FROM sessions s JOIN session_associations a ON a.session=s.id WHERE s.owner=?1 AND s.project IS NULL AND s.state='active' AND a.directory=?2 AND a.identity=?3`, user.ID.String(), directory, identity)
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
			// Queued turns have no engine to publish their final outcome.
			// Running turns settle normally once their stop has completed.
			if run.Status == protocol.ConversationStatusCancelled {
				changes, err := settleStoppedTeamFlow(ctx, db, run, now)
				if err != nil {
					return nil, err
				}
				events = append(events, changes...)
			}
		}
		if session.Activity, err = readActivity(ctx, db, id); err != nil {
			return nil, err
		}
		if _, err = db.ExecContext(ctx, "UPDATE sessions SET state='archived' WHERE id=?1", id.String()); err != nil {
			return nil, err
		}
		session.Archived = true
		_, changes, err := reviseSession(ctx, db, session)
		if err != nil {
			return nil, err
		}
		events = append(events, changes...)
	}
	return events, nil
}
