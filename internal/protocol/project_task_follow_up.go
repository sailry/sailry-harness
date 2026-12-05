package protocol

// ProjectTaskFollowUpBinding contains only metadata. The body is returned solely to the authenticated executor at the execution boundary.
type ProjectTaskFollowUpBinding struct {
	Task        RequestID  `json:"task"`
	Session     SessionID  `json:"session"`
	Revision    uint64     `json:"revision"`
	Fingerprint string     `json:"fingerprint,omitempty"`
	Permission  Permission `json:"permission"`
}

type ProjectTaskFollowUpResponse struct {
	Binding ProjectTaskFollowUpBinding `json:"binding"`
	Turn    TurnID                     `json:"turn,omitzero"`
	Text    string                     `json:"text,omitempty"`
}

func ProjectTaskFollowUpResource(kind string) bool {
	switch kind {
	case "check_project_task_follow_up", "queue_project_task_follow_up", "read_project_task_follow_up":
		return true
	}
	return false
}
