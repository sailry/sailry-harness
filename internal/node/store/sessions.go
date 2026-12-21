package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const sessionTitleKey = "sailry.session_title"

func ReadSession(ctx context.Context, db *sql.Conn, id protocol.SessionID) (protocol.Session, error) {
	value, err := readSessionDefinition(ctx, db, id)
	if err == nil {
		value.Activity, err = readActivity(ctx, db, id)
	}
	return value, err
}

// Internal consumers of configuration and roster need not rank activity
// across the session's history. Public session reads still include it.
func readSessionDefinition(ctx context.Context, db *sql.Conn, id protocol.SessionID) (protocol.Session, error) {
	value := protocol.DefaultSession()
	value.ID = id
	var project sql.NullString
	var worktree string
	var config, roles, profile []byte
	err := db.QueryRowContext(ctx, "SELECT s.rowid,s.project,s.worktree,s.revision,s.state='archived',r.config,r.roles,r.profile FROM sessions s JOIN session_revisions r ON r.session=s.id AND r.revision=s.revision WHERE s.id=?1 AND s.state!='removed'", id.String()).Scan(&value.CreationOrder, &project, &worktree, &value.Revision, &value.Archived, &config, &roles, &profile)
	if errors.Is(err, sql.ErrNoRows) {
		return value, fault(protocol.ErrorCodeNotFound, "session does not exist on this Node")
	}
	if err != nil {
		return value, err
	}
	if project.Valid {
		parsed, err := protocol.ParseProjectID(project.String)
		if err != nil {
			return value, err
		}
		value.Project = &parsed
	}
	value.Worktree, err = protocol.ParseWorktreeID(worktree)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(config, &value.Config); err != nil {
		return value, err
	}
	if err := json.Unmarshal(roles, &value.Roles); err != nil {
		return value, err
	}
	if len(profile) != 0 {
		if err := json.Unmarshal(profile, &value.Profile); err != nil {
			return value, err
		}
	}
	association := protocol.ConversationAssociation{}
	var members, channel []byte
	err = db.QueryRowContext(ctx, "SELECT namespace,kind,identity,directory,group_members,channel FROM session_associations WHERE session=?1", id.String()).Scan(&association.Namespace, &association.Kind, &association.ID, &association.Directory, &members, &channel)
	if err == nil {
		if err = decodeSessionAssociationBlobs(&association, members, channel); err != nil {
			return value, err
		}
		value.Association = &association
	} else if !errors.Is(err, sql.ErrNoRows) {
		return value, err
	}
	var source, through string
	err = db.QueryRowContext(ctx, "SELECT source,through_turn FROM session_forks WHERE session=?1", id.String()).Scan(&source, &through)
	if err == nil {
		origin, err := protocol.ParseSessionID(source)
		if err != nil {
			return value, err
		}
		turn, err := protocol.ParseTurnID(through)
		if err != nil {
			return value, err
		}
		value.Fork = &protocol.ConversationFork{Session: origin, Through: turn}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return value, err
	}
	delegation, err := readBody[protocol.Delegation](ctx, db, "SELECT d.body FROM agent_delegations d JOIN turns t ON t.id=d.turn WHERE t.session=?1 ORDER BY t.rowid LIMIT 1", id.String())
	if err != nil {
		return value, err
	}
	if delegation != nil {
		value.Delegation = &delegation
	}
	projectDiscussionSession(ctx, &value)
	return value, nil
}

// requireSession reports whether a session exists without loading it.
func requireSession(ctx context.Context, db *sql.Conn, id protocol.SessionID) error {
	var present bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sessions WHERE id=?1 AND state!='removed')", id.String()).Scan(&present)
	if err == nil && !present {
		err = fault(protocol.ErrorCodeNotFound, "session does not exist on this Node")
	}
	return err
}

func sessionOrder(ctx context.Context, db *sql.Conn) ([]protocol.SessionID, error) {
	rows, err := db.QueryContext(ctx, "SELECT id FROM sessions WHERE state!='removed' ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	values := []protocol.SessionID{}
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
		values = append(values, id)
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return nil, err
	}
	saved, err := readBody[protocol.Event](ctx, db, "SELECT body FROM events WHERE json_extract(body,'$.kind')='sessions_reordered' ORDER BY cursor DESC LIMIT 1")
	if err != nil {
		return nil, err
	}
	if saved != nil {
		order, ok := saved.Data.(*[]protocol.SessionID)
		if !ok {
			return nil, invalid("invalid saved session order")
		}
		positions := make(map[protocol.SessionID]int, len(*order))
		for index, id := range *order {
			positions[id] = index + 1
		}
		sort.SliceStable(values, func(i, j int) bool { return positions[values[i]] < positions[values[j]] })
	}
	return values, nil
}

func ReadSessions(ctx context.Context, db *sql.Conn) ([]protocol.Session, error) {
	ids, err := sessionOrder(ctx, db)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []protocol.Session{}, nil
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	idTexts := make([]string, len(ids))
	for i, id := range ids {
		idTexts[i] = id.String()
	}
	idsJSON, err := json.Marshal(idTexts)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id,s.rowid,s.project,s.worktree,s.revision,s.state='archived',r.config,r.roles,r.profile,(`+sessionAccessPredicate+`)
		FROM sessions s
		JOIN session_revisions r ON r.session=s.id AND r.revision=s.revision
		LEFT JOIN projects p ON p.id=s.project
		WHERE s.id IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND s.state!='removed'`, string(idsJSON), user.ID.String())
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(ids))
	allowedByID := make(map[string]bool, len(ids))
	sessionsByID := make(map[string]protocol.Session, len(ids))
	for rows.Next() {
		var idText, worktree string
		var project sql.NullString
		var config, roles, profile []byte
		var allowed bool
		value := protocol.DefaultSession()
		if err = rows.Scan(&idText, &value.CreationOrder, &project, &worktree, &value.Revision, &value.Archived, &config, &roles, &profile, &allowed); err != nil {
			_ = rows.Close()
			return nil, err
		}
		seen[idText] = true
		if !allowed {
			continue
		}
		parsedID, err := protocol.ParseSessionID(idText)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		value.ID = parsedID
		if project.Valid {
			parsedProject, err := protocol.ParseProjectID(project.String)
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			value.Project = &parsedProject
		}
		value.Worktree, err = protocol.ParseWorktreeID(worktree)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		if err := json.Unmarshal(config, &value.Config); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if err := json.Unmarshal(roles, &value.Roles); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if len(profile) != 0 {
			if err := json.Unmarshal(profile, &value.Profile); err != nil {
				_ = rows.Close()
				return nil, err
			}
		}
		allowedByID[idText] = true
		sessionsByID[idText] = value
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}

	allowedTexts := make([]string, 0, len(allowedByID))
	for _, idText := range idTexts {
		if allowedByID[idText] {
			allowedTexts = append(allowedTexts, idText)
		}
	}
	if len(allowedTexts) > 0 {
		allowedJSON, err := json.Marshal(allowedTexts)
		if err != nil {
			return nil, err
		}
		allowedArg := string(allowedJSON)
		if err := projectTaskOrigins(ctx, db, user.ID, allowedArg, func(id string, origin *protocol.ProjectTaskOrigin) {
			session := sessionsByID[id]
			session.ProjectTask = origin
			sessionsByID[id] = session
		}); err != nil {
			return nil, err
		}
		assocRows, err := db.QueryContext(ctx, "SELECT session,namespace,kind,identity,directory,group_members,channel FROM session_associations WHERE session IN (SELECT CAST(value AS TEXT) FROM json_each(?1))", allowedArg)
		if err != nil {
			return nil, err
		}
		for assocRows.Next() {
			var sessionText string
			assoc := protocol.ConversationAssociation{}
			var members, channel []byte
			if err = assocRows.Scan(&sessionText, &assoc.Namespace, &assoc.Kind, &assoc.ID, &assoc.Directory, &members, &channel); err != nil {
				_ = assocRows.Close()
				return nil, err
			}
			if err = decodeSessionAssociationBlobs(&assoc, members, channel); err != nil {
				_ = assocRows.Close()
				return nil, err
			}
			session := sessionsByID[sessionText]
			session.Association = &assoc
			sessionsByID[sessionText] = session
		}
		if err = errors.Join(assocRows.Err(), assocRows.Close()); err != nil {
			return nil, err
		}

		forkRows, err := db.QueryContext(ctx, "SELECT session,source,through_turn FROM session_forks WHERE session IN (SELECT CAST(value AS TEXT) FROM json_each(?1))", allowedArg)
		if err != nil {
			return nil, err
		}
		for forkRows.Next() {
			var sessionText, source, through string
			if err = forkRows.Scan(&sessionText, &source, &through); err != nil {
				_ = forkRows.Close()
				return nil, err
			}
			origin, err := protocol.ParseSessionID(source)
			if err != nil {
				_ = forkRows.Close()
				return nil, err
			}
			turn, err := protocol.ParseTurnID(through)
			if err != nil {
				_ = forkRows.Close()
				return nil, err
			}
			session := sessionsByID[sessionText]
			session.Fork = &protocol.ConversationFork{Session: origin, Through: turn}
			sessionsByID[sessionText] = session
		}
		if err = errors.Join(forkRows.Err(), forkRows.Close()); err != nil {
			return nil, err
		}

		delRows, err := db.QueryContext(ctx, `SELECT session,body FROM (
			SELECT t.session AS session,d.body AS body,ROW_NUMBER() OVER (PARTITION BY t.session ORDER BY t.rowid) AS rn
			FROM agent_delegations d JOIN turns t ON t.id=d.turn WHERE t.session IN (SELECT CAST(value AS TEXT) FROM json_each(?1))
		) WHERE rn=1`, allowedArg)
		if err != nil {
			return nil, err
		}
		for delRows.Next() {
			var sessionText string
			var body []byte
			if err = delRows.Scan(&sessionText, &body); err != nil {
				_ = delRows.Close()
				return nil, err
			}
			delegation := new(protocol.Delegation)
			if err = json.Unmarshal(body, delegation); err != nil {
				_ = delRows.Close()
				return nil, err
			}
			session := sessionsByID[sessionText]
			session.Delegation = &delegation
			sessionsByID[sessionText] = session
		}
		if err = errors.Join(delRows.Err(), delRows.Close()); err != nil {
			return nil, err
		}

		activities, err := readActivitiesBatch(ctx, db, allowedTexts, allowedArg)
		if err != nil {
			return nil, err
		}
		for _, idText := range allowedTexts {
			session := sessionsByID[idText]
			session.Activity = activities[idText]
			sessionsByID[idText] = session
		}
	}

	values := make([]protocol.Session, 0, len(ids))
	for i, id := range ids {
		idText := idTexts[i]
		if !seen[idText] {
			if err := CheckSessionAccess(ctx, db, id); err != nil {
				var denied *protocol.Fault
				if errors.As(err, &denied) && denied.Code == protocol.ErrorCodePermissionDenied {
					continue
				}
				return nil, err
			}
			value, err := ReadSession(ctx, db, id)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
			continue
		}
		if !allowedByID[idText] {
			continue
		}
		value := sessionsByID[idText]
		projectDiscussionSession(ctx, &value)
		values = append(values, value)
	}
	return values, nil
}

func insertSessionRevision(ctx context.Context, db *sql.Conn, value protocol.Session) error {
	var previous []byte
	err := db.QueryRowContext(ctx, "SELECT config FROM session_revisions WHERE session=?1 ORDER BY revision DESC LIMIT 1", value.ID.String()).Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	config, err := preserveConfig(previous, value.Config)
	if err != nil {
		return err
	}
	roles, err := encode(value.Roles)
	if err != nil {
		return err
	}
	var profile any
	if value.Profile != nil {
		profile, err = encode(value.Profile)
		if err != nil {
			return err
		}
	}
	_, err = db.ExecContext(ctx, "INSERT INTO session_revisions(session,revision,worktree,config,profile,roles) VALUES(?1,?2,?3,?4,?5,?6)", value.ID.String(), value.Revision, value.Worktree.String(), config, profile, roles)
	return err
}

func reviseSession(ctx context.Context, db *sql.Conn, value protocol.Session) (protocol.Output, []protocol.Event, error) {
	if value.Delegation != nil {
		return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "child conversation is read-only")
	}
	revision, err := nextRevision(value.Revision)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	value.Revision = revision
	if err := insertSessionRevision(ctx, db, value); err != nil {
		return protocol.Output{}, nil, err
	}
	_, err = db.ExecContext(ctx, "UPDATE sessions SET revision=?2,worktree=?3 WHERE id=?1", value.ID.String(), value.Revision, value.Worktree.String())
	return protocol.Output{Kind: "session", Data: value}, []protocol.Event{{Kind: "session_changed", Data: &value}}, err
}

func createSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, input protocol.CommandCreateSessionPayload, capturedRoles ...protocol.RoleSnapshot) (protocol.Output, []protocol.Event, error) {
	if len(capturedRoles) > 0 {
		return createProfiledSession(ctx, db, node, profile, input, nil, &capturedRoles[0])
	}
	return createProfiledSession(ctx, db, node, profile, input, nil, nil)
}

// createProfiledSession also records the provider a paired Node forwarded for
// this session. Its turns use that capture instead of a listed provider.
func createProfiledSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, input protocol.CommandCreateSessionPayload, forwarded *protocol.SessionProfile, capturedRoles *protocol.RoleSnapshot) (protocol.Output, []protocol.Event, error) {
	config := input.Config
	if config == nil {
		defaults, err := ReadDefaults(ctx, db)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		config = defaults.Config
	}
	if config == nil {
		return protocol.Output{}, nil, invalid("Node model defaults are not configured")
	}
	if forwarded != nil {
		if err := validateCapturedConfig(ctx, db, node, *forwarded, *config); err != nil {
			return protocol.Output{}, nil, err
		}
	} else if err := validateConfig(ctx, db, node, *config); err != nil {
		return protocol.Output{}, nil, err
	}
	if err := validateAssistant(ctx, db, input.Project, *config); err != nil {
		return protocol.Output{}, nil, err
	}
	return insertProfiledSession(ctx, db, node, profile, input, *config, forwarded, capturedRoles)
}

func insertProfiledSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, input protocol.CommandCreateSessionPayload, configuration protocol.SessionConfig, forwarded *protocol.SessionProfile, capturedRoles *protocol.RoleSnapshot) (protocol.Output, []protocol.Event, error) {
	config := &configuration
	if input.Project != nil && config.Resource != nil {
		return protocol.Output{}, nil, invalid("choose a project or a connection for the conversation")
	}
	value := protocol.DefaultSession()
	value.ID, value.Project, value.Config, value.Revision = protocol.NewSessionID(), input.Project, *config, 1
	value.Profile = forwarded
	var err error
	if capturedRoles != nil {
		value.Roles = *capturedRoles
	} else {
		value.Roles, err = CaptureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, nil, nil)
		if err != nil {
			return protocol.Output{}, nil, err
		}
	}
	if input.Project != nil {
		var selected string
		err := selectProjectWorktree(ctx, db, *input.Project, input.Worktree).Scan(&selected)
		if errors.Is(err, sql.ErrNoRows) {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotFound, "worktree does not belong to the selected project")
		}
		if err != nil {
			return protocol.Output{}, nil, err
		}
		value.Worktree, err = protocol.ParseWorktreeID(selected)
		if err != nil {
			return protocol.Output{}, nil, err
		}
	} else if config.Resource != nil {
		value.Worktree, err = connectionWorkspace(ctx, db, profile, *config.Resource)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if input.Worktree != nil && *input.Worktree != value.Worktree {
			return protocol.Output{}, nil, invalid("worktree does not belong to the connection")
		}
	} else if config.Assistant != nil {
		value.Worktree, err = assistantWorkspace(ctx, db, profile, *config.Assistant)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if input.Worktree != nil && *input.Worktree != value.Worktree {
			return protocol.Output{}, nil, invalid("worktree does not belong to the plugin assistant")
		}
	} else {
		if input.Worktree != nil {
			return protocol.Output{}, nil, invalid("an unassigned conversation creates its own workspace")
		}
		value.Worktree = protocol.NewWorktreeID()
		if _, err := db.ExecContext(ctx, "INSERT INTO worktrees(id,project,path,main) VALUES(?1,NULL,?2,0)", value.Worktree.String(), core.SessionWorkspace(profile, value.ID)); err != nil {
			return protocol.Output{}, nil, err
		}
	}
	value.CreationOrder, err = NextCounter(ctx, db, CounterSessions)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	var project any
	if input.Project != nil {
		project = input.Project.String()
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO sessions(rowid,id,project,worktree,revision,owner) VALUES(?1,?2,?3,?4,1,?5)", value.CreationOrder, value.ID.String(), project, value.Worktree.String(), user.ID.String()); err != nil {
		return protocol.Output{}, nil, err
	}
	if err := captureWorktreeUser(ctx, db, value.Worktree, user.ID); err != nil {
		return protocol.Output{}, nil, err
	}
	if err := insertSessionRevision(ctx, db, value); err != nil {
		return protocol.Output{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO session_media(session,body) VALUES(?1,?2)", value.ID.String(), []byte("{}")); err != nil {
		return protocol.Output{}, nil, err
	}
	return protocol.Output{Kind: "session", Data: value}, []protocol.Event{{Kind: "session_changed", Data: &value}}, nil
}

func selectProjectWorktree(ctx context.Context, db *sql.Conn, project protocol.ProjectID, worktree *protocol.WorktreeID) *sql.Row {
	query := "SELECT id FROM worktrees WHERE project=?1 AND id NOT IN (SELECT worktree FROM removed_worktrees)"
	if worktree != nil {
		return db.QueryRowContext(ctx, query+" AND id=?2", project.String(), worktree.String())
	}
	return db.QueryRowContext(ctx, query+" AND main=1", project.String())
}

func checkedSession(ctx context.Context, db *sql.Conn, id protocol.SessionID, expected uint64) (protocol.Session, error) {
	value, err := checkedSessionDefinition(ctx, db, id, expected)
	if err == nil {
		value.Activity, err = readActivity(ctx, db, id)
	}
	return value, err
}

func checkedSessionDefinition(ctx context.Context, db *sql.Conn, id protocol.SessionID, expected uint64) (protocol.Session, error) {
	value, err := readSessionDefinition(ctx, db, id)
	if err != nil {
		return value, err
	}
	if value.Delegation != nil {
		return value, fault(protocol.ErrorCodePermissionDenied, "child conversation is read-only")
	}
	return value, checkRevision(value.Revision, expected)
}

func renameSession(ctx context.Context, db *sql.Conn, input protocol.CommandRenameSessionPayload) (protocol.Output, []protocol.Event, error) {
	value, err := checkedSession(ctx, db, input.Session, input.ExpectedRevision)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || strings.ContainsFunc(title, unicode.IsControl) {
		return protocol.Output{}, nil, invalid("session title must be nonempty and contain no control characters")
	}
	body, err := encode(title)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES(?1,?2,?3) ON CONFLICT(owner,key) DO UPDATE SET body=excluded.body", value.ID.String(), sessionTitleKey, body); err != nil {
		return protocol.Output{}, nil, err
	}
	value.Activity.Title = shortTitle(title)
	return reviseSession(ctx, db, value)
}

func shortTitle(title string) string {
	text := []rune(strings.Join(strings.Fields(title), " "))
	filtered := text[:0]
	for _, r := range text {
		if !unicode.IsControl(r) {
			filtered = append(filtered, r)
		}
	}
	if len(filtered) <= 48 {
		return string(filtered)
	}
	return strings.TrimRightFunc(string(filtered[:47]), unicode.IsSpace) + "…"
}

func archiveSession(ctx context.Context, db *sql.Conn, input protocol.CommandSetSessionArchivedPayload) (protocol.Output, []protocol.Event, error) {
	value, err := checkedSession(ctx, db, input.Session, input.ExpectedRevision)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	state := "active"
	if !input.Archived && value.Association.IsDirectoryDiscussion() {
		if rule, err := directoryRule(ctx, value.Association); err == nil && rule.ReadOnlyHistory && value.Archived && value.Association.Channel == nil {
			return protocol.Output{}, nil, fault(protocol.ErrorCodePermissionDenied, "contact history is read-only")
		}
		if _, _, _, err := contactSelection(ctx, db, value.Association); err != nil {
			return protocol.Output{}, nil, err
		}
	}
	if input.Archived {
		var busy bool
		// Admission and this check share the writer transaction. Inspect every
		// unfinished turn, including held input and delegated/background work,
		// rather than only the activity summary's most recent visible outcome.
		err := db.QueryRowContext(ctx, `WITH RECURSIVE owned(id) AS (
			SELECT ?1 UNION
			SELECT child.session FROM owned
			JOIN turns parent ON parent.session=owned.id
			JOIN agent_delegations d ON d.parent_turn=parent.id
			JOIN turns child ON child.id=d.turn
		) SELECT EXISTS(
			SELECT 1 FROM owned JOIN turns t ON t.session=owned.id JOIN agent_runs a ON a.turn=t.id
			WHERE json_extract(a.body,'$.status') IN ('queued','running','stopping')
		) OR EXISTS(
			SELECT 1 FROM agent_background WHERE session IN (SELECT id FROM owned)
			AND (state='running' AND `+backgroundFollowUp+` AND json_extract(body,'$.task.suppressed')=0 OR (`+backgroundReady+`
			AND NOT EXISTS(SELECT 1 FROM agent_queues q WHERE q.session=agent_background.session AND q.paused=1)))
		)`, input.Session.String()).Scan(&busy)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if busy {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeBusy, "finish all session tasks before archiving it")
		}
		state = "archived"
	}
	if _, err := db.ExecContext(ctx, "UPDATE sessions SET state=?2 WHERE id=?1", input.Session.String(), state); err != nil {
		return protocol.Output{}, nil, err
	}
	value.Archived = input.Archived
	return reviseSession(ctx, db, value)
}

func setSessionRead(ctx context.Context, db *sql.Conn, input protocol.CommandSetSessionReadPayload) (protocol.Output, []protocol.Event, error) {
	value, err := ReadSession(ctx, db, input.Session)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	attention := value.Activity.Attention
	if attention.Unread != input.Read {
		return protocol.Output{Kind: "session", Data: value}, nil, nil
	}
	if err := checkRevision(attention.Revision, input.ExpectedRevision); err != nil {
		return protocol.Output{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO session_attention(session,revision,unread) VALUES(?1,1,?2) ON CONFLICT(session) DO UPDATE SET revision=revision+1,unread=excluded.unread", input.Session.String(), !input.Read); err != nil {
		return protocol.Output{}, nil, err
	}
	value.Activity.Attention = protocol.ActivityAttention{Revision: attention.Revision + 1, Unread: !input.Read}
	return protocol.Output{Kind: "session", Data: value}, []protocol.Event{{Kind: "conversation_changed", Data: protocol.EventConversationChangedPayload{Session: value.ID, Activity: &value.Activity}}}, nil
}

func removeSession(ctx context.Context, db *sql.Conn, id protocol.SessionID, expected uint64) (protocol.Output, []protocol.Event, error) {
	ids, err := sessionRemovalScope(ctx, db, protocol.Command{Kind: "remove_session", Data: &protocol.CommandRemoveSessionPayload{Session: id, ExpectedRevision: expected}})
	if err != nil {
		return protocol.Output{}, nil, err
	}
	return removeSessionTrees(ctx, db, ids, time.Now())
}

// sessionRemovalTree lists the selected root sessions and all their delegated
// descendants. A selected child must belong to one of the selected roots.
func sessionRemovalTree(ctx context.Context, db *sql.Conn, roots, selectedChildren []protocol.SessionID) ([]protocol.SessionID, error) {
	ids := make([]protocol.SessionID, 0, len(roots))
	seen := make(map[protocol.SessionID]bool, len(roots))
	for _, root := range roots {
		if seen[root] {
			continue
		}
		seen[root] = true
		ids = append(ids, root)
		for index := len(ids) - 1; index < len(ids); index++ {
			children, err := readTexts(ctx, db, "SELECT child.session FROM agent_delegations d JOIN turns child ON child.id=d.turn JOIN turns parent ON parent.id=d.parent_turn WHERE parent.session=?1", ids[index].String())
			if err != nil {
				return nil, err
			}
			for _, text := range children {
				child, err := protocol.ParseSessionID(text)
				if err != nil {
					return nil, err
				}
				if !seen[child] {
					seen[child] = true
					ids = append(ids, child)
				}
			}
		}
	}
	for _, id := range selectedChildren {
		if !seen[id] {
			return nil, fault(protocol.ErrorCodePermissionDenied, "child conversation is read-only")
		}
	}
	return ids, nil
}

// removeSessionTrees removes the sessions listed by sessionRemovalScope. A
// running or stopping turn makes the removal fail with ErrSessionRemovalActive;
// the Node stops those before it records the removal. Input that was never
// admitted is discarded here, in the removing transaction, so no scheduler can
// claim it afterwards.
func removeSessionTrees(ctx context.Context, db *sql.Conn, ids []protocol.SessionID, now time.Time) (protocol.Output, []protocol.Event, error) {
	if len(ids) == 0 {
		return protocol.Output{Kind: "sessions_removed", Data: ids}, []protocol.Event{}, nil
	}
	idTexts := make([]string, len(ids))
	for i, id := range ids {
		idTexts[i] = id.String()
	}
	idsJSON, err := json.Marshal(idTexts)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	private := []protocol.ProviderID{}
	seen := make(map[string]bool, len(ids))
	rows, err := db.QueryContext(ctx, `SELECT s.id,r.profile,r.roles,
		EXISTS(SELECT 1 FROM agent_delegations d JOIN turns t ON t.id=d.turn WHERE t.session=s.id)
		FROM sessions s JOIN session_revisions r ON r.session=s.id AND r.revision=s.revision
		WHERE s.id IN (SELECT CAST(value AS TEXT) FROM json_each(?1)) AND s.state!='removed'`, string(idsJSON))
	if err != nil {
		return protocol.Output{}, nil, err
	}
	for rows.Next() {
		var idText string
		var profileBytes, rolesBytes []byte
		var delegated bool
		if err = rows.Scan(&idText, &profileBytes, &rolesBytes, &delegated); err != nil {
			_ = rows.Close()
			return protocol.Output{}, nil, err
		}
		seen[idText] = true
		// Only a forwarded session owns providers; a child shares its parent's.
		if len(profileBytes) == 0 || delegated {
			continue
		}
		var session protocol.Session
		if err = json.Unmarshal(profileBytes, &session.Profile); err != nil {
			_ = rows.Close()
			return protocol.Output{}, nil, err
		}
		if err = json.Unmarshal(rolesBytes, &session.Roles); err != nil {
			_ = rows.Close()
			return protocol.Output{}, nil, err
		}
		if session.Profile != nil {
			private = append(private, session.Profile.Provider.ID)
			for _, provider := range session.Roles.Providers {
				private = append(private, provider.ID)
			}
		}
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return protocol.Output{}, nil, err
	}
	for _, id := range ids {
		if !seen[id.String()] {
			if _, err := ReadSession(ctx, db, id); err != nil {
				return protocol.Output{}, nil, err
			}
		}
	}
	active, err := activeRemovalRuns(ctx, db, ids)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if len(active) > 0 {
		return protocol.Output{}, nil, errors.Join(fault(protocol.ErrorCodeBusy, "stop the session before deleting it"), ErrSessionRemovalActive)
	}
	for _, id := range ids {
		if err := discardQueuedRuns(ctx, db, id, now); err != nil {
			return protocol.Output{}, nil, err
		}
		if err := dismissSessionBackground(ctx, db, id); err != nil {
			return protocol.Output{}, nil, err
		}
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET state='removed' WHERE id=?1", id.String()); err != nil {
			return protocol.Output{}, nil, err
		}
		ClearRefusedDelivery(id)
	}
	if err := removePrivateProviders(ctx, db, private); err != nil {
		return protocol.Output{}, nil, err
	}
	if err := pruneRemovedSessions(ctx, db); err != nil {
		return protocol.Output{}, nil, err
	}
	return protocol.Output{Kind: "sessions_removed", Data: ids}, []protocol.Event{{Kind: "sessions_removed", Data: ids}}, nil
}

func batchSessions(ctx context.Context, db *sql.Conn, expected []protocol.SessionRevision, removing bool) (protocol.Output, []protocol.Event, error) {
	if removing {
		ids, err := sessionRemovalScope(ctx, db, protocol.Command{Kind: "remove_sessions", Data: &protocol.CommandRemoveSessionsPayload{Expected: expected}})
		if err != nil {
			return protocol.Output{}, nil, err
		}
		return removeSessionTrees(ctx, db, ids, time.Now())
	}
	seen := map[protocol.SessionID]bool{}
	values := make([]protocol.Session, 0, len(expected))
	for _, entry := range expected {
		if seen[entry.Session] {
			return protocol.Output{}, nil, invalid("session batch contains duplicate sessions")
		}
		seen[entry.Session] = true
		value, err := checkedSession(ctx, db, entry.Session, entry.Revision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		values = append(values, value)
	}
	changes := []protocol.Event{}
	archived := []protocol.Session{}
	for _, value := range values {
		if value.Archived {
			archived = append(archived, value)
		} else {
			output, events, err := archiveSession(ctx, db, protocol.CommandSetSessionArchivedPayload{Session: value.ID, ExpectedRevision: value.Revision, Archived: true})
			if err != nil {
				return protocol.Output{}, nil, err
			}
			archived = append(archived, output.Data.(protocol.Session))
			changes = append(changes, events...)
		}
	}
	return protocol.Output{Kind: "sessions_archived", Data: archived}, changes, nil
}

func reorderSessions(ctx context.Context, db *sql.Conn, input protocol.CommandSetSessionOrderPayload) (protocol.Output, []protocol.Event, error) {
	order, err := sessionOrder(ctx, db)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	rows, err := db.QueryContext(ctx, "SELECT id FROM sessions WHERE project=?1 AND state!='removed'", input.Project.String())
	if err != nil {
		return protocol.Output{}, nil, err
	}
	members := map[protocol.SessionID]bool{}
	for rows.Next() {
		var text string
		if err = rows.Scan(&text); err != nil {
			break
		}
		var id protocol.SessionID
		if id, err = protocol.ParseSessionID(text); err != nil {
			break
		}
		members[id] = true
	}
	if err = errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return protocol.Output{}, nil, err
	}
	current := []protocol.SessionID{}
	for _, id := range order {
		if members[id] {
			current = append(current, id)
		}
	}
	if len(members) == 0 {
		return protocol.Output{}, nil, fault(protocol.ErrorCodeNotFound, "project has no sessions")
	}
	valid := len(input.Sessions) == len(members)
	seen := map[protocol.SessionID]bool{}
	for _, id := range input.Sessions {
		if !members[id] || seen[id] {
			valid = false
		}
		seen[id] = true
	}
	if !valid {
		return protocol.Output{}, nil, invalid("session order must contain each project session exactly once")
	}
	if !slices.Equal(current, input.Expected) {
		return protocol.Output{}, nil, fault(protocol.ErrorCodeRevisionConflict, "session order changed")
	}
	if slices.Equal(current, input.Sessions) {
		visible, err := accessibleSessionOrder(ctx, db, order)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		return protocol.Output{Kind: "session_order", Data: visible}, nil, nil
	}
	index := 0
	for position, id := range order {
		if members[id] {
			order[position] = input.Sessions[index]
			index++
		}
	}
	visible, err := accessibleSessionOrder(ctx, db, order)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	return protocol.Output{Kind: "session_order", Data: visible}, []protocol.Event{{Kind: "sessions_reordered", Data: order}}, nil
}
