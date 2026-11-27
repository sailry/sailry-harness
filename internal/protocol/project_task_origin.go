package protocol

// ProjectTaskOrigin identifies an independently dispatched project session.
// It is visible to the work's owner, not every participant in the project.
type ProjectTaskOrigin struct {
	Source     SessionID  `json:"source,omitzero"`
	SourceTurn TurnID     `json:"source_turn,omitzero"`
	Turn       TurnID     `json:"turn"`
	Task       *RequestID `json:"task,omitempty"`
}
