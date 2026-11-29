package protocol

import "slices"

const (
	ReadTeamFlow    = "read_team_flow"
	ControlTeamFlow = "control_team_flow"
)

type TeamFlowStepKind string

const (
	TeamFlowImplement TeamFlowStepKind = "implement"
	TeamFlowReview    TeamFlowStepKind = "review"
	TeamFlowTest      TeamFlowStepKind = "test"

	TeamFlowRunning          = "running"
	TeamFlowAwaitingDecision = "awaiting_decision"
	TeamFlowCompleted        = "completed"
)

type TeamFlowStep struct {
	Kind TeamFlowStepKind `json:"kind"`
	Role RoleID           `json:"role"`
}

type TeamFlow struct {
	Steps     []TeamFlowStep `json:"steps"`
	MaxRounds int            `json:"max_rounds,omitempty"`
}

func (flow TeamFlow) RoundLimit() int {
	if flow.MaxRounds == 0 {
		return 3
	}
	return flow.MaxRounds
}

func (team TeamProfile) EffectiveLead() RoleID {
	if team.Lead == (RoleID{}) && len(team.Members) > 0 {
		return team.Members[0]
	}
	return team.Lead
}

type TeamFlowAttempt struct {
	Step   int    `json:"step"`
	Round  int    `json:"round"`
	Role   RoleID `json:"role"`
	Turn   TurnID `json:"turn,omitzero"`
	Status string `json:"status"`
	Result string `json:"result,omitempty"`
}

// TeamFlowControl records an owner action to apply after the active turn settles.
type TeamFlowControl struct {
	Step   int    `json:"step"`
	Action string `json:"action"`
	Role   RoleID `json:"role,omitzero"`
}

// TeamFlowRun is the frozen procedure and its durable execution history.
// The root turn identifies one run even when the session runs more tasks.
type TeamFlowRun struct {
	Session     SessionID         `json:"session"`
	Turn        TurnID            `json:"turn"`
	Team        TeamReference     `json:"team"`
	Lead        RoleID            `json:"lead"`
	Members     []RoleReference   `json:"members"`
	Steps       []TeamFlowStep    `json:"steps"`
	MaxRounds   int               `json:"max_rounds"`
	Round       int               `json:"round"`
	Current     int               `json:"current"`
	Status      string            `json:"status"`
	Revision    uint64            `json:"revision"`
	Attempts    []TeamFlowAttempt `json:"attempts"`
	QueuePaused bool              `json:"queue_paused,omitempty"`
	Pending     *TeamFlowControl  `json:"pending,omitempty"`
	SkipSteps   []int             `json:"skip_steps,omitempty"`
}

// CanControlStep reports which actions can change this run at its present
// revision. Step -1 is the initial lead handoff. Ownership and membership are
// checked by the executing Node.
func (run *TeamFlowRun) CanControlStep(step int, action string) bool {
	if run == nil || step < -1 || step >= len(run.Steps) {
		return false
	}
	if step == -1 && (run.Current != -1 || action != "retry") {
		return false
	}
	switch run.Status {
	case TeamFlowCompleted:
		return step >= 0 && action == "retry"
	case TeamFlowRunning, TeamFlowAwaitingDecision:
	default:
		return false
	}
	if step > run.Current {
		return action == "reassign" || action == "skip" && !slices.Contains(run.SkipSteps, step)
	}
	if run.Status == TeamFlowRunning && run.Pending != nil {
		return false
	}
	return action == "retry" || action == "reassign" || action == "skip" && step == run.Current
}

type CommandReadTeamFlowPayload struct {
	Session SessionID `json:"session"`
	Turn    *TurnID   `json:"turn,omitempty"`
}

type CommandControlTeamFlowPayload struct {
	Session          SessionID `json:"session"`
	Turn             TurnID    `json:"turn"`
	ExpectedRevision uint64    `json:"expected_revision"`
	Step             int       `json:"step"`
	Action           string    `json:"action"`
	Role             *RoleID   `json:"role,omitempty"`
}

func (value *CommandControlTeamFlowPayload) UnmarshalJSON(body []byte) error {
	type plain CommandControlTeamFlowPayload
	return DecodeObject(body, (*plain)(value), []string{"session", "turn", "expected_revision", "step", "action"}, true)
}

func (value *CommandReadTeamFlowPayload) UnmarshalJSON(body []byte) error {
	type plain CommandReadTeamFlowPayload
	return DecodeObject(body, (*plain)(value), []string{"session"}, true)
}
