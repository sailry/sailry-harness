package protocol

// StartProjectTaskInput is the model-facing input to a native scoped tool.
// The source and the execution settings are supplied by the Node, not this input.
type StartProjectTaskInput struct {
	Project  ProjectID   `json:"project"`
	Worktree *WorktreeID `json:"worktree,omitempty"`
	Message  string      `json:"message"`
	Title    string      `json:"title,omitempty"`
}

type ReadProjectTaskInput struct {
	Session *SessionID `json:"session,omitempty"`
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
}

// ProjectTaskPage lists receipts newest first; use NextBefore with the same
// tool to continue. Individual reads also include the most recent public reply.
type ProjectTaskPage struct {
	Tasks      []ProjectTaskProgress `json:"tasks"`
	NextBefore *string               `json:"next_before"`
}
