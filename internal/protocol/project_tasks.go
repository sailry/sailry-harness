package protocol

// StartProjectTaskInput identifies the work and an optional, revision-bound recipient.
// Controllers supply a stable Task ID. A Bot may omit it when dispatching new work;
// the Node then uses the ID of the approved request. A Node todo created by a
// generic native module may also use this input without a project.
type StartProjectTaskInput struct {
	Task     *RequestID     `json:"task,omitempty"`
	Project  ProjectID      `json:"project,omitzero"`
	Worktree *WorktreeID    `json:"worktree,omitempty"`
	Team     *TeamSelection `json:"team,omitempty"`
	Role     *RoleReference `json:"role,omitempty"`
	Message  string         `json:"message"`
	Title    string         `json:"title,omitempty"`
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
	AcceptanceCriteria string         `json:"acceptance_criteria,omitempty"`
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
)

// ProjectTaskWork is the Node-owned execution record. Its work state is not the
// outcome of a conversation turn. Submitted work still needs acceptance.
type ProjectTaskWork struct {
	ID       RequestID      `json:"id"`
	Project  ProjectID      `json:"project,omitzero"`
	Worktree WorktreeID     `json:"worktree,omitzero"`
	Team     *TeamSelection `json:"team,omitempty"`
	Role     *RoleReference `json:"role,omitempty"`
	// ModelExecutor identifies real model-led work without a named team or role.
	// It is never set on unstarted todos.
	ModelExecutor bool                 `json:"model_executor,omitempty"`
	Title         string               `json:"title"`
	Message       string               `json:"message"`
	Source        *SessionID           `json:"source_session,omitempty"`
	SourceTurn    *TurnID              `json:"source_turn,omitempty"`
	Session       *SessionID           `json:"session,omitempty"`
	Turn          *TurnID              `json:"turn,omitempty"`
	State         ProjectTaskWorkState `json:"state"`
	Detail        string               `json:"detail,omitempty"`
	// ReportTurn and its actual start time describe the latest report, not the
	// initial dispatch. A delivery may be revised in a later user turn.
	ReportTurn          *TurnID `json:"report_turn,omitempty"`
	ReportTurnStartedAt int64   `json:"report_turn_started_at,omitempty"`
	Revision            uint64  `json:"revision"`
	CreatedAt           int64   `json:"created_at"`
	UpdatedAt           int64   `json:"updated_at"`
}

type ListProjectTaskWorkInput struct {
	Task    *RequestID `json:"task,omitempty"`
	Project *ProjectID `json:"project,omitempty"`
	Before  *string    `json:"before,omitempty"`
	Limit   *uint16    `json:"limit,omitempty"`
}

type ProjectTaskWorkPage struct {
	Tasks      []ProjectTaskWork `json:"tasks"`
	NextBefore *string           `json:"next_before"`
}

type EventProjectTaskWorkChangedPayload struct {
	Task RequestID `json:"task"`
}

type ReportProjectTaskInput struct {
	State  ProjectTaskWorkState `json:"state"`
	Detail string               `json:"detail"`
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
	Session    SessionID          `json:"session"`
	Turn       TurnID             `json:"turn"`
	Project    ProjectID          `json:"project"`
	Worktree   WorktreeID         `json:"worktree"`
	Source     SessionID          `json:"source_session"`
	SourceTurn TurnID             `json:"source_turn"`
	Status     ConversationStatus `json:"status"`
	Paused     bool               `json:"paused,omitempty"`
	Title      string             `json:"title,omitempty"`
	Error      *Fault             `json:"error,omitempty"`
	Reply      string             `json:"reply,omitempty"`
	Work       *ProjectTaskWork   `json:"work,omitempty"`
}

// ProjectTaskPage lists receipts newest first; use NextBefore with the same
// tool to continue. Individual reads also include the most recent public reply.
type ProjectTaskPage struct {
	Tasks      []ProjectTaskProgress `json:"tasks"`
	NextBefore *string               `json:"next_before"`
}
