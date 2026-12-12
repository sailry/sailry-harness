package protocol

import (
	"encoding/json"
	"strings"
)

// StartProjectTaskInput identifies the work and an optional, revision-bound recipient.
// Controllers supply a stable Task ID. A Bot may omit it when dispatching new work;
// the Node then uses the ID of the approved request. A Node todo created by a
// generic native module may also use this input without a project.
type StartProjectTaskInput struct {
	ExecutionNode *NodeID        `json:"execution_node,omitempty"`
	Task          *RequestID     `json:"task,omitempty"`
	Item          *uint64        `json:"item,omitempty"`
	Revision      *uint64        `json:"revision,omitempty"`
	Project       ProjectID      `json:"project,omitzero"`
	Worktree      *WorktreeID    `json:"worktree,omitempty"`
	Isolation     string         `json:"isolation,omitempty"`
	Team          *TeamSelection `json:"team,omitempty"`
	Role          *RoleReference `json:"role,omitempty"`
	ParentTask    *RequestID     `json:"parent_task,omitempty"`
	SourceGroup   *TeamID        `json:"source_group,omitempty"`
	Mode          string         `json:"mode,omitempty"`
	Message       string         `json:"message"`
	Title         string         `json:"title,omitempty"`
	// SourceModel is the paired desktop's captured turn selection, used only
	// when the executor has no effective model for this work.
	SourceModel *RoleModel `json:"source_model,omitempty"`
	// SourcePermission is the execution policy selected by the paired desktop
	// for this task, independently of the dispatching conversation's permission.
	SourcePermission *Permission `json:"source_permission,omitempty"`
	// SourceLongTask is captured by the dispatcher, never chosen by a tool.
	SourceLongTask bool `json:"source_long_task,omitempty"`
}

// HasSourceSettings reports whether this dispatch carries desktop-authorized settings.
func (input StartProjectTaskInput) HasSourceSettings() bool {
	return input.SourceModel != nil || input.SourcePermission != nil || input.SourceLongTask
}

// RequestsIsolatedWorktree makes the selected worktree the source for a new checkout.
func (input StartProjectTaskInput) RequestsIsolatedWorktree() bool {
	return strings.EqualFold(strings.TrimSpace(input.Isolation), "worktree")
}

func (value *StartProjectTaskInput) UnmarshalJSON(data []byte) error { return Decode(data, value) }

func (value *StartProjectTaskInput) DecodeJSON(decoder *Decoder) error {
	type plain StartProjectTaskInput
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"message"}, true); err != nil {
		return err
	}
	*value = StartProjectTaskInput(decoded)
	return nil
}

// ProjectTaskOwnerSelection identifies a card's primary owner, not an executor.
// Human denotes the local user. Team and role references are revision-bound.
type ProjectTaskOwnerSelection struct {
	Team  *TeamSelection `json:"team,omitempty"`
	Role  *RoleReference `json:"role,omitempty"`
	Human bool           `json:"human,omitempty"`
}

// CreateProjectTodoInput records a card in a specific project without starting work.
type CreateProjectTodoInput struct {
	Project            ProjectID      `json:"project"`
	Title              string         `json:"title"`
	Message            string         `json:"message"`
	AcceptanceCriteria []string       `json:"acceptance_criteria,omitempty"`
	Team               *TeamSelection `json:"team,omitempty"`
	Role               *RoleReference `json:"role,omitempty"`
	Human              bool           `json:"human,omitempty"`
}

func (input CreateProjectTodoInput) OwnerSelection() ProjectTaskOwnerSelection {
	return ProjectTaskOwnerSelection{Team: input.Team, Role: input.Role, Human: input.Human}
}

// AssignProjectTaskOwnerInput changes just the owner of an existing card.
type AssignProjectTaskOwnerInput struct {
	Project  ProjectID      `json:"project"`
	Item     uint64         `json:"item"`
	Revision uint64         `json:"revision"`
	Team     *TeamSelection `json:"team,omitempty"`
	Role     *RoleReference `json:"role,omitempty"`
	Human    bool           `json:"human,omitempty"`
}

func (input AssignProjectTaskOwnerInput) OwnerSelection() ProjectTaskOwnerSelection {
	return ProjectTaskOwnerSelection{Team: input.Team, Role: input.Role, Human: input.Human}
}

type ProjectTaskWorkState string

const (
	ProjectTaskWorkTodo       ProjectTaskWorkState = "todo"
	ProjectTaskWorkQueued     ProjectTaskWorkState = "queued"
	ProjectTaskWorkInProgress ProjectTaskWorkState = "in_progress"
	ProjectTaskWorkNeedsInput ProjectTaskWorkState = "needs_input"
	ProjectTaskWorkSubmitted  ProjectTaskWorkState = "submitted"
	ProjectTaskWorkFailed     ProjectTaskWorkState = "failed"
)

func (value ProjectTaskWorkState) Valid() bool {
	switch value {
	case ProjectTaskWorkTodo, ProjectTaskWorkQueued, ProjectTaskWorkInProgress,
		ProjectTaskWorkNeedsInput, ProjectTaskWorkSubmitted, ProjectTaskWorkFailed:
		return true
	default:
		return false
	}
}

func (value ProjectTaskWorkState) MarshalJSON() ([]byte, error) { return marshalEnum(value) }

func (value *ProjectTaskWorkState) UnmarshalJSON(data []byte) error {
	return DecodeValue(data, value)
}

func (value *ProjectTaskWorkState) DecodeJSON(decoder *Decoder) error {
	decoded, err := decoder.String()
	if err != nil {
		return err
	}
	state := ProjectTaskWorkState(decoded)
	if state.Valid() {
		*value = state
		return nil
	}
	return settleEnum(decoder.tolerance, value, decoded)
}

func (value ProjectTaskWorkState) MarshalText() ([]byte, error) {
	if _, err := value.MarshalJSON(); err != nil {
		return nil, err
	}
	return []byte(value), nil
}

func (value *ProjectTaskWorkState) UnmarshalText(data []byte) error {
	encoded, err := json.Marshal(string(data))
	if err != nil {
		return err
	}
	return value.UnmarshalJSON(encoded)
}

// ProjectTaskWork is the Node-owned execution record. Its work state is not the
// outcome of a conversation turn. Submitted work still needs acceptance.
type ProjectTaskWork struct {
	ExecutionNode   *NodeID    `json:"execution_node,omitempty"`
	ExecutionName   string     `json:"execution_name,omitempty"`
	ID              RequestID  `json:"id"`
	Project         ProjectID  `json:"project,omitzero"`
	Worktree        WorktreeID `json:"worktree,omitzero"`
	Branch          string     `json:"branch,omitempty"`
	ManagedWorktree bool       `json:"managed_worktree,omitempty"`
	// A bound start retains the board coordinates approved before admission,
	// so the board can attach the receipt after a process restart.
	BoardItem     uint64         `json:"board_item,omitempty"`
	BoardRevision uint64         `json:"board_revision,omitempty"`
	Team          *TeamSelection `json:"team,omitempty"`
	Role          *RoleReference `json:"role,omitempty"`
	// ModelExecutor identifies real model-led work without a named team or role.
	// It is never set on unstarted todos.
	ModelExecutor bool                 `json:"model_executor,omitempty"`
	Title         string               `json:"title"`
	Message       string               `json:"message"`
	Source        *SessionID           `json:"source_session,omitempty"`
	SourceTurn    *TurnID              `json:"source_turn,omitempty"`
	SourceGroup   *TeamID              `json:"source_group,omitempty"`
	ParentTask    *RequestID           `json:"parent_task,omitempty"`
	Session       *SessionID           `json:"session,omitempty"`
	Turn          *TurnID              `json:"turn,omitempty"`
	State         ProjectTaskWorkState `json:"state"`
	Detail        string               `json:"detail,omitempty"`
	// DeliveryCommit is the clean managed branch tip captured by the executor
	// for this submission. Older receipts can omit it.
	DeliveryCommit string `json:"delivery_commit,omitempty"`
	// ReportTurn and its actual start time describe the latest report, not the
	// initial dispatch. A delivery may be revised in a later user turn.
	ReportTurn          *TurnID `json:"report_turn,omitempty"`
	ReportTurnStartedAt int64   `json:"report_turn_started_at,omitempty"`
	// FollowUpRevision is the submitted delivery the reporting turn was
	// admitted to revise. An independent controller message carries zero.
	FollowUpRevision uint64 `json:"follow_up_revision,omitempty"`
	Revision         uint64 `json:"revision"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
}

func (value *ProjectTaskWork) UnmarshalJSON(data []byte) error { return Decode(data, value) }

func (value *ProjectTaskWork) DecodeJSON(decoder *Decoder) error {
	type plain ProjectTaskWork
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"id", "title", "message", "state", "revision", "created_at", "updated_at"}, true); err != nil {
		return err
	}
	*value = ProjectTaskWork(decoded)
	return nil
}

type ListProjectTaskWorkInput struct {
	AfterEvent *uint64    `json:"after_event,omitempty"`
	Task       *RequestID `json:"task,omitempty"`
	Project    *ProjectID `json:"project,omitempty"`
	Before     *string    `json:"before,omitempty"`
	Limit      *uint16    `json:"limit,omitempty"`
}

func (value *ListProjectTaskWorkInput) UnmarshalJSON(data []byte) error { return Decode(data, value) }

func (value *ListProjectTaskWorkInput) DecodeJSON(decoder *Decoder) error {
	type plain ListProjectTaskWorkInput
	decoded := plain{}
	if err := decoder.Object(&decoded, nil, true); err != nil {
		return err
	}
	*value = ListProjectTaskWorkInput(decoded)
	return nil
}

type ProjectTaskWorkPage struct {
	ThroughEvent *uint64           `json:"through_event,omitempty"`
	Tasks        []ProjectTaskWork `json:"tasks"`
	NextBefore   *string           `json:"next_before"`
}

func (value *ProjectTaskWorkPage) UnmarshalJSON(data []byte) error { return Decode(data, value) }

func (value *ProjectTaskWorkPage) DecodeJSON(decoder *Decoder) error {
	type plain ProjectTaskWorkPage
	decoded := plain{Tasks: []ProjectTaskWork{}}
	if err := decoder.Object(&decoded, []string{"tasks"}, true); err != nil {
		return err
	}
	decoded.Tasks = normalizeCollections(decoded.Tasks)
	*value = ProjectTaskWorkPage(decoded)
	return nil
}

func (value ProjectTaskWorkPage) MarshalJSON() ([]byte, error) {
	type plain ProjectTaskWorkPage
	encoded := plain(value)
	encoded.Tasks = normalizeCollections(encoded.Tasks)
	return json.Marshal(encoded)
}

type EventProjectTaskWorkChangedPayload struct {
	Task RequestID `json:"task,omitzero"`
}

func (value *EventProjectTaskWorkChangedPayload) UnmarshalJSON(data []byte) error {
	return Decode(data, value)
}

func (value *EventProjectTaskWorkChangedPayload) DecodeJSON(decoder *Decoder) error {
	type plain EventProjectTaskWorkChangedPayload
	decoded := plain{}
	if err := decoder.Object(&decoded, nil, true); err != nil {
		return err
	}
	*value = EventProjectTaskWorkChangedPayload(decoded)
	return nil
}

type ReportProjectTaskInput struct {
	State  ProjectTaskWorkState `json:"state"`
	Detail string               `json:"detail"`
}

type StopProjectTaskInput struct {
	Task    RequestID `json:"task"`
	Session SessionID `json:"session"`
}

type ReadProjectTaskInput struct {
	Session *SessionID `json:"session,omitempty"`
	Task    *RequestID `json:"task,omitempty"`
	Work    bool       `json:"work,omitempty"`
	Project *ProjectID `json:"project,omitempty"`
	Item    *uint64    `json:"item,omitempty"`
	Before  *string    `json:"before,omitempty"`
	Limit   *uint16    `json:"limit,omitempty"`
}

// ProjectTaskProgress describes the founding turn of an independently queued
// project conversation. It does not expose the conversation's full history.
type ProjectTaskProgress struct {
	Session         SessionID          `json:"session"`
	Turn            TurnID             `json:"turn"`
	Project         ProjectID          `json:"project"`
	Worktree        WorktreeID         `json:"worktree"`
	Branch          string             `json:"branch,omitempty"`
	ManagedWorktree bool               `json:"managed_worktree,omitempty"`
	Source          SessionID          `json:"source_session"`
	SourceTurn      TurnID             `json:"source_turn"`
	Status          ConversationStatus `json:"status"`
	Paused          bool               `json:"paused,omitempty"`
	Title           string             `json:"title,omitempty"`
	Item            uint64             `json:"item,omitempty"`
	Error           *Fault             `json:"error,omitempty"`
	Reply           string             `json:"reply,omitempty"`
	Work            *ProjectTaskWork   `json:"work,omitempty"`
}

// ProjectTaskPage lists receipts newest first; use NextBefore with the same
// tool to continue. Individual reads also include the most recent public reply.
type ProjectTaskPage struct {
	Tasks      []ProjectTaskProgress `json:"tasks"`
	NextBefore *string               `json:"next_before"`
}

func (value *ProjectTaskPage) UnmarshalJSON(data []byte) error { return Decode(data, value) }

func (value *ProjectTaskPage) DecodeJSON(decoder *Decoder) error {
	type plain ProjectTaskPage
	decoded := plain{Tasks: []ProjectTaskProgress{}}
	if err := decoder.Object(&decoded, []string{"tasks"}, true); err != nil {
		return err
	}
	decoded.Tasks = normalizeCollections(decoded.Tasks)
	*value = ProjectTaskPage(decoded)
	return nil
}

func (value ProjectTaskPage) MarshalJSON() ([]byte, error) {
	type plain ProjectTaskPage
	encoded := plain(value)
	encoded.Tasks = normalizeCollections(encoded.Tasks)
	return json.Marshal(encoded)
}

// ProjectTaskProposal is the owner-visible summary of one pending project task approval.
type ProjectTaskProposal struct {
	Project   ProjectID  `json:"project"`
	Session   SessionID  `json:"session"`
	Approval  ApprovalID `json:"approval"`
	Title     string     `json:"title"`
	CreatedAt int64      `json:"created_at"`
}
