package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func projectTaskApprovalBinding(binding *ApprovalBinding) bool {
	return binding != nil && binding.Operation != nil && (*binding.Operation == protocol.ToolOperationStartProjectTask || *binding.Operation == protocol.ToolOperationCreateProjectTodo)
}

type projectTaskApproval struct {
	Input    protocol.StartProjectTaskInput `json:"input"`
	Worktree protocol.WorktreeID            `json:"worktree,omitzero"`
}

// ApproveProjectTaskPolicy records the selected project's owner-configured
// authority on the same single-use approval as an interactive decision.
func ApproveProjectTaskPolicy(ctx context.Context, db *sql.Conn, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
	value.State = protocol.ConversationApprovalStateApproved
	value.Source = protocol.ConversationApprovalSourceProject
	return value, putApproval(ctx, db, value)
}

// PrepareProjectTaskApproval freezes the displayed request and resolves the
// selected worktree before a user can approve the operation.
func PrepareProjectTaskApproval(ctx context.Context, db *sql.Conn, approval protocol.ConversationApproval, input protocol.StartProjectTaskInput) error {
	ctx, err := projectTaskSource(ctx, db, approval.Session, approval.Turn)
	if err != nil {
		return err
	}
	if approval.Source != protocol.ConversationApprovalSourceUser || approval.State != protocol.ConversationApprovalStatePending || approval.CanRemember {
		return projectTaskDenied()
	}
	settings, err := readTurnCapture(ctx, db, approval.Turn)
	if err != nil {
		return err
	}
	if settings.Roles.GroupObserver {
		return projectTaskDenied()
	}
	if settings.Config.Mode == protocol.WorkModePlan {
		return fault(protocol.ErrorCodePermissionDenied, "planning turns cannot start project tasks")
	}
	binding, err := readApprovalBinding(ctx, db, approval.ID)
	if err != nil {
		return err
	}
	if !projectTaskApprovalBinding(binding) {
		return projectTaskDenied()
	}
	todo := *binding.Operation == protocol.ToolOperationCreateProjectTodo
	displayed, err := displayedProjectTask(ctx, db, approval)
	if err != nil {
		return err
	}
	if !sameProjectTaskInput(input, displayed) {
		return projectTaskDenied()
	}
	if err = validateProjectTaskInput(ctx, db, input, todo); err != nil {
		return err
	}
	if err = checkProjectLeadScope(ctx, db, approval.Session, input.Project); err != nil {
		return err
	}
	if input.Item != nil {
		if err = authorizeLocalBoardWrite(ctx, db, input.Project); err != nil {
			return err
		}
	}
	var worktree protocol.WorktreeID
	if input.ExecutionNode != nil {
		if todo || input.Item != nil {
			return invalid("routed starts use stable task IDs")
		}
		if _, err = ProjectMentionName(ctx, db, input.ExecutionNode, input.Project); err != nil {
			return err
		}
	} else if input.Project != (protocol.ProjectID{}) {
		worktree, err = projectTaskTarget(ctx, db, input.Project, input.Worktree)
		if err != nil {
			return err
		}
	}
	body, err := encode(projectTaskApproval{Input: displayed, Worktree: worktree})
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "UPDATE agent_approvals SET prepared=?2 WHERE id=?1", approval.ID.String(), body)
	return err
}

// projectTaskSource supplies the stored association after verifying the
// active authenticated source turn and its declaring module.
type directoryTaskSourceKey struct{}

var startProjectTaskFields = map[string]struct{}{
	"execution_node":    {},
	"task":              {},
	"item":              {},
	"revision":          {},
	"project":           {},
	"worktree":          {},
	"isolation":         {},
	"team":              {},
	"role":              {},
	"parent_task":       {},
	"source_group":      {},
	"mode":              {},
	"message":           {},
	"title":             {},
	"source_model":      {},
	"source_permission": {},
}

// NormalizeProjectTaskArguments strips optional "role:" / "team:" prefixes
// from role.id and team.id so callers forwarding board owner tokens (such as
// "role:<uuid>") decode cleanly as bare UUIDs while preserving unknown keys so
// strict tool argument validation still rejects unexpected fields.
func NormalizeProjectTaskArguments(raw json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return raw
	}
	changed := false
	for _, spec := range [2]struct{ key, prefix string }{{"role", "role:"}, {"team", "team:"}} {
		field, ok := obj[spec.key]
		if !ok {
			continue
		}
		var ref map[string]json.RawMessage
		if json.Unmarshal(field, &ref) != nil || ref == nil {
			continue
		}
		var id string
		if rawID, hasID := ref["id"]; !hasID || json.Unmarshal(rawID, &id) != nil {
			continue
		}
		if trimmed, stripped := strings.CutPrefix(strings.TrimSpace(id), spec.prefix); stripped && trimmed != "" {
			if enc, err := json.Marshal(trimmed); err == nil {
				ref["id"] = enc
				if refEnc, err := json.Marshal(ref); err == nil {
					obj[spec.key] = refEnc
					changed = true
				}
			}
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

// normalizeStoredStartProjectTaskArguments normalizes role/team prefixes and
// keeps only StartProjectTaskInput fields when re-decoding prepared approval
// arguments that may carry product-layer wrapper keys.
func normalizeStoredStartProjectTaskArguments(raw json.RawMessage) json.RawMessage {
	normalized := NormalizeProjectTaskArguments(raw)
	var obj map[string]json.RawMessage
	if json.Unmarshal(normalized, &obj) != nil || obj == nil {
		return normalized
	}
	changed := false
	for key := range obj {
		if _, known := startProjectTaskFields[key]; !known {
			delete(obj, key)
			changed = true
		}
	}
	if !changed {
		return normalized
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return normalized
	}
	return out
}

func displayedProjectTask(ctx context.Context, db *sql.Conn, approval protocol.ConversationApproval) (protocol.StartProjectTaskInput, error) {
	var input protocol.StartProjectTaskInput
	call, err := approvalRequest(ctx, db, approval)
	if err != nil {
		return input, err
	}
	if err = protocol.DecodeObject(normalizeStoredStartProjectTaskArguments(call.Arguments), &input, []string{"message"}, true); err != nil {
		return input, invalid("invalid project task arguments")
	}
	queued, err := queuedInvocationInput(ctx, db, approval.Turn)
	if err != nil {
		return input, err
	}
	if err = ResolveMentionedTaskProject(&input, queued.Message.References); err != nil {
		return input, err
	}
	if a, _ := ctx.Value(directoryTaskSourceKey{}).(*protocol.ConversationAssociation); a != nil {
		var speaker *protocol.RoleReference
		if approval.Turn != (protocol.TurnID{}) {
			captured, err := readTurnCapture(ctx, db, approval.Turn)
			if err != nil {
				return input, err
			}
			if captured.Roles.GroupObserver {
				return input, projectTaskDenied()
			}
			speaker = turnSpeakerReference(captured.Roles)
		}
		owner, err := DiscussionTurnTaskOwner(ctx, db, a, speaker, protocol.ProjectTaskOwnerSelection{Team: input.Team, Role: input.Role})
		if err != nil {
			return input, err
		}
		if owner.Human {
			return input, projectTaskDenied()
		}
		input.Team, input.Role = owner.Team, owner.Role
	}
	return input, nil
}

// ResolveMentionedTaskProject preserves the user's selected route throughout
// tool preparation and approval, even if the model supplies only a project ID.
func ResolveMentionedTaskProject(input *protocol.StartProjectTaskInput, refs []protocol.ConversationReference) error {
	var found bool
	var route *protocol.NodeID
	for _, ref := range refs {
		if ref.Target.Kind != "project_ref" {
			continue
		}
		id, ok := protocol.DataAs[protocol.ProjectID](ref.Target.Data)
		if !ok || id != input.Project {
			continue
		}
		if found && !sameTaskPointer(route, ref.Node) {
			return invalid("project mention has more than one executor")
		}
		found = true
		route = ref.Node
	}
	if input.ExecutionNode != nil && (!found || !sameTaskPointer(input.ExecutionNode, route)) {
		return projectTaskDenied()
	}
	if found {
		input.ExecutionNode = route
	}
	return nil
}

// ApprovedRoutedTaskTurn supplies the frozen source selection only after the
// desktop validates the approval for this exact dispatch.
func ApprovedRoutedTaskTurn(ctx context.Context, db *sql.Conn, source protocol.SessionID, turn protocol.TurnID, approval protocol.ApprovalID, request protocol.RequestID, input protocol.StartProjectTaskInput) (protocol.QueuedTurn, error) {
	ctx, err := projectTaskSource(ctx, db, source, turn)
	if err != nil {
		return protocol.QueuedTurn{}, err
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.QueuedTurn{}, err
	}
	if !user.Local || input.ExecutionNode == nil || input.HasSourceSettings() {
		return protocol.QueuedTurn{}, projectTaskDenied()
	}
	if _, err := approvedProjectTask(ctx, db, turn, approval, protocol.Request{ID: request}, input, protocol.ToolOperationStartProjectTask); err != nil {
		return protocol.QueuedTurn{}, err
	}
	return readTurnCapture(ctx, db, turn)
}

func checkProjectLeadScope(ctx context.Context, db *sql.Conn, session protocol.SessionID, project protocol.ProjectID) error {
	var namespace, kind, identity string
	var hasMembers bool
	err := db.QueryRowContext(ctx, `SELECT namespace,kind,identity,group_members IS NOT NULL FROM session_associations WHERE session=?1`, session.String()).Scan(&namespace, &kind, &identity, &hasMembers)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	assoc := protocol.ConversationAssociation{Namespace: namespace, Kind: kind, ID: identity}
	if hasMembers {
		assoc.Members = &protocol.GroupChatMembers{}
	}
	if leadProject, ok := assoc.ProjectLeadID(); ok && project != leadProject {
		return projectTaskDenied()
	}
	return nil
}

func sameProjectTaskInput(a, b protocol.StartProjectTaskInput) bool {
	return sameTaskPointer(a.ExecutionNode, b.ExecutionNode) && a.Project == b.Project && a.Title == b.Title && a.Message == b.Message && a.Mode == b.Mode && a.Isolation == b.Isolation && sameTaskPointer(a.Task, b.Task) &&
		sameTaskPointer(a.Item, b.Item) && sameTaskPointer(a.Revision, b.Revision) &&
		sameTaskPointer(a.Worktree, b.Worktree) && sameTaskPointer(a.Role, b.Role) &&
		sameTaskPointer(a.ParentTask, b.ParentTask) && sameTaskPointer(a.SourceGroup, b.SourceGroup) && reflect.DeepEqual(a.SourceModel, b.SourceModel) && sameTaskPointer(a.SourcePermission, b.SourcePermission) && a.SourceLongTask == b.SourceLongTask &&
		(a.Team == nil && b.Team == nil || a.Team != nil && b.Team != nil && a.Team.ID == b.Team.ID && sameTaskPointer(a.Team.Revision, b.Team.Revision))
}

// AuthorizeProjectTaskBoard confines the product's profile-local board to the
// authenticated local user and an active project. Board mutations require
// project management access; read access to a shared project is not sufficient.
func AuthorizeProjectTaskBoard(ctx context.Context, db *sql.Conn, source protocol.SessionID, turn protocol.TurnID, project protocol.ProjectID, owner *protocol.ProjectTaskOwnerSelection, requireOwner bool) (context.Context, error) {
	ctx, err := projectTaskSource(ctx, db, source, turn)
	if err != nil {
		return ctx, err
	}
	user, _ := UserFromContext(ctx)
	if !user.Local || project == (protocol.ProjectID{}) {
		return ctx, projectTaskDenied()
	}
	if err := checkProjectLeadScope(ctx, db, source, project); err != nil {
		return ctx, err
	}
	if err := checkProjectTaskProject(ctx, db, project, owner != nil); err != nil {
		return ctx, err
	}
	if owner != nil {
		turn, err := readTurnCapture(ctx, db, turn)
		if err != nil {
			return ctx, err
		}
		if turn.Config.Mode == protocol.WorkModePlan || turn.Roles.GroupObserver {
			return ctx, projectTaskDenied()
		}
		return ctx, validateProjectTaskOwner(ctx, db, *owner, requireOwner)
	}
	return ctx, nil
}

func authorizeLocalBoardWrite(ctx context.Context, db *sql.Conn, project protocol.ProjectID) error {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return err
	}
	if !user.Local || project == (protocol.ProjectID{}) {
		return projectTaskDenied()
	}
	return checkProjectTaskProject(ctx, db, project, true)
}

func checkProjectTaskProject(ctx context.Context, db *sql.Conn, project protocol.ProjectID, manage bool) error {
	if err := CheckProjectAccess(ctx, db, project, manage); err != nil {
		return err
	}
	var active bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects p WHERE p.id=?1 AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id))`, project.String()).Scan(&active); err != nil {
		return err
	}
	if !active {
		return fault(protocol.ErrorCodeNotFound, "project is unavailable")
	}
	return nil
}

type projectTaskIsolatedWorktreeKey struct{}

// ProjectTaskIsolatedWorktree identifies a freshly provisioned managed worktree
// and Git branch bound to a newly dispatched project task.
type ProjectTaskIsolatedWorktree struct {
	Source   ProjectWorktree
	Worktree protocol.Worktree
	Branch   string
}

// TaskWorktreeRequired asks the caller to prepare a checkout outside the SQL
// writer, then re-enter admission to recheck the same request and register it.
type TaskWorktreeRequired struct{ Source ProjectWorktree }

func (*TaskWorktreeRequired) Error() string { return "isolated worktree is required" }

func WithProjectTaskIsolatedWorktree(ctx context.Context, value ProjectTaskIsolatedWorktree) context.Context {
	return context.WithValue(ctx, projectTaskIsolatedWorktreeKey{}, value)
}

func projectTaskIsolatedWorktree(ctx context.Context) (ProjectTaskIsolatedWorktree, bool) {
	v, ok := ctx.Value(projectTaskIsolatedWorktreeKey{}).(ProjectTaskIsolatedWorktree)
	return v, ok
}

func TaskWorktreeRegistrationEvents(ctx context.Context, id protocol.WorktreeID, changes []protocol.Event) []protocol.Event {
	if prepared, ok := projectTaskIsolatedWorktree(ctx); ok && prepared.Worktree.ID == id && len(changes) != 0 {
		return append([]protocol.Event{{Kind: "worktree_registered", Data: prepared.Worktree}}, changes...)
	}
	return changes
}

func ProjectMainWorktreeID(ctx context.Context, db *sql.Conn, project protocol.ProjectID) (protocol.WorktreeID, error) {
	return projectTaskTarget(ctx, db, project, nil)
}

func projectTaskTarget(ctx context.Context, db *sql.Conn, project protocol.ProjectID, worktree *protocol.WorktreeID) (protocol.WorktreeID, error) {
	if err := checkProjectTaskProject(ctx, db, project, false); err != nil {
		return protocol.WorktreeID{}, err
	}
	var selected string
	if err := selectProjectWorktree(ctx, db, project, worktree).Scan(&selected); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return protocol.WorktreeID{}, fault(protocol.ErrorCodeNotFound, "worktree does not belong to the selected project")
		}
		return protocol.WorktreeID{}, err
	}
	return protocol.ParseWorktreeID(selected)
}

func approvedProjectTask(ctx context.Context, db *sql.Conn, parent protocol.TurnID, approval protocol.ApprovalID, request protocol.Request, input protocol.StartProjectTaskInput, operation protocol.ToolOperation) (*projectTaskApproval, error) {
	if err := admittedToolRequest(ctx, db, parent, approval, request); err != nil {
		return nil, err
	}
	binding, err := readApprovalBinding(ctx, db, approval)
	if err != nil {
		return nil, err
	}
	if binding == nil || binding.Operation == nil || *binding.Operation != operation || binding.Owner != (protocol.PluginReference{}) {
		return nil, projectTaskDenied()
	}
	decision, err := ReadApproval(ctx, db, approval)
	if err != nil {
		return nil, err
	}
	userOnce := decision.Source == protocol.ConversationApprovalSourceUser && !decision.CanRemember && decision.Choice != nil && decision.Choice.Kind == "once"
	standingGrant := decision.Source == protocol.ConversationApprovalSourceStandingGrant && !decision.CanRemember && decision.StandingGrant != nil
	projectPolicy := binding.ProjectTaskPolicy && binding.DiscussionProject && decision.Source == protocol.ConversationApprovalSourceProject && !decision.CanRemember
	if !userOnce && !standingGrant && !projectPolicy {
		return nil, projectTaskDenied()
	}
	var prepared []byte
	if err = db.QueryRowContext(ctx, "SELECT prepared FROM agent_approvals WHERE id=?1", approval.String()).Scan(&prepared); err != nil {
		return nil, err
	}
	var snapshot *projectTaskApproval
	if err = json.Unmarshal(prepared, &snapshot); err != nil {
		return nil, err
	}
	if snapshot == nil || !sameProjectTaskInput(snapshot.Input, input) {
		return nil, projectTaskDenied()
	}
	if a, _ := ctx.Value(directoryTaskSourceKey{}).(*protocol.ConversationAssociation); a != nil {
		displayed, err := displayedProjectTask(ctx, db, decision)
		if err != nil {
			return nil, err
		}
		if !sameProjectTaskInput(snapshot.Input, displayed) {
			return nil, projectTaskDenied()
		}
	}
	return snapshot, nil
}

// CheckProjectTaskBoardApproval binds the product board mutation to the
// exact tool arguments and request claimed by the engine.
func CheckProjectTaskBoardApproval(ctx context.Context, db *sql.Conn, turn protocol.TurnID, approval protocol.ApprovalID, request protocol.Request, create *protocol.CreateProjectTodoInput, assign *protocol.AssignProjectTaskOwnerInput) error {
	if err := admittedToolRequest(ctx, db, turn, approval, request); err != nil {
		return err
	}
	binding, err := readApprovalBinding(ctx, db, approval)
	if err != nil {
		return err
	}
	if binding == nil || !binding.ProjectTaskPolicy || !binding.DiscussionProject || binding.Operation == nil || binding.Owner != (protocol.PluginReference{}) {
		return projectTaskDenied()
	}
	decision, err := ReadApproval(ctx, db, approval)
	if err != nil {
		return err
	}
	if decision.CanRemember || !(decision.Source == protocol.ConversationApprovalSourceProject || decision.Source == protocol.ConversationApprovalSourceUser && decision.Choice != nil && decision.Choice.Kind == "once") {
		return projectTaskDenied()
	}
	call, err := approvalRequest(ctx, db, decision)
	if err != nil {
		return err
	}
	switch *binding.Operation {
	case protocol.ToolOperationCreateProjectTodo:
		var original protocol.CreateProjectTodoInput
		if create != nil && json.Unmarshal(NormalizeProjectTaskArguments(call.Arguments), &original) == nil {
			owner, err := contactApprovalOwner(ctx, db, decision.Session, decision.Turn, original.OwnerSelection())
			if err != nil {
				return err
			}
			original.Team, original.Role, original.Human = owner.Team, owner.Role, owner.Human
			if reflect.DeepEqual(&original, create) {
				return nil
			}
		}
	case protocol.ToolOperationAssignProjectTaskOwner:
		var original protocol.AssignProjectTaskOwnerInput
		if assign != nil && json.Unmarshal(NormalizeProjectTaskArguments(call.Arguments), &original) == nil && reflect.DeepEqual(&original, assign) {
			return nil
		}
	}
	return projectTaskDenied()
}

// CreateProjectTodo records the approved brief for generic native modules
// without creating a conversation, scheduling a turn, or resolving a model.
// The Code Bot records new cards on its product board instead.
func CreateProjectTodo(ctx context.Context, db *sql.Conn, source protocol.SessionID, parent protocol.TurnID, approval protocol.ApprovalID, requestID protocol.RequestID, input protocol.StartProjectTaskInput, now time.Time) (protocol.ProjectTaskWork, []protocol.Event, error) {
	ctx, err := projectTaskSource(ctx, db, source, parent)
	if err != nil {
		return protocol.ProjectTaskWork{}, nil, err
	}
	snapshot, err := approvedProjectTask(ctx, db, parent, approval, protocol.Request{ID: requestID}, input, protocol.ToolOperationCreateProjectTodo)
	if err != nil {
		return protocol.ProjectTaskWork{}, nil, err
	}
	if input.Task == nil {
		input.Task = &requestID
	}
	owner, work, create, err := projectTaskWorkRecord(ctx, db, *input.Task, input, &snapshot.Worktree, &source, &parent, true, now)
	if err == nil && create {
		err = saveProjectTaskWork(ctx, db, owner, input, work)
		return work, []protocol.Event{projectTaskWorkChanged(work.ID)}, err
	}
	return work, nil, err
}

type longTaskDispatchKey struct{}

// WithLongTaskDispatch marks the executor's first input only. Do not carry
// discussion options, model overrides or permissions through this setting.
func WithLongTaskDispatch(ctx context.Context) context.Context {
	return context.WithValue(ctx, longTaskDispatchKey{}, true)
}

// StartProjectTask admits a normal project conversation and its first turn in
// the caller's write transaction. The claimed approval supplies the request ID.
func StartProjectTask(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, source protocol.SessionID, parent protocol.TurnID, approval protocol.ApprovalID, requestID protocol.RequestID, input protocol.StartProjectTaskInput) (protocol.ProjectTaskProgress, []protocol.Event, error) {
	return StartProjectTaskBound(ctx, db, node, profile, source, parent, approval, requestID, input, nil)
}

// StartProjectTaskBound is StartProjectTask with an optional board resolver
// invoked only for newly admitted starts (never on idempotent admission
// replays) to validate a board card and supply any already-reserved work ID.
func StartProjectTaskBound(ctx context.Context, db *sql.Conn, node protocol.NodeID, profile string, source protocol.SessionID, parent protocol.TurnID, approval protocol.ApprovalID, requestID protocol.RequestID, input protocol.StartProjectTaskInput, resolveBound func() (protocol.RequestID, error)) (protocol.ProjectTaskProgress, []protocol.Event, error) {
	var result protocol.ProjectTaskProgress
	ctx, err := projectTaskSource(ctx, db, source, parent)
	if err != nil {
		return result, nil, err
	}
	draft := protocol.DefaultConversationStart()
	draft.Project, draft.Worktree, draft.Title, draft.Message.Text = &input.Project, input.Worktree, input.Title, input.Message
	draft.Message.LongTask, _ = ctx.Value(longTaskDispatchKey{}).(bool)
	if err = validateAgentInput(draft.Message); err != nil {
		return result, nil, err
	}
	// Use the ordinary queued-input envelope. Only this path writes the
	// private origin record, and no model-facing input can set its provenance.
	request := protocol.NewRequest(node, protocol.Command{Kind: "start_session", Data: &draft})
	request.ID = requestID
	snapshot, err := approvedProjectTask(ctx, db, parent, approval, request, input, protocol.ToolOperationStartProjectTask)
	if err != nil {
		return result, nil, err
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return result, nil, err
	}
	var caller protocol.NodeID
	var callerBytes []byte
	if err = db.QueryRowContext(ctx, "SELECT caller FROM turns WHERE id=?1", parent.String()).Scan(&callerBytes); err != nil {
		return result, nil, err
	}
	if len(callerBytes) != len(caller) {
		return result, nil, invalid("invalid caller identity")
	}
	copy(caller[:], callerBytes)
	previous, err := admission.Admit(ctx, db, caller, request, encoded)
	if err != nil {
		return result, nil, err
	}
	if previous != nil {
		if previous.Fault != nil {
			return result, nil, previous.Fault
		}
		queued, ok := previous.Output.Data.(*protocol.QueuedTurn)
		if !ok {
			return result, nil, projectTaskDenied()
		}
		result, err = projectTaskProgress(ctx, db, source, queued.Session, nil)
		return result, nil, err
	}
	if input.Item != nil {
		if err = authorizeLocalBoardWrite(ctx, db, input.Project); err != nil {
			return result, nil, err
		}
	}
	var boundTask protocol.RequestID
	if resolveBound != nil {
		boundTask, err = resolveBound()
		if err != nil {
			return result, nil, err
		}
	}
	if input.Task != nil && boundTask != (protocol.RequestID{}) && *input.Task != boundTask {
		return result, nil, fault(protocol.ErrorCodeConflict, "task ID does not match the board card")
	}
	if input.Task == nil {
		if boundTask != (protocol.RequestID{}) {
			id := boundTask
			input.Task = &id
		} else {
			input.Task = &requestID
		}
	}
	owner, work, start, err := projectTaskWorkRecord(ctx, db, *input.Task, input, &snapshot.Worktree, &source, &parent, false, time.Now())
	if err != nil {
		return result, nil, err
	}
	if !start {
		queued, err := readTurnCapture(ctx, db, *work.Turn)
		if err != nil {
			return result, nil, err
		}
		if err = admission.Complete(ctx, db, caller, request.ID, link.Response{Output: protocol.Output{Kind: "queued_turn", Data: queued}}); err != nil {
			return result, nil, err
		}
		result, err = projectTaskProgress(ctx, db, source, *work.Session, nil)
		return result, nil, err
	}
	if input.Item != nil && resolveBound != nil {
		work.BoardItem, work.BoardRevision = *input.Item, *input.Revision
	}
	settings, err := readTurnSettings(ctx, db, parent)
	if err != nil {
		return result, nil, err
	}
	config := settings.turn.Config
	if config.Mode == protocol.WorkModePlan {
		return result, nil, projectTaskDenied()
	}
	config = projectWorkConfig(config)
	if perm := ProjectExecutorPermission(ctx); perm != nil {
		config.Permission = *perm
	}
	workCtx := ctx
	if strings.TrimSpace(input.Mode) != "" {
		explicitMode, explicitOpts, merr := resolveProjectTaskMode(ctx, db, input.Mode)
		if merr != nil {
			return result, nil, merr
		}
		config.Mode = explicitMode
		if len(explicitOpts) > 0 {
			config.Options = explicitOpts
		}
		workCtx = WithProjectExecutorMode(workCtx, explicitMode, explicitOpts)
	}
	sourceSession, err := ReadSession(ctx, db, source)
	if err != nil {
		return result, nil, err
	}
	if strings.TrimSpace(input.Mode) == "" && sourceSession.IsSailryBotDiscussion() {
		// The discussion mode controls only the source turn. Preserve the
		// saved mode at that turn's revision for an independent executor that
		// falls back to the source configuration; never re-read current mode.
		var mode string
		if err = db.QueryRowContext(ctx, `SELECT json_extract(config,'$.mode') FROM session_revisions WHERE session=?1 AND revision=?2`,
			source.String(), settings.turn.Revision).Scan(&mode); err != nil {
			return result, nil, err
		}
		if mode != string(protocol.WorkModePlan) {
			config.Mode = protocol.WorkMode(mode)
		}
	}
	modelOnlyBot := sourceSession.Association != nil && sourceSession.Roles.Execution == protocol.ConversationExecutionModel
	if input.Team != nil || input.Role != nil || modelOnlyBot {
		if input.Role != nil && sourceSession.Roles.Team != nil && work.SourceGroup == nil {
			groupID := sourceSession.Roles.Team.ID
			work.SourceGroup = &groupID
		}
		// Keep the source Bot/Group conversation's working model as fallback
		// when the target role/team has no dedicated model and Node defaults
		// are unset; a role's or group's bound model still wins inside
		// startProjectWorkConfig.
		fallback := &config
		queued, events, err := queueProjectTaskWork(workCtx, db, node, profile, caller, request, fallback, &work)
		if err != nil {
			return result, nil, err
		}
		if err = saveProjectTaskWork(ctx, db, owner, input, work); err != nil {
			return result, nil, err
		}
		if err = admission.Complete(ctx, db, caller, request.ID, link.Response{Output: protocol.Output{Kind: "queued_turn", Data: queued}}); err != nil {
			return result, nil, err
		}
		result, err = projectTaskProgress(ctx, db, source, queued.Session, nil)
		return result, events, err
	}
	// Keep the actual provider and model already frozen on the source turn;
	// do not resolve the current default, team lead, or latest role revisions.
	var provider *protocol.ConversationProvider
	if err = json.Unmarshal(settings.provider, &provider); err != nil {
		return result, nil, err
	}
	if provider == nil || provider.ID != config.Provider || !provider.Enabled {
		return result, nil, fault(protocol.ErrorCodeNotConfigured, "source turn has no usable captured model")
	}
	credential := config.Credential
	if credential == nil {
		credential = provider.Credential
	}
	if credential != nil && credential.Node != node {
		return result, nil, fault(protocol.ErrorCodeNotConfigured, "project tasks require a model channel configured on this Node")
	}
	roles := settings.turn.Roles
	roles.ReplySpeaker = "" // The new prompt is not an addressed team message.
	roles.GroupReplyTo, roles.GroupObserver = nil, false
	sessionInput := protocol.CommandCreateSessionPayload{Project: draft.Project, Worktree: &work.Worktree}
	output, _, err := insertProfiledSession(ctx, db, node, profile, sessionInput, config, nil, &roles)
	if err != nil {
		return result, nil, err
	}
	session := output.Data.(protocol.Session)
	if draft.Title != "" {
		output, _, err = renameSession(ctx, db, protocol.CommandRenameSessionPayload{Session: session.ID, ExpectedRevision: session.Revision, Title: draft.Title})
		if err != nil {
			return result, nil, err
		}
		session = output.Data.(protocol.Session)
	}
	settings.turn.Config, settings.turn.Revision, settings.turn.Roles = config, session.Revision, roles
	settings.turn.Kind, settings.configOverride = protocol.ConversationRunKindTask, nil
	if sourceSession.IsSailryBotDiscussion() {
		settings.hooks, err = captureHooks(ctx, db)
		if err != nil {
			return result, nil, err
		}
	}
	settings.turn.Plugins, err = captureTurnPlugins(ctx, db, nil)
	if err != nil {
		return result, nil, err
	}
	queued, err := insertAgentTurn(ctx, db, caller, request, session, settings, true)
	if err != nil {
		return result, nil, err
	}
	work.Session, work.Turn, work.State = &queued.Session, &queued.ID, protocol.ProjectTaskWorkQueued
	recordProjectTaskExecutor(&work, queued.Roles)
	if err = saveProjectTaskWork(ctx, db, owner, input, work); err != nil {
		return result, nil, err
	}
	if err = admission.Complete(ctx, db, caller, request.ID, link.Response{Output: protocol.Output{Kind: "queued_turn", Data: queued}}); err != nil {
		return result, nil, err
	}
	session, err = ReadSession(ctx, db, session.ID)
	if err != nil {
		return result, nil, err
	}
	origin := parent
	if work.SourceTurn != nil {
		origin = *work.SourceTurn
	}
	result = protocol.ProjectTaskProgress{
		Session: session.ID, Turn: queued.ID, Project: input.Project, Worktree: session.Worktree,
		Branch: work.Branch, ManagedWorktree: work.ManagedWorktree,
		Source: source, SourceTurn: origin, Status: protocol.ConversationStatusQueued, Title: session.Activity.Title, Work: &work,
	}
	session.ProjectTask = nil // Project events attach the origin only for the recipient who owns it.
	return result, []protocol.Event{{Kind: "task_started", Data: protocol.EventTaskStartedPayload{Session: &session, Turn: queued}}, projectTaskWorkChanged(work.ID)}, nil
}

func ReadProjectTask(ctx context.Context, db *sql.Conn, source protocol.SessionID, current protocol.TurnID, target protocol.SessionID) (protocol.ProjectTaskProgress, error) {
	ctx, err := projectTaskSource(ctx, db, source, current)
	if err != nil {
		return protocol.ProjectTaskProgress{}, err
	}
	return projectTaskProgress(ctx, db, source, target, nil)
}

// ReadProjectTaskWork is the stable-ID view of work created by this discussion.
func ReadProjectTaskWork(ctx context.Context, db *sql.Conn, source protocol.SessionID, current protocol.TurnID, input protocol.ReadProjectTaskInput) (any, error) {
	ctx, err := projectTaskSource(ctx, db, source, current)
	if err != nil {
		return nil, err
	}
	page, err := ListProjectTaskWork(ctx, db, protocol.ListProjectTaskWorkInput{Task: input.Task, Before: input.Before, Limit: input.Limit}, &source)
	if err != nil || input.Task == nil {
		return page, err
	}
	if len(page.Tasks) == 0 {
		return nil, projectTaskDenied()
	}
	return page.Tasks[0], nil
}

func projectTaskPageBounds(requestedLimit *uint16, requestedBefore *string) (uint16, int64, error) {
	limit := uint16(20)
	if requestedLimit != nil {
		limit = *requestedLimit
	}
	if limit == 0 || limit > 50 {
		return 0, 0, invalid("project task list limit is invalid")
	}
	upper := int64(math.MaxInt64)
	if requestedBefore != nil {
		before, err := strconv.ParseInt(*requestedBefore, 10, 64)
		if err != nil || before < 1 || strconv.FormatInt(before, 10) != *requestedBefore {
			return 0, 0, invalid("project task list cursor is invalid")
		}
		upper = before - 1
	}
	return limit, upper, nil
}

func projectTaskCursor(last int64) *string {
	cursor := strconv.FormatInt(last, 10)
	return &cursor
}

// ListProjectTasks pages the persisted receipts, independent of request-ledger
// retention or which source turn is currently running.
func ListProjectTasks(ctx context.Context, db *sql.Conn, source protocol.SessionID, current protocol.TurnID, input protocol.ReadProjectTaskInput) (protocol.ProjectTaskPage, error) {
	page := protocol.ProjectTaskPage{Tasks: []protocol.ProjectTaskProgress{}}
	limit, upper, err := projectTaskPageBounds(input.Limit, input.Before)
	if err != nil {
		return page, err
	}
	ctx, err = projectTaskSource(ctx, db, source, current)
	if err != nil {
		return page, err
	}
	user, _ := UserFromContext(ctx)
	rows, err := db.QueryContext(ctx, projectTaskRows+` AND s.rowid<=?3 ORDER BY s.rowid DESC LIMIT ?4`,
		source.String(), user.ID.String(), upper, int(limit)+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	var last int64
	for rows.Next() {
		if len(page.Tasks) == int(limit) {
			page.NextBefore = projectTaskCursor(last)
			break
		}
		progress, order, err := scanProjectTask(rows, source)
		if err != nil {
			return page, err
		}
		last = order
		page.Tasks = append(page.Tasks, progress)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return page, err
	}
	for i := range page.Tasks {
		page.Tasks[i].Work, err = readProjectTaskWorkForSession(ctx, db, user.ID, page.Tasks[i].Session)
		if err != nil {
			return page, err
		}
		if page.Tasks[i].Title == "" {
			title, err := activityTitle(ctx, db, page.Tasks[i].Session)
			if err != nil {
				return page, err
			}
			page.Tasks[i].Title = shortTitle(title)
		}
	}
	return page, nil
}

func projectTaskSource(ctx context.Context, db *sql.Conn, session protocol.SessionID, turn protocol.TurnID) (context.Context, error) {
	if _, ok := UserFromContext(ctx); !ok {
		return ctx, projectTaskDenied()
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return ctx, err
	}
	run, err := activeAgentRun(ctx, db, turn)
	if err != nil {
		return ctx, err
	}
	if run.Session != session || run.Kind != protocol.ConversationRunKindTask {
		return ctx, projectTaskDenied()
	}
	var active bool
	if err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions s JOIN conversation_turns h ON h.session=s.id
	WHERE s.id=?1 AND h.turn=?2 AND s.owner=?3 AND s.state='active' AND NOT EXISTS(SELECT 1 FROM agent_delegations WHERE turn=h.turn))`,
		session.String(), turn.String(), user.ID.String()).Scan(&active); err != nil {
		return ctx, err
	}
	if !active {
		return ctx, projectTaskDenied()
	}
	var a protocol.ConversationAssociation
	err = db.QueryRowContext(ctx, `SELECT namespace,kind,identity,directory FROM session_associations WHERE session=?1 AND directory!=''`, session.String()).Scan(&a.Namespace, &a.Kind, &a.ID, &a.Directory)
	if err == nil {
		if _, err := directoryRule(ctx, &a); err != nil {
			return ctx, err
		}
		ctx = context.WithValue(ctx, directoryTaskSourceKey{}, &a)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return ctx, err
	}
	if err = CheckSessionAccess(ctx, db, session); err != nil {
		return ctx, err
	}
	original, err := OriginalTurnUser(ctx, db, turn)
	if err != nil {
		return ctx, err
	}
	actor, err := ResolveUser(ctx, db, original.ID)
	if err != nil {
		return ctx, err
	}
	if actor.ID != user.ID {
		return ctx, projectTaskDenied()
	}
	return WithCapturedUser(WithUser(ctx, user), original.ID), nil
}

// Shared-project access is not task authority. Require both the exact source
// conversation and the task's owner before reading any progress.
// sessionAccessPredicate uses the same owner argument (?2).
const projectTaskRows = `SELECT s.id,s.rowid,task.turn,task.source_turn,s.project,a.body,
	coalesce(json_extract(title.body,'$'),''),coalesce(q.paused,0) AND json_extract(a.body,'$.status')='queued'
	FROM turns origin JOIN project_tasks task ON task.source_turn=origin.id
	JOIN sessions s ON s.id=task.session JOIN projects p ON p.id=s.project
	JOIN agent_runs a ON a.turn=task.turn
	LEFT JOIN agent_state title ON title.owner=s.id AND title.key='` + sessionTitleKey + `'
	LEFT JOIN agent_queues q ON q.session=s.id
	WHERE origin.session=?1 AND s.owner=?2 AND s.state!='removed'
	AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id) AND ` + sessionAccessPredicate

func projectTaskProgress(ctx context.Context, db *sql.Conn, source, session protocol.SessionID, parent *protocol.TurnID) (protocol.ProjectTaskProgress, error) {
	user, _ := UserFromContext(ctx) // projectTaskSource refreshed the actor.
	var sourceTurn any
	if parent != nil {
		sourceTurn = parent.String()
	}
	row := db.QueryRowContext(ctx, projectTaskRows+` AND s.id=?3 AND (?4 IS NULL OR origin.id=?4)`,
		source.String(), user.ID.String(), session.String(), sourceTurn)
	result, _, err := scanProjectTask(row, source)
	if errors.Is(err, sql.ErrNoRows) {
		return result, projectTaskDenied()
	}
	if err != nil {
		return result, err
	}
	if result.Title == "" {
		title, err := activityTitle(ctx, db, session)
		if err != nil {
			return result, err
		}
		result.Title = shortTitle(title)
	}
	result.Work, err = readProjectTaskWorkForSession(ctx, db, user.ID, session)
	if err != nil {
		return result, err
	}
	if result.Work != nil {
		result.Branch = result.Work.Branch
		result.ManagedWorktree = result.Work.ManagedWorktree
	}
	// Reuse the bounded public reply projection, excluding hidden messages,
	// thinking, tool outputs and later turns of the target conversation.
	reply, err := readReferenceOverviewReply(ctx, db, session, result.Turn)
	if reply != nil {
		result.Reply = reply.Text
	}
	return result, err
}

func scanProjectTask(row interface{ Scan(...any) error }, source protocol.SessionID) (protocol.ProjectTaskProgress, int64, error) {
	result := protocol.ProjectTaskProgress{Source: source}
	var session, turn, origin, project, title string
	var order int64
	var body []byte
	if err := row.Scan(&session, &order, &turn, &origin, &project, &body, &title, &result.Paused); err != nil {
		return result, order, err
	}
	var err error
	if result.Session, err = protocol.ParseSessionID(session); err != nil {
		return result, order, err
	}
	if result.Turn, err = protocol.ParseTurnID(turn); err != nil {
		return result, order, err
	}
	if result.SourceTurn, err = protocol.ParseTurnID(origin); err != nil {
		return result, order, err
	}
	if result.Project, err = protocol.ParseProjectID(project); err != nil {
		return result, order, err
	}
	var run protocol.ConversationRun
	if err = json.Unmarshal(body, &run); err != nil {
		return result, order, err
	}
	result.Status, result.Worktree, result.Title = run.Status, run.Worktree, shortTitle(title)
	if run.Error != nil {
		result.Error = &protocol.Fault{Code: run.Error.Code, Message: run.Error.Message}
	}
	return result, order, nil
}

func projectTaskDenied() error {
	return fault(protocol.ErrorCodePermissionDenied, "project task is unavailable to this conversation and owner")
}
