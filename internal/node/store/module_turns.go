package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"strings"
	"time"
	"unicode"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	// DefaultModuleDailyTurnLimit bounds how many agent turns one native module
	// may initiate per UTC day when no override is saved.
	DefaultModuleDailyTurnLimit = 48

	moduleTurnLimitSettingKind = "module_turn_limit"
	moduleIdempotencyTTL       = 7 * 24 * time.Hour
	moduleDailyTurnRetainDays  = 30
)

type moduleTurnLimitSetting struct {
	DailyLimit int `json:"daily_limit"`
}

// ReadModuleTurnLimit returns the per-module daily turn limit stored under the
// local user in user_personal_settings, falling back to DefaultModuleDailyTurnLimit.
func ReadModuleTurnLimit(ctx context.Context, db *sql.Conn) (int, error) {
	local, err := LocalUser(ctx, db)
	if err != nil {
		return DefaultModuleDailyTurnLimit, err
	}
	stored, err := readBody[moduleTurnLimitSetting](ctx, db, "SELECT body FROM user_personal_settings WHERE user=?1 AND kind=?2", local.ID.String(), moduleTurnLimitSettingKind)
	if err != nil {
		return DefaultModuleDailyTurnLimit, err
	}
	if stored == nil {
		return DefaultModuleDailyTurnLimit, nil
	}
	return stored.DailyLimit, nil
}

// SaveModuleTurnLimit persists the per-module daily turn limit for the local user.
func SaveModuleTurnLimit(ctx context.Context, db *sql.Conn, limit int) error {
	if limit < 0 {
		return invalid("module daily turn limit must be non-negative")
	}
	local, err := LocalUser(ctx, db)
	if err != nil {
		return err
	}
	body, err := encode(moduleTurnLimitSetting{DailyLimit: limit})
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO user_personal_settings(user,kind,body) VALUES(?1,?2,?3) ON CONFLICT(user,kind) DO UPDATE SET body=excluded.body", local.ID.String(), moduleTurnLimitSettingKind, body)
	return err
}

func validateIdempotencyKey(key string) error {
	if key == "" {
		return nil
	}
	if len(key) > 256 || strings.TrimSpace(key) != key || strings.ContainsFunc(key, unicode.IsControl) {
		return invalid("idempotency key is invalid")
	}
	return nil
}

func validateTurnOrigin(moduleID string, origin protocol.TurnOrigin) (protocol.TurnOrigin, error) {
	if moduleID == "" {
		return protocol.TurnOrigin{}, fault(protocol.ErrorCodePermissionDenied, "module identity is required")
	}
	normalized := protocol.TurnOrigin{
		Module: moduleID,
		Label:  strings.TrimSpace(origin.Label),
	}
	if len(normalized.Label) > 128 || strings.ContainsFunc(normalized.Label, unicode.IsControl) {
		return protocol.TurnOrigin{}, invalid("turn origin label is invalid")
	}
	if len(origin.Locales) > 32 {
		return protocol.TurnOrigin{}, invalid("turn origin locales exceed limit")
	}
	if len(origin.Locales) > 0 {
		normalized.Locales = make(map[string]string, len(origin.Locales))
		for locale, label := range origin.Locales {
			valid := locale != "" && len(locale) <= 32
			for _, b := range []byte(locale) {
				if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-') {
					valid = false
				}
			}
			trimmed := strings.TrimSpace(label)
			if !valid || trimmed == "" || len(trimmed) > 128 || strings.ContainsFunc(trimmed, unicode.IsControl) {
				return protocol.TurnOrigin{}, invalid("turn origin locale entry is invalid")
			}
			normalized.Locales[locale] = trimmed
		}
	}
	return normalized, nil
}

type projectWorkModuleKey struct{}

// WithProjectWorkModule marks the host-bound project work provider, never an
// origin supplied with a request. Its ongoing work is not a daily automation.
func WithProjectWorkModule(ctx context.Context, moduleID string) context.Context {
	return context.WithValue(ctx, projectWorkModuleKey{}, moduleID)
}

func checkAndConsumeModuleTurnBudget(ctx context.Context, db *sql.Conn, user protocol.UserID, moduleID string, now time.Time) error {
	if moduleID != "" && ctx.Value(projectWorkModuleKey{}) == moduleID {
		return nil
	}
	limit, err := ReadModuleTurnLimit(ctx, db)
	if err != nil {
		return err
	}
	day := now.UTC().Format("2006-01-02")
	cutoff := now.UTC().AddDate(0, 0, -moduleDailyTurnRetainDays).Format("2006-01-02")
	if _, err := db.ExecContext(ctx, "DELETE FROM module_daily_turns WHERE day<?1", cutoff); err != nil {
		return err
	}
	var count int
	err = db.QueryRowContext(ctx, "SELECT count FROM module_daily_turns WHERE user=?1 AND module=?2 AND day=?3", user.String(), moduleID, day).Scan(&count)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if count >= limit {
		return fault(protocol.ErrorCodeLimitExceeded, "module daily turn limit exceeded")
	}
	_, err = db.ExecContext(ctx, "INSERT INTO module_daily_turns(user,module,day,count) VALUES(?1,?2,?3,1) ON CONFLICT(user,module,day) DO UPDATE SET count=module_daily_turns.count+1", user.String(), moduleID, day)
	return err
}

func hasConversationInputContent(input protocol.ConversationInput) bool {
	return strings.TrimSpace(input.Text) != "" || len(input.Attachments) > 0 || len(input.References) > 0
}

// ActiveModuleDiscussion finds the current user's ongoing module discussion.
func ActiveModuleDiscussion(ctx context.Context, db *sql.Conn, draft protocol.ConversationStart, associations []protocol.ConversationAssociation) (protocol.SessionID, error) {
	if draft.Association == nil || draft.Project != nil || draft.Worktree != nil || hasConversationInputContent(draft.Message) {
		return protocol.SessionID{}, invalid("association reuse requires an empty standalone discussion")
	}
	switch {
	case draft.Execution == protocol.ConversationExecutionModel && draft.Role == nil && draft.Team == nil:
	case draft.Execution == protocol.ConversationExecutionTeam && draft.Silent && draft.Association.IsSilentNativeDiscussion() &&
		draft.Association.RequestedDirectory == "" && !draft.Association.IsDirectoryDiscussion() &&
		len(associations) == 1 && draft.Association.SameIdentity(associations[0]) && (draft.Role == nil) != (draft.Team == nil):
		if err := bindDirectoryDraft(ctx, db, &draft); err != nil {
			return protocol.SessionID{}, err
		}
		if draft.Association.IsDirectoryDiscussion() {
			return protocol.SessionID{}, invalid("reusable role or team discussion requires an internal association")
		}
		if draft.Role != nil {
			if _, err := readSelectedRole(ctx, db, *draft.Role); err != nil {
				return protocol.SessionID{}, err
			}
		} else {
			if draft.Team.Revision == nil {
				return protocol.SessionID{}, invalid("reusable team discussion requires a team revision")
			}
			if _, err := readSelectedTeam(ctx, db, *draft.Team); err != nil {
				return protocol.SessionID{}, err
			}
		}
	default:
		return protocol.SessionID{}, invalid("association reuse requires a model discussion or a silent discussion with a selected role or team")
	}
	for _, a := range associations {
		if a.Namespace != draft.Association.Namespace || a.Members != nil || a.Channel != nil {
			return protocol.SessionID{}, invalid("invalid reusable conversation association")
		}
		if err := checkConversationWritable(ctx, &a); err != nil {
			return protocol.SessionID{}, err
		}
		query := protocol.CommandListAssociatedSessionsPayload{Association: a, Limit: 32}
		for {
			page, err := ListAssociatedSessions(ctx, db, protocol.Request{Command: protocol.Command{Kind: "list_associated_sessions", Data: &query}})
			if err != nil {
				return protocol.SessionID{}, err
			}
			for _, session := range page.Sessions {
				if !session.Archived && session.Project == nil && session.ProjectTask == nil && session.Delegation == nil &&
					session.Config.Resource == nil && session.Config.Assistant == nil && session.Association != nil &&
					session.Association.Members == nil && session.Association.Channel == nil && session.Config.Silent == draft.Silent &&
					reusableDiscussionRoster(draft, session.Roles) {
					return session.ID, nil
				}
			}
			if page.NextBefore == nil {
				break
			}
			query.Before = page.NextBefore
		}
	}
	return protocol.SessionID{}, nil
}

func reusableDiscussionRoster(draft protocol.ConversationStart, roles protocol.RoleSnapshot) bool {
	if roles.Execution != draft.Execution {
		return false
	}
	if draft.Role != nil {
		return roles.Team == nil && roles.SelectedRole == draft.Role.ID && len(roles.Profiles) == 1 &&
			roles.Profiles[0].ID == draft.Role.ID && roles.Profiles[0].Revision == draft.Role.Revision
	}
	if draft.Team != nil {
		return roles.SelectedRole == (protocol.RoleID{}) && roles.Team != nil &&
			roles.Team.ID == draft.Team.ID && roles.Team.Revision == *draft.Team.Revision
	}
	return roles.Team == nil && len(roles.Profiles) == 0
}

// StartModuleSession creates a session on a native module's behalf under the
// local user's authority. Empty messages create the session without admitting
// a turn; non-empty messages admit the first turn through the normal path.
func StartModuleSession(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, moduleID string, draft protocol.ConversationStart, idempotencyKey string, now time.Time) (protocol.SessionID, []protocol.Event, error) {
	if err := bindDirectoryDraft(ctx, db, &draft); err != nil {
		return protocol.SessionID{}, nil, err
	}

	if moduleID == "" {
		return protocol.SessionID{}, nil, fault(protocol.ErrorCodePermissionDenied, "module identity is required")
	}
	if err := validateIdempotencyKey(idempotencyKey); err != nil {
		return protocol.SessionID{}, nil, err
	}
	if caller, ok := UserFromContext(ctx); ok && !caller.Local {
		return protocol.SessionID{}, nil, fault(protocol.ErrorCodePermissionDenied, "operation is restricted to the local user")
	}
	local, err := LocalUser(ctx, db)
	if err != nil {
		return protocol.SessionID{}, nil, err
	}
	ctx = WithCapturedUser(WithUser(ctx, local), local.ID)
	if draft.Association.IsDirectoryDiscussion() {
		rule, err := directoryRule(ctx, draft.Association)
		if err != nil || rule.Module != moduleID || hasConversationInputContent(draft.Message) {
			return protocol.SessionID{}, nil, fault(protocol.ErrorCodePermissionDenied, "contact discussions require their registered module and an empty start")
		}
		existing, err := prepareContactStart(ctx, db, &draft, true)
		if err != nil || existing != (protocol.SessionID{}) {
			return existing, nil, err
		}
		// The active directory association itself is the deduplication key. An
		// archived session must never be returned by a previous creation receipt.
		idempotencyKey = ""
	}
	nowMs := now.UnixMilli()
	if _, err := db.ExecContext(ctx, "DELETE FROM module_session_idempotency WHERE expires_ms<=?1", nowMs); err != nil {
		return protocol.SessionID{}, nil, err
	}
	if idempotencyKey != "" {
		var existingText string
		err := db.QueryRowContext(ctx, "SELECT session FROM module_session_idempotency WHERE user=?1 AND module=?2 AND key=?3 AND expires_ms>?4", local.ID.String(), moduleID, idempotencyKey, nowMs).Scan(&existingText)
		if err == nil {
			existingID, parseErr := protocol.ParseSessionID(existingText)
			if parseErr == nil {
				if _, readErr := ReadSession(ctx, db, existingID); readErr == nil {
					return existingID, nil, nil
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return protocol.SessionID{}, nil, err
		}
	}
	if err := checkConversationWritable(ctx, draft.Association); err != nil {
		return protocol.SessionID{}, nil, err
	}
	if draft.Execution == "" {
		if draft.Model != nil && draft.Team == nil && draft.Role == nil {
			draft.Execution = protocol.ConversationExecutionModel
		} else {
			draft.Execution = protocol.ConversationExecutionTeam
		}
	}
	var sessionID protocol.SessionID
	var events []protocol.Event
	if !hasConversationInputContent(draft.Message) {
		if err := prepareStartAssociation(&draft); err != nil {
			return protocol.SessionID{}, nil, err
		}
		if draft.Association != nil && draft.Association.Members != nil {
			if err := validateGroupChatMembers(ctx, db, *draft.Association.Members); err != nil {
				return protocol.SessionID{}, nil, err
			}
		}
		roles, err := captureStartSessionRoles(ctx, db, node, draft)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		effective, err := startSessionConfig(ctx, db, draft)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		if draft.Silent {
			effective.Silent = true
		}
		if draft.Association.IsGroupChat() && !draft.Association.IsSailryBotDiscussionFor(draft.Silent) {
			effective = discussionConfig(effective)
		}
		output, _, err := createSession(ctx, db, node, profile, protocol.CommandCreateSessionPayload{Project: draft.Project, Worktree: draft.Worktree, Config: &effective}, roles)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		session := output.Data.(protocol.Session)
		if draft.Association != nil {
			if err = insertSessionAssociation(ctx, db, session.ID, *draft.Association); err != nil {
				return protocol.SessionID{}, nil, err
			}
			session.Association = draft.Association
		}
		if draft.Title != "" {
			output, _, err = renameSession(ctx, db, protocol.CommandRenameSessionPayload{Session: session.ID, ExpectedRevision: session.Revision, Title: draft.Title})
			if err != nil {
				return protocol.SessionID{}, nil, err
			}
			session = output.Data.(protocol.Session)
		}
		session, err = ReadSession(ctx, db, session.ID)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		sessionID = session.ID
		events = []protocol.Event{{Kind: "session_changed", Data: &session}}
	} else {
		if err := validateModuleAgentInput(draft.Message); err != nil {
			return protocol.SessionID{}, nil, err
		}
		if err := checkAndConsumeModuleTurnBudget(ctx, db, local.ID, moduleID, now); err != nil {
			return protocol.SessionID{}, nil, err
		}
		request := protocol.NewRequest(node, protocol.Command{Kind: "start_session", Data: &draft})
		reqBody, err := encode(request)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'completed')", node[:], request.ID.String(), reqBody); err != nil {
			return protocol.SessionID{}, nil, err
		}
		output, startEvents, err := startSessionDraft(ctx, db, node, profile, node, request, draft, false)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		turn := output.Data.(protocol.QueuedTurn)
		inputBody, err := encode(draft.Message)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		if _, err := db.ExecContext(ctx, "UPDATE agent_runs SET input=?2 WHERE turn=?1", turn.ID.String(), inputBody); err != nil {
			return protocol.SessionID{}, nil, err
		}
		run, err := ReadAgentRun(ctx, db, turn.ID)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		run.TurnOrigin = &protocol.TurnOrigin{Module: moduleID}
		if err := putAgentRun(ctx, db, run); err != nil {
			return protocol.SessionID{}, nil, err
		}
		session, err := ReadSession(ctx, db, turn.Session)
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		startEvents = []protocol.Event{{Kind: "task_started", Data: protocol.EventTaskStartedPayload{Session: &session, Turn: turn}}}
		resultBody, err := encode(protocol.Result[protocol.Output, protocol.Fault]{Ok: &output})
		if err != nil {
			return protocol.SessionID{}, nil, err
		}
		if _, err := db.ExecContext(ctx, "UPDATE requests SET result=?3 WHERE caller=?1 AND id=?2", node[:], request.ID.String(), resultBody); err != nil {
			return protocol.SessionID{}, nil, err
		}
		sessionID = turn.Session
		events = startEvents
	}
	if idempotencyKey != "" {
		expiresMs := now.Add(moduleIdempotencyTTL).UnixMilli()
		if _, err := db.ExecContext(ctx, "INSERT INTO module_session_idempotency(user,module,key,session,expires_ms) VALUES(?1,?2,?3,?4,?5) ON CONFLICT(user,module,key) DO UPDATE SET session=excluded.session,expires_ms=excluded.expires_ms", local.ID.String(), moduleID, idempotencyKey, sessionID.String(), expiresMs); err != nil {
			return protocol.SessionID{}, nil, err
		}
	}
	return sessionID, events, nil
}

// QueueModuleTurn admits a turn into an existing session on a native module's
// behalf, enforcing access checks, 7-day idempotency, daily turn budgets, and
// non-spoofable TurnOrigin metadata.
func QueueModuleTurn(ctx context.Context, db *sql.Conn, node protocol.NodeID, moduleID string, sessionID protocol.SessionID, message protocol.ConversationInput, origin protocol.TurnOrigin, idempotencyKey string, autoStart bool, now time.Time) (protocol.TurnID, []protocol.Event, error) {
	return queueModuleTurn(ctx, db, node, moduleID, sessionID, message, origin, idempotencyKey, autoStart, nil, now)
}

// QueueModuleTurnWithPermission behaves like QueueModuleTurn and, when
// permission is non-nil on a non-discussion session, updates the session's
// execution permission before capturing turn settings.
func QueueModuleTurnWithPermission(ctx context.Context, db *sql.Conn, node protocol.NodeID, moduleID string, sessionID protocol.SessionID, message protocol.ConversationInput, origin protocol.TurnOrigin, idempotencyKey string, autoStart bool, permission *protocol.Permission, now time.Time) (protocol.TurnID, []protocol.Event, error) {
	return queueModuleTurn(ctx, db, node, moduleID, sessionID, message, origin, idempotencyKey, autoStart, permission, now)
}

func queueModuleTurn(ctx context.Context, db *sql.Conn, node protocol.NodeID, moduleID string, sessionID protocol.SessionID, message protocol.ConversationInput, origin protocol.TurnOrigin, idempotencyKey string, autoStart bool, permission *protocol.Permission, now time.Time) (protocol.TurnID, []protocol.Event, error) {
	normalizedOrigin, err := validateTurnOrigin(moduleID, origin)
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	if err := validateIdempotencyKey(idempotencyKey); err != nil {
		return protocol.TurnID{}, nil, err
	}
	if caller, ok := UserFromContext(ctx); ok && !caller.Local {
		return protocol.TurnID{}, nil, fault(protocol.ErrorCodePermissionDenied, "operation is restricted to the local user")
	}
	local, err := LocalUser(ctx, db)
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	ctx = WithCapturedUser(WithUser(ctx, local), local.ID)
	if err := CheckSessionAccess(ctx, db, sessionID); err != nil {
		return protocol.TurnID{}, nil, err
	}
	session, err := ReadSession(ctx, db, sessionID)
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	if session.Association.IsDirectoryDiscussion() {
		rule, err := directoryRule(ctx, session.Association)
		if err != nil || rule.Module != moduleID {
			return protocol.TurnID{}, nil, fault(protocol.ErrorCodePermissionDenied, "contact turns require an authenticated channel sender from their registered module")
		}
		if rule.ReadOnlyHistory && session.Association.Channel == nil {
			current, err := currentDirectoryDestination(ctx, db, session)
			if err != nil {
				return protocol.TurnID{}, nil, err
			}
			if !current {
				return protocol.TurnID{}, nil, fault(protocol.ErrorCodeExpired, "contact conversation is no longer current")
			}
		}
		if message.ExternalSender != nil {
			if message.ExternalSender.ExternalID == "" {
				return protocol.TurnID{}, nil, fault(protocol.ErrorCodePermissionDenied, "contact turns require an authenticated channel sender from their registered module")
			}
			if err := message.ExternalSender.Validate(); err != nil {
				return protocol.TurnID{}, nil, invalid(err.Error())
			}
		}
	}
	if session.Delegation != nil {
		return protocol.TurnID{}, nil, fault(protocol.ErrorCodePermissionDenied, "child conversation is read-only")
	}
	if session.Archived {
		return protocol.TurnID{}, nil, fault(protocol.ErrorCodeExpired, "archived session cannot accept module turns")
	}
	nowMs := now.UnixMilli()
	if _, err := db.ExecContext(ctx, "DELETE FROM module_turn_idempotency WHERE expires_ms<=?1", nowMs); err != nil {
		return protocol.TurnID{}, nil, err
	}
	taskPermission, bound := ctx.Value(taskTurnPermissionKey{}).(protocol.Permission)
	// Check idempotency BEFORE enforcing daily limits so retries return the
	// already-admitted turn without consuming budget.
	if idempotencyKey != "" {
		var existingText string
		err := db.QueryRowContext(ctx, "SELECT turn FROM module_turn_idempotency WHERE user=?1 AND module=?2 AND session=?3 AND key=?4 AND expires_ms>?5", local.ID.String(), moduleID, sessionID.String(), idempotencyKey, nowMs).Scan(&existingText)
		if err == nil {
			existingTurn, parseErr := protocol.ParseTurnID(existingText)
			if parseErr == nil {
				var exists bool
				if scanErr := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM turns WHERE id=?1 AND session=?2)", existingTurn.String(), sessionID.String()).Scan(&exists); scanErr != nil {
					return protocol.TurnID{}, nil, scanErr
				} else if exists {
					if bound {
						run, err := ReadAgentRun(ctx, db, existingTurn)
						if err != nil {
							return protocol.TurnID{}, nil, err
						}
						if run.TurnOrigin == nil || run.TurnOrigin.TaskPermission == "" {
							return protocol.TurnID{}, nil, fault(protocol.ErrorCodeConflict, "idempotency key already admitted an unbound turn")
						}
					}
					return existingTurn, nil, nil
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return protocol.TurnID{}, nil, err
		}
	}
	if bound {
		if err := validateTaskTurnSession(session, taskPermission); err != nil {
			return protocol.TurnID{}, nil, err
		}
		normalizedOrigin.TaskPermission = taskPermission
	}
	if err := validateModuleAgentInput(message); err != nil {
		return protocol.TurnID{}, nil, err
	}
	var revEvents []protocol.Event
	if permission != nil {
		switch *permission {
		case protocol.PermissionAsk, protocol.PermissionSmart, protocol.PermissionProject, protocol.PermissionFull:
		default:
			return protocol.TurnID{}, nil, invalid("invalid permission")
		}
		if !session.IsSailryBotDiscussion() && !session.Association.IsDirectoryDiscussion() && session.Config.Permission != *permission {
			session.Config.Permission = *permission
			out, revEvs, err := reviseSession(ctx, db, session)
			if err != nil {
				return protocol.TurnID{}, nil, err
			}
			session = out.Data.(protocol.Session)
			revEvents = revEvs
		}
	}
	request := protocol.NewRequest(node, protocol.Command{Kind: "queue_turn", Data: &protocol.CommandQueueTurnPayload{
		Session:          session.ID,
		ExpectedRevision: session.Revision,
		Message:          message,
		AutoStart:        autoStart,
	}})
	inputs, ownerIndex, err := contactReplyInputsWithMode(ctx, db, session.Association, message, true)
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	settingsList := make([]turnSettings, len(inputs))
	for i, input := range inputs {
		settingsList[i], err = captureTaskSettings(ctx, db, node, request, session, input)
		if err != nil {
			return protocol.TurnID{}, nil, err
		}
		if bound {
			settings := &settingsList[i]
			if !allowsTaskTurnPermission(settings.turn.Config.Permission, taskPermission) {
				return protocol.TurnID{}, nil, fault(protocol.ErrorCodePermissionDenied, "task policy exceeds the captured permission")
			}
			settings.turn.Config.Permission = taskPermission
			settings.configOverride, err = encode(settings.turn.Config)
			if err != nil {
				return protocol.TurnID{}, nil, err
			}
		}
	}
	if err := checkAndConsumeModuleTurnBudget(ctx, db, local.ID, moduleID, now); err != nil {
		return protocol.TurnID{}, nil, err
	}
	reqBody, err := encode(request)
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'completed')", node[:], request.ID.String(), reqBody); err != nil {
		return protocol.TurnID{}, nil, err
	}
	inputBody, err := encode(message)
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	// A directory module shares one conversation across independent handoffs,
	// channel messages and group replies. Deduplicate those by request key only.
	// Keep superseding stale continuations in execution sessions.
	if autoStart && !session.Association.IsDirectoryDiscussion() {
		if _, err := CancelQueuedModuleTurns(ctx, db, session.ID, moduleID, now); err != nil {
			return protocol.TurnID{}, nil, err
		}
	}
	var first protocol.QueuedTurn
	for i := range inputs {
		settings := settingsList[i]
		if len(inputs) > 1 {
			settings.turn.Roles.GroupReplyTo = &first.ID
			settings.turn.Roles.GroupObserver = i != ownerIndex
		}
		turn, err := insertAgentTurn(ctx, db, node, request, session, settings, autoStart)
		if err != nil {
			return protocol.TurnID{}, nil, err
		}
		if _, err := db.ExecContext(ctx, "UPDATE agent_runs SET input=?2 WHERE turn=?1", turn.ID.String(), inputBody); err != nil {
			return protocol.TurnID{}, nil, err
		}
		run, err := ReadAgentRun(ctx, db, turn.ID)
		if err != nil {
			return protocol.TurnID{}, nil, err
		}
		originCopy := normalizedOrigin
		originCopy.Locales = maps.Clone(normalizedOrigin.Locales)
		run.TurnOrigin = &originCopy
		if err := putAgentRun(ctx, db, run); err != nil {
			return protocol.TurnID{}, nil, err
		}
		if err := bindAgentAttachments(ctx, db, turn.ID, session.Worktree, message.Attachments); err != nil {
			return protocol.TurnID{}, nil, err
		}
		if i == 0 {
			first = turn
		}
	}
	if autoStart {
		// An auto-starting module turn (such as an owner rework/continuation
		// after an interrupted execution run) must clear any paused queue state
		// so ClaimNext can pick it up immediately, matching submit_turn.
		if err := setQueuePaused(ctx, db, session.ID, false); err != nil {
			return protocol.TurnID{}, nil, err
		}
	}
	output := protocol.Output{Kind: "queued_turn", Data: first}
	resultBody, err := encode(protocol.Result[protocol.Output, protocol.Fault]{Ok: &output})
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "UPDATE requests SET result=?3 WHERE caller=?1 AND id=?2", node[:], request.ID.String(), resultBody); err != nil {
		return protocol.TurnID{}, nil, err
	}
	if idempotencyKey != "" {
		expiresMs := now.Add(moduleIdempotencyTTL).UnixMilli()
		if _, err := db.ExecContext(ctx, "INSERT INTO module_turn_idempotency(user,module,session,key,turn,expires_ms) VALUES(?1,?2,?3,?4,?5,?6) ON CONFLICT(user,module,session,key) DO UPDATE SET turn=excluded.turn,expires_ms=excluded.expires_ms", local.ID.String(), moduleID, sessionID.String(), idempotencyKey, first.ID.String(), expiresMs); err != nil {
			return protocol.TurnID{}, nil, err
		}
	}
	activity, err := readActivity(ctx, db, session.ID)
	if err != nil {
		return protocol.TurnID{}, nil, err
	}
	events := append(revEvents, protocol.Event{Kind: "turn_queued", Data: protocol.EventTurnQueuedPayload{Activity: &activity, Turn: first}})
	return first.ID, events, nil
}
