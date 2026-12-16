package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// projectTaskWorkRecord reserves the stable task ID independently of the
// transport ledger, including when the work conversation or source is removed.
func projectTaskWorkRecord(ctx context.Context, db *sql.Conn, id protocol.RequestID, input protocol.StartProjectTaskInput, worktree *protocol.WorktreeID, source *protocol.SessionID, parent *protocol.TurnID, todo bool, now time.Time) (protocol.UserID, protocol.ProjectTaskWork, bool, error) {
	var work protocol.ProjectTaskWork
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return user.ID, work, false, err
	}
	if input.Project != (protocol.ProjectID{}) {
		if err = CheckProjectAccess(ctx, db, input.Project, false); err != nil {
			return user.ID, work, false, err
		}
	}
	var owner string
	var frozen, body []byte
	err = db.QueryRowContext(ctx, `SELECT w.owner,w.input,`+projectTaskWorkBody+` FROM project_task_work w WHERE w.id=?1`, id.String()).Scan(&owner, &frozen, &body)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return user.ID, work, false, err
	}
	if err == nil {
		if owner != user.ID.String() {
			return user.ID, work, false, projectTaskDenied()
		}
		if err = json.Unmarshal(body, &work); err != nil {
			return user.ID, work, false, err
		}
		assigning := work.Project == (protocol.ProjectID{}) && work.State == protocol.ProjectTaskWorkTodo && !todo
		if (work.Project != input.Project && !assigning) || source != nil && !sameTaskPointer(work.Source, source) {
			return user.ID, work, false, fault(protocol.ErrorCodeConflict, "task ID is already associated with different work")
		}
		if work.State != protocol.ProjectTaskWorkTodo || todo {
			encoded, err := encode(input)
			if err == nil && (!bytes.Equal(frozen, encoded) || todo && work.State != protocol.ProjectTaskWorkTodo) {
				err = fault(protocol.ErrorCodeConflict, "task ID is already associated with different work")
			}
			return user.ID, work, false, err
		}
	} else {
		work = protocol.ProjectTaskWork{ID: id, Source: source, SourceTurn: parent, CreatedAt: now.UnixMilli()}
	}
	if err = validateProjectTaskInput(ctx, db, input, todo); err != nil {
		return user.ID, work, false, err
	}
	work.ExecutionNode = input.ExecutionNode
	work.Project = input.Project
	if work.Project != (protocol.ProjectID{}) {
		work.Worktree, err = projectTaskTarget(ctx, db, input.Project, worktree)
		if err != nil {
			return user.ID, work, false, err
		}
	}
	if !todo && input.RequestsIsolatedWorktree() {
		base, err := ReadProjectWorktree(ctx, db, work.Worktree)
		if err != nil {
			return user.ID, work, false, err
		}
		prepared, ok := projectTaskIsolatedWorktree(ctx)
		if !ok {
			return user.ID, work, false, &TaskWorktreeRequired{Source: base}
		}
		if prepared.Source.Worktree.ID != base.Worktree.ID || prepared.Source.Worktree.Path != base.Worktree.Path ||
			prepared.Source.Project.ID != base.Project.ID || prepared.Source.Project.Path != base.Project.Path ||
			prepared.Worktree.Project == nil || *prepared.Worktree.Project != base.Project.ID {
			return user.ID, work, false, fault(protocol.ErrorCodeConflict, "task workspace changed during preparation")
		}
		registered, _, err := RegisterCreatedWorktree(ctx, db, prepared.Worktree, false)
		if err != nil {
			return user.ID, work, false, err
		}
		if registered.ID != prepared.Worktree.ID || registered.Main {
			return user.ID, work, false, fault(protocol.ErrorCodeConflict, "isolated task worktree was already registered")
		}
		work.Worktree, work.Branch, work.ManagedWorktree = registered.ID, prepared.Branch, true
	}
	work.Team, work.Role, work.Message = input.Team, input.Role, input.Message
	if input.ParentTask != nil {
		parentTask := *input.ParentTask
		work.ParentTask = &parentTask
	}
	if input.SourceGroup != nil && *input.SourceGroup != (protocol.TeamID{}) {
		group := *input.SourceGroup
		work.SourceGroup = &group
	} else if work.SourceGroup == nil && source != nil {
		if sourceSession, readErr := ReadSession(ctx, db, *source); readErr == nil && sourceSession.Association != nil {
			if sourceSession.Roles.Team != nil && ((sourceSession.Association.IsDirectoryDiscussion() && sourceSession.Association.Directory == DirectoryTeam) || IsTeamBotDiscussion(sourceSession)) {
				group := sourceSession.Roles.Team.ID
				work.SourceGroup = &group
			}
		}
	}
	work.Title = strings.TrimSpace(input.Title)
	if work.Title == "" {
		work.Title = shortTitle(input.Message)
	}
	work.State = protocol.ProjectTaskWorkTodo
	work.Revision++
	work.UpdatedAt = now.UnixMilli()
	return user.ID, work, true, nil
}

func sameTaskPointer[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func validateProjectTaskInput(ctx context.Context, db *sql.Conn, input protocol.StartProjectTaskInput, todo bool) error {
	if input.Project == (protocol.ProjectID{}) && (!todo || input.Worktree != nil || input.Item != nil || input.Revision != nil) {
		return invalid("dispatch or worktree selection requires a project")
	}
	if todo && (input.Item != nil || input.Revision != nil) {
		return invalid("creating a todo does not accept an existing board item")
	}
	if (input.Item == nil) != (input.Revision == nil) || input.Item != nil && (*input.Item == 0 || *input.Revision == 0) {
		return invalid("starting an existing board card requires both a positive item number and revision")
	}
	if input.Task != nil && *input.Task == (protocol.RequestID{}) || input.Team != nil && input.Role != nil {
		return invalid("project task requires a valid task ID and at most one target")
	}
	if strings.TrimSpace(input.Isolation) != "" {
		if todo {
			return invalid("creating a todo does not accept worktree isolation")
		}
		switch strings.ToLower(strings.TrimSpace(input.Isolation)) {
		case "main", "worktree":
		default:
			return invalid("project task isolation must be \"main\" or \"worktree\"")
		}
	}
	if err := validateAgentInput(protocol.ConversationInput{Text: input.Message}); err != nil {
		return err
	}
	if strings.TrimSpace(input.Mode) != "" {
		if _, _, err := resolveProjectTaskMode(ctx, db, input.Mode); err != nil {
			return err
		}
	}
	return validateProjectTaskOwner(ctx, db, protocol.ProjectTaskOwnerSelection{Team: input.Team, Role: input.Role}, false)
}

func validateProjectTaskOwner(ctx context.Context, db *sql.Conn, owner protocol.ProjectTaskOwnerSelection, required bool) error {
	if owner.Team != nil && owner.Role != nil || owner.Human && (owner.Team != nil || owner.Role != nil) ||
		required && owner.Team == nil && owner.Role == nil && !owner.Human {
		return invalid("project task requires exactly one selected owner")
	}
	if owner.Team != nil {
		if owner.Team.ID == (protocol.TeamID{}) || owner.Team.Revision == nil || *owner.Team.Revision == 0 {
			return invalid("project task team requires a team ID and revision")
		}
		_, err := readSelectedTeam(ctx, db, *owner.Team)
		return err
	}
	if owner.Role != nil {
		if owner.Role.ID == (protocol.RoleID{}) || owner.Role.Revision == 0 {
			return invalid("project task role requires a role ID and revision")
		}
		_, err := readSelectedRole(ctx, db, *owner.Role)
		return err
	}
	return nil
}

func saveProjectTaskWork(ctx context.Context, db *sql.Conn, owner protocol.UserID, input protocol.StartProjectTaskInput, work protocol.ProjectTaskWork) error {
	var project, source, session, turn any
	if work.Project != (protocol.ProjectID{}) {
		project = work.Project.String()
	}
	if work.Source != nil {
		source = work.Source.String()
	}
	if work.Session != nil {
		session = work.Session.String()
		turn = work.Turn.String()
	}
	frozen, err := encode(input)
	if err != nil {
		return err
	}
	body, err := encode(work)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO project_task_work(id,owner,project,source,session,turn,input,body) VALUES(?1,?2,?3,?4,?5,?6,?7,?8)
	ON CONFLICT(id) DO UPDATE SET project=excluded.project,session=excluded.session,turn=excluded.turn,input=excluded.input,body=excluded.body`,
		work.ID.String(), owner.String(), project, source, session, turn, frozen, body)
	if err == nil && work.Session != nil && work.SourceTurn != nil {
		_, err = db.ExecContext(ctx, `INSERT INTO project_tasks(session,turn,source_turn) VALUES(?1,?2,?3)`, work.Session.String(), work.Turn.String(), work.SourceTurn.String())
	}
	return err
}

func projectWorkConfig(config protocol.SessionConfig) protocol.SessionConfig {
	// A dispatch doesn't export the originating assistant, connector, or Full,
	// and never starts in Plan Mode (standard code mode already supports
	// planning/analysis without triggering blocking plan_review prompts;
	// read-only roles remain read-only via role.ReadOnly).
	config.Assistant, config.Resource, config.Options = nil, nil, nil
	if config.Mode == protocol.WorkModePlan {
		config.Mode = protocol.WorkModeCode
	}
	if config.Permission == protocol.PermissionFull {
		config.Permission = protocol.PermissionProject
	}
	return config
}

type projectExecutorModelKey struct{}

// WithProjectExecutorModel carries a project's default executor model to the
// project work started under ctx. A nil model keeps the Node default.
func WithProjectExecutorModel(ctx context.Context, model *protocol.RoleModel) context.Context {
	if model == nil || model.Provider == (protocol.ProviderID{}) || strings.TrimSpace(model.Model) == "" {
		return ctx
	}
	copied := *model
	return context.WithValue(ctx, projectExecutorModelKey{}, &copied)
}

func projectExecutorModel(ctx context.Context) *protocol.RoleModel {
	model, _ := ctx.Value(projectExecutorModelKey{}).(*protocol.RoleModel)
	return model
}

type projectExecutorPermissionKey struct{}

// WithProjectExecutorPermission carries an explicit execution permission for
// project work started under ctx. A nil value keeps the default policy.
func WithProjectExecutorPermission(ctx context.Context, perm *protocol.Permission) context.Context {
	if perm == nil {
		return ctx
	}
	switch *perm {
	case protocol.PermissionAsk, protocol.PermissionSmart, protocol.PermissionProject, protocol.PermissionFull:
		copied := *perm
		return context.WithValue(ctx, projectExecutorPermissionKey{}, &copied)
	default:
		return ctx
	}
}

// ProjectExecutorPermission returns the native module's selected task policy.
func ProjectExecutorPermission(ctx context.Context) *protocol.Permission {
	perm, _ := ctx.Value(projectExecutorPermissionKey{}).(*protocol.Permission)
	return perm
}

type projectExecutorModeKey struct{}

type projectExecutorModeValue struct {
	mode    protocol.WorkMode
	options map[string]map[string]json.RawMessage
}

// WithProjectExecutorMode carries an explicit work mode (and optional plugin
// mode options) for project work started under ctx.
func WithProjectExecutorMode(ctx context.Context, mode protocol.WorkMode, options map[string]map[string]json.RawMessage) context.Context {
	if mode == "" {
		return ctx
	}
	return context.WithValue(ctx, projectExecutorModeKey{}, projectExecutorModeValue{mode: mode, options: options})
}

func projectExecutorMode(ctx context.Context) (protocol.WorkMode, map[string]map[string]json.RawMessage, bool) {
	val, ok := ctx.Value(projectExecutorModeKey{}).(projectExecutorModeValue)
	return val.mode, val.options, ok
}

func resolveProjectTaskMode(ctx context.Context, db *sql.Conn, raw string) (protocol.WorkMode, map[string]map[string]json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	switch trimmed {
	case "", string(protocol.WorkModeCode), string(protocol.WorkModePlan):
		return protocol.WorkModeCode, nil, nil
	case string(protocol.WorkModeFlagship):
		return protocol.WorkModeFlagship, nil, nil
	}
	pkgName, modeID, ok := strings.Cut(trimmed, "/")
	if !ok || pkgName == "" || modeID == "" {
		return "", nil, invalid("unknown project task mode")
	}
	info, err := ReadPlugin(ctx, db, pkgName)
	if err != nil {
		return "", nil, err
	}
	if info == nil || !info.Summary.Enabled || info.Extension == nil || info.Extension.Scope != protocol.PluginScopeHost {
		return "", nil, invalid("requested plugin mode is not enabled")
	}
	for _, decl := range info.Extension.ConversationModes {
		if decl.ID != modeID {
			continue
		}
		encoded, err := json.Marshal(decl.ID)
		if err != nil {
			return "", nil, err
		}
		workMode := protocol.WorkModeCode
		if !decl.Permissions.Write {
			workMode = protocol.WorkModePlan
		}
		opts := map[string]map[string]json.RawMessage{
			pkgName: {decl.Option: encoded},
		}
		return workMode, opts, nil
	}
	return "", nil, invalid("unknown plugin conversation mode")
}

func startProjectWorkConfig(ctx context.Context, db *sql.Conn, draft protocol.ConversationStart, roles protocol.RoleSnapshot, sourceModel *protocol.RoleModel) (protocol.SessionConfig, error) {
	defaults, err := ReadDefaults(ctx, db)
	if err != nil {
		return protocol.SessionConfig{}, err
	}
	config := protocol.DefaultSessionConfig()
	config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
	if defaults.Config != nil {
		config = *defaults.Config
	} else if draft.Config != nil {
		config = *draft.Config
	}
	if model := projectExecutorModel(ctx); model != nil {
		// The project's default executor model replaces the Node default; a
		// team's or role's bound model still wins below.
		provider, err := listedRoleProvider(ctx, db, model.Provider)
		if err != nil {
			return protocol.SessionConfig{}, err
		}
		if config, err = roleModelConfig(config, provider, *model); err != nil {
			return protocol.SessionConfig{}, err
		}
	}
	if draft.Role != nil {
		config, _, err = groupRoleConfig(config, roles, roles.Profiles[0])
		if err == nil && draft.Model != nil && draft.Model.Provider != (protocol.ProviderID{}) && draft.Model.Model != "" {
			// A group's per-member model override wins over the role's default model.
			provider, perr := listedRoleProvider(ctx, db, draft.Model.Provider)
			if perr != nil {
				return protocol.SessionConfig{}, perr
			}
			config, err = roleModelConfig(config, provider, *draft.Model)
		}
	} else if draft.Team != nil {
		config, err = configureSessionTeam(ctx, db, config, draft.Team)
		if err == nil && config.Provider == (protocol.ProviderID{}) {
			if fb, ferr := fallbackStartModel(ctx, db, draft); ferr == nil && fb != nil {
				if provider, perr := listedRoleProvider(ctx, db, fb.Provider); perr == nil {
					config, err = roleModelConfig(config, provider, *fb)
				}
			}
		}
	}
	if err == nil && config.Provider == (protocol.ProviderID{}) && draft.Config != nil && draft.Config.Provider != (protocol.ProviderID{}) {
		config.Provider = draft.Config.Provider
		config.Model = draft.Config.Model
		config.Credential = draft.Config.Credential
		config.Effort = draft.Config.Effort
		config.Features = draft.Config.Features
	}
	if err == nil && config.Provider == (protocol.ProviderID{}) && sourceModel != nil {
		config, err = routedTaskModelConfig(ctx, db, config, *sourceModel)
	}
	if err == nil && config.Provider == (protocol.ProviderID{}) {
		err = protocol.NewConfigurationFault(protocol.ConfigurationDefaultsMissing, "project work requires a configured model or a target with a model")
	}
	out := projectWorkConfig(config)
	if perm := ProjectExecutorPermission(ctx); perm != nil {
		out.Permission = *perm
	}
	if mode, opts, ok := projectExecutorMode(ctx); ok {
		out.Mode = mode
		if len(opts) > 0 {
			out.Options = opts
		}
	}
	if draft.Silent {
		out.Silent = true
	}
	return out, err
}

func queueProjectTaskWork(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, caller protocol.NodeID, request protocol.Request, config *protocol.SessionConfig, work *protocol.ProjectTaskWork) (protocol.QueuedTurn, []protocol.Event, error) {
	draft := protocol.DefaultConversationStart()
	draft.Project, draft.Worktree, draft.Title, draft.Message.Text = &work.Project, &work.Worktree, work.Title, work.Message
	draft.Config, draft.Team, draft.Role = config, work.Team, work.Role
	message, err := agentInput(request.Command)
	if err != nil {
		return protocol.QueuedTurn{}, nil, err
	}
	draft.Message.LongTask = message.LongTask
	draft.Silent = true
	if work.Role != nil && work.SourceGroup != nil {
		if team, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", work.SourceGroup.String()); err == nil && team != nil {
			if resolved, rerr := resolveTeamMemberModel(ctx, db, team, work.Role.ID, nil); rerr == nil && isValidRoleModel(resolved) {
				cp := *resolved
				draft.Model = &cp
			} else if draft.Config == nil || draft.Config.Provider == (protocol.ProviderID{}) {
				groupDraft := protocol.DefaultConversationStart()
				groupDraft.Execution = protocol.ConversationExecutionTeam
				groupDraft.Team = &protocol.TeamSelection{ID: team.ID}
				if fb, ferr := fallbackStartModel(ctx, db, groupDraft); ferr == nil && fb != nil {
					if provider, perr := listedRoleProvider(ctx, db, fb.Provider); perr == nil {
						if resolved, rerr := roleModelConfig(protocol.DefaultSessionConfig(), provider, *fb); rerr == nil {
							draft.Config = &resolved
						}
					}
				}
			}
		}
	}
	if work.Team == nil && work.Role == nil {
		draft.Execution = protocol.ConversationExecutionModel
	}
	output, events, err := startSessionDraft(ctx, db, node, profile, caller, request, draft, true)
	if err != nil {
		return protocol.QueuedTurn{}, nil, err
	}
	queued := output.Data.(protocol.QueuedTurn)
	work.Session, work.Turn, work.State = &queued.Session, &queued.ID, protocol.ProjectTaskWorkQueued
	recordProjectTaskExecutor(work, queued.Roles)
	return queued, append(events, projectTaskWorkChanged(work.ID)), nil
}

// The queue capture is authoritative. A discussion recipient or its roster
// must not be projected as the executor unless the new turn captured it.
func recordProjectTaskExecutor(work *protocol.ProjectTaskWork, roles protocol.RoleSnapshot) {
	work.Team, work.Role, work.ModelExecutor = nil, nil, false
	switch {
	case roles.Team != nil:
		work.Team = &protocol.TeamSelection{ID: roles.Team.ID, Revision: &roles.Team.Revision}
		return
	case roles.Execution == protocol.ConversationExecutionTeam && roles.SelectedRole != (protocol.RoleID{}):
		for _, role := range roles.Profiles {
			if role.ID == roles.SelectedRole {
				work.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
				return
			}
		}
	}
	work.ModelExecutor = true
}

func startBoardProjectTask(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, caller protocol.NodeID, request protocol.Request, now time.Time) (protocol.Output, []protocol.Event, error) {
	input := *request.Command.Data.(*protocol.StartProjectTaskInput)
	if request.Plugin != nil {
		return protocol.Output{}, nil, projectTaskDenied()
	}
	if input.Task == nil || *input.Task == (protocol.RequestID{}) {
		return protocol.Output{}, nil, invalid("starting board work requires a stable task ID")
	}
	if input.Item != nil || input.Revision != nil {
		return protocol.Output{}, nil, invalid("direct board start uses a stable task ID, not board item coordinates")
	}
	owner, work, start, err := projectTaskWorkRecord(ctx, db, *input.Task, input, input.Worktree, nil, nil, false, now)
	var events []protocol.Event
	if err == nil && start {
		workCtx := ctx
		if strings.TrimSpace(input.Mode) != "" {
			if mode, opts, merr := resolveProjectTaskMode(ctx, db, input.Mode); merr != nil {
				return protocol.Output{}, nil, merr
			} else {
				workCtx = WithProjectExecutorMode(workCtx, mode, opts)
			}
		}
		_, events, err = queueProjectTaskWork(workCtx, db, node, profile, caller, request, nil, &work)
		if err == nil {
			err = saveProjectTaskWork(ctx, db, owner, input, work)
		}
	}
	return protocol.Output{Kind: "project_task_work", Data: work}, events, err
}

// Older Nodes recorded a lone available role as the executor. A later handoff
// can instead explicitly select a different role in the bound work session.
// Old handoffs could leave the previous model flag set alongside that role.
const projectTaskWorkBody = `CASE WHEN w.turn IS NOT NULL AND json_extract(w.body,'$.role.id') IS NOT NULL
	AND json_extract(w.body,'$.role.id') IS NOT json_extract(w.input,'$.role.id')
	AND NOT EXISTS(SELECT 1 FROM turns t WHERE t.id=w.turn AND json_extract(t.roles,'$.selected_role')=json_extract(w.body,'$.role.id'))
	THEN CASE WHEN EXISTS(SELECT 1 FROM sessions s JOIN session_revisions r ON r.session=s.id AND r.revision=s.revision
		WHERE s.id=w.session AND s.owner=w.owner AND s.project=w.project AND json_extract(r.roles,'$.selected_role')=json_extract(w.body,'$.role.id'))
		THEN json_remove(w.body,'$.model_executor')
		ELSE json_set(json_remove(w.body,'$.role'),'$.model_executor',json('true')) END
	ELSE w.body END`

const projectTaskWorkAccess = ` FROM project_task_work w LEFT JOIN projects p ON p.id=w.project
	WHERE w.owner=?1 AND (w.project IS NULL OR ((p.visibility='shared' OR p.owner=?1)
	AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id)))`

// ListProjectTaskWork never lists another user's work, even in a shared project.
// A Bot supplies its exact source and is further restricted to its own receipts.
func ListProjectTaskWork(ctx context.Context, db *sql.Conn, input protocol.ListProjectTaskWorkInput, source *protocol.SessionID) (protocol.ProjectTaskWorkPage, error) {
	page := protocol.ProjectTaskWorkPage{Tasks: []protocol.ProjectTaskWork{}}
	if input.AfterEvent != nil {
		if source != nil || input.Before != nil || input.Project != nil || input.Task != nil || input.Limit != nil {
			return page, invalid("invalid task change cursor query")
		}
		return changedProjectTaskWork(ctx, db, *input.AfterEvent)
	}
	limit, upper, err := projectTaskPageBounds(input.Limit, input.Before)
	if err != nil {
		return page, err
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return page, err
	}
	var project, id, origin any
	if input.Project != nil {
		project = input.Project.String()
	}
	if input.Task != nil {
		id = input.Task.String()
	}
	if source != nil {
		origin = source.String()
	}
	rows, err := db.QueryContext(ctx, `SELECT w.rowid,`+projectTaskWorkBody+projectTaskWorkAccess+`
	AND (?2 IS NULL OR w.project=?2 OR (w.project IS NULL AND json_extract(w.input,'$.execution_node') IS NOT NULL AND json_extract(w.body,'$.project')=?2)) AND (?3 IS NULL OR w.id=?3) AND (?4 IS NULL OR w.source=?4)
	AND w.rowid<=?5 ORDER BY w.rowid DESC LIMIT ?6`, user.ID.String(), project, id, origin, upper, int(limit)+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	var last int64
	var size int
	for rows.Next() {
		if len(page.Tasks) == int(limit) {
			page.NextBefore = projectTaskCursor(last)
			break
		}
		var row int64
		var body []byte
		if err = rows.Scan(&row, &body); err != nil {
			return page, err
		}
		if len(page.Tasks) > 0 && size+len(body) > protocol.MAX_FRAME_BYTES/2 {
			page.NextBefore = projectTaskCursor(last)
			break
		}
		last, size = row, size+len(body)
		var work protocol.ProjectTaskWork
		if err = json.Unmarshal(body, &work); err != nil {
			return page, err
		}
		page.Tasks = append(page.Tasks, work)
	}
	return page, rows.Err()
}

func readProjectTaskWorkForSession(ctx context.Context, db *sql.Conn, owner protocol.UserID, session protocol.SessionID) (*protocol.ProjectTaskWork, error) {
	return readBody[protocol.ProjectTaskWork](ctx, db, `SELECT `+projectTaskWorkBody+projectTaskWorkAccess+` AND w.session=?2
	AND EXISTS(SELECT 1 FROM sessions s WHERE s.id=w.session AND s.owner=w.owner AND s.project=w.project AND s.state!='removed')`, owner.String(), session.String())
}

func beginProjectTaskWork(ctx context.Context, db *sql.Conn, work *protocol.ProjectTaskWork, now time.Time) error {
	work.State = protocol.ProjectTaskWorkInProgress
	return updateProjectTaskWork(ctx, db, work, now)
}

func updateProjectTaskWork(ctx context.Context, db *sql.Conn, work *protocol.ProjectTaskWork, now time.Time) error {
	work.UpdatedAt = now.UnixMilli()
	work.Revision++
	body, err := encode(work)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE project_task_work SET body=?2 WHERE id=?1`, work.ID.String(), body)
	return err
}

func projectTaskWorkChanged(task protocol.RequestID) protocol.Event {
	return protocol.Event{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{Task: task}}
}

// ReportProjectTaskWork accepts a report only from an active task turn of the
// exact dispatched session in the selected worktree. The model cannot supply
// a task ID, nor can a normal turn completion call this state transition.
func ReportProjectTaskWork(ctx context.Context, db *sql.Conn, session protocol.SessionID, turn protocol.TurnID, input protocol.ReportProjectTaskInput, commit string, now time.Time) (*protocol.ProjectTaskWork, []protocol.Event, error) {
	if _, ok := UserFromContext(ctx); !ok {
		return nil, nil, projectTaskDenied()
	}
	actor, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	run, err := activeAgentRun(ctx, db, turn)
	if err != nil {
		return nil, nil, err
	}
	if run.Session != session || run.Kind != protocol.ConversationRunKindTask || run.Notice || run.StartedMs == nil {
		return nil, nil, projectTaskDenied()
	}
	origin, err := OriginalTurnUser(ctx, db, turn)
	if err != nil {
		return nil, nil, err
	}
	owner, err := ResolveUser(ctx, db, origin.ID)
	if err != nil {
		return nil, nil, err
	}
	if actor.ID != owner.ID {
		return nil, nil, projectTaskDenied()
	}
	work, err := readProjectTaskWorkForSession(ctx, db, actor.ID, session)
	if err != nil {
		return nil, nil, err
	}
	if work == nil || run.Worktree != work.Worktree || work.State == protocol.ProjectTaskWorkTodo || work.State == protocol.ProjectTaskWorkQueued {
		return nil, nil, projectTaskDenied()
	}
	detail := strings.TrimSpace(input.Detail)
	if detail == "" || len(detail) > 64*1024 {
		return nil, nil, invalid("project task report requires up to 64 KiB of detail")
	}
	switch input.State {
	case protocol.ProjectTaskWorkInProgress, protocol.ProjectTaskWorkNeedsInput, protocol.ProjectTaskWorkSubmitted:
	default:
		return nil, nil, invalid("invalid project task report state")
	}
	previous := work.ReportTurn
	if previous == nil {
		previous = work.Turn // records written before reports retained their turn
	}
	sameTurn := previous != nil && *previous == turn
	if sameTurn && work.State == input.State && work.Detail == detail {
		return work, nil, nil
	}
	if work.State == protocol.ProjectTaskWorkSubmitted {
		followUp, err := isProjectTaskUserFollowUp(ctx, db, run, previous)
		if err != nil {
			return nil, nil, err
		}
		if !followUp {
			return nil, nil, fault(protocol.ErrorCodeConflict, "another user turn is required to revise the submitted delivery")
		}
	}
	return saveProjectTaskReport(ctx, db, work, run, input.State, detail, commit, now)
}

func saveProjectTaskReport(ctx context.Context, db *sql.Conn, work *protocol.ProjectTaskWork, run protocol.ConversationRun, state protocol.ProjectTaskWorkState, detail, commit string, now time.Time) (*protocol.ProjectTaskWork, []protocol.Event, error) {
	work.State, work.Detail, work.ReportTurn, work.ReportTurnStartedAt = state, detail, &run.Turn, 0
	work.DeliveryCommit = ""
	if state == protocol.ProjectTaskWorkSubmitted && work.ManagedWorktree {
		work.DeliveryCommit = commit
	}
	if run.StartedMs != nil {
		work.ReportTurnStartedAt = *run.StartedMs
	}
	err := db.QueryRowContext(ctx, `SELECT coalesce((
		SELECT CASE WHEN json_valid(r.body) AND json_extract(r.body,'$.command.kind')='submit_task'
		THEN json_extract(r.body,'$.command.data.expected_delivery_revision')
		WHEN json_valid(r.body) AND json_extract(r.body,'$.command.kind')='queue_project_task_follow_up'
		THEN json_extract(r.body,'$.command.data.revision') END
		FROM turns t JOIN requests r ON r.id=t.request AND r.caller=t.caller WHERE t.id=?1
	),0)`, run.Turn.String()).Scan(&work.FollowUpRevision)
	if err != nil {
		return nil, nil, err
	}
	err = updateProjectTaskWork(ctx, db, work, now)
	return work, []protocol.Event{projectTaskWorkChanged(work.ID)}, err
}

// A failed execution and its task report commit together, including failures
// discovered while capturing the first turn, before a model starts.
func recordProjectTaskFailure(ctx context.Context, db *sql.Conn, run protocol.ConversationRun, now time.Time) ([]protocol.Event, error) {
	var ownerID string
	err := db.QueryRowContext(ctx, `SELECT owner FROM project_task_work WHERE session=?`, run.Session.String()).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	origin, err := OriginalTurnUser(ctx, db, run.Turn)
	if err != nil {
		return nil, err
	}
	owner, err := ResolveUser(ctx, db, origin.ID)
	if err != nil || owner.ID.String() != ownerID {
		return nil, err
	}
	ctx = WithUser(ctx, owner)
	work, err := readProjectTaskWorkForSession(ctx, db, owner.ID, run.Session)
	if err != nil || work == nil || work.Turn == nil || run.Worktree != work.Worktree {
		return nil, err
	}
	if work.ReportTurn != nil && *work.ReportTurn == run.Turn && (work.State == protocol.ProjectTaskWorkFailed || work.State == protocol.ProjectTaskWorkSubmitted) {
		return nil, nil
	}
	previous := work.ReportTurn
	if previous == nil {
		previous = work.Turn
	}
	if *previous != run.Turn {
		followUp, err := isProjectTaskUserFollowUp(ctx, db, run, previous)
		if err != nil || !followUp {
			return nil, err
		}
	}
	detail := "Execution failed."
	if run.Error != nil {
		if message := truncateProjectTaskDetail(run.Error.Message, 64*1024); message != "" {
			detail = message
		}
	}
	_, events, err := saveProjectTaskReport(ctx, db, work, run, protocol.ProjectTaskWorkFailed, detail, "", now)
	return events, err
}

func truncateProjectTaskDetail(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut])
}

// CompleteProjectTaskTurn records a completed execution turn on the linked
// project_task_work row automatically from the turn lifecycle event, without
// requiring the executor model to invoke a separate reporting tool.
func CompleteProjectTaskTurn(ctx context.Context, db *sql.Conn, session protocol.SessionID, run protocol.ConversationRun, replyText, commit string, interactionExpired bool, now time.Time) (*protocol.ProjectTaskWork, []protocol.Event, error) {
	if _, ok := UserFromContext(ctx); !ok {
		return nil, nil, projectTaskDenied()
	}
	if run.Session != session || run.Kind != protocol.ConversationRunKindTask || run.Notice || run.StartedMs == nil || run.Status != protocol.ConversationStatusCompleted {
		return nil, nil, nil
	}
	actor, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	origin, err := OriginalTurnUser(ctx, db, run.Turn)
	if err != nil {
		return nil, nil, err
	}
	owner, err := ResolveUser(ctx, db, origin.ID)
	if err != nil {
		return nil, nil, err
	}
	if actor.ID != owner.ID {
		return nil, nil, projectTaskDenied()
	}
	work, err := readProjectTaskWorkForSession(ctx, db, actor.ID, session)
	if err != nil || work == nil {
		return nil, nil, err
	}
	if run.Worktree != work.Worktree || work.State == protocol.ProjectTaskWorkTodo || work.State == protocol.ProjectTaskWorkQueued {
		return nil, nil, nil
	}
	if work.State == protocol.ProjectTaskWorkNeedsInput && work.ReportTurn != nil && *work.ReportTurn == run.Turn {
		return work, nil, nil
	}
	previous := work.ReportTurn
	if previous == nil {
		previous = work.Turn
	}
	if work.State == protocol.ProjectTaskWorkSubmitted {
		if previous != nil && *previous == run.Turn {
			return work, nil, nil
		}
		followUp, err := isProjectTaskUserFollowUp(ctx, db, run, previous)
		if err != nil || !followUp {
			return nil, nil, err
		}
	}
	detail := truncateProjectTaskDetail(replyText, 64*1024)
	// A final reply after a timeout closes the conversation turn, not the
	// linked task. Preserve explicit reports above and wait for a follow-up.
	if run.LongTask && interactionExpired {
		if detail == "" {
			detail = "A question or approval timed out. Reply to continue."
		}
		return saveProjectTaskReport(ctx, db, work, run, protocol.ProjectTaskWorkNeedsInput, detail, "", now)
	}
	if detail == "" {
		detail = "Execution turn completed."
	}
	return saveProjectTaskReport(ctx, db, work, run, protocol.ProjectTaskWorkSubmitted, detail, commit, now)
}

// Only a newly admitted controller message can revise a submission. Automatic
// work, notices, and resumed runs are not a new instruction from the user.
func isProjectTaskUserFollowUp(ctx context.Context, db *sql.Conn, run protocol.ConversationRun, previous *protocol.TurnID) (bool, error) {
	if previous == nil || *previous == run.Turn || run.Continuation != nil {
		return false, nil
	}
	var followUp bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM turns t JOIN requests r ON r.id=t.request AND r.caller=t.caller
	WHERE t.id=?1 AND t.rowid>coalesce((SELECT rowid FROM turns WHERE id=?2),0)
	AND CASE WHEN json_valid(r.body) THEN json_extract(r.body,'$.plugin') IS NULL
	AND json_extract(r.body,'$.command.kind') IN ('submit_task','submit_turn','queue_turn','queue_project_task_follow_up') ELSE 0 END)`, run.Turn.String(), previous.String()).Scan(&followUp)
	return followUp, err
}
