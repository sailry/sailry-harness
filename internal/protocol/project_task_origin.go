package protocol

// ProjectTaskOrigin identifies an independently dispatched project session.
// It is visible to the work's owner, not every participant in the project.
type ProjectTaskOrigin struct {
	Source     SessionID `json:"source"`
	SourceTurn TurnID    `json:"source_turn"`
	Turn       TurnID    `json:"turn"`
}
