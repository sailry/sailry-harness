package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	TeamFlow                      = protocol.TeamFlow
	TeamFlowStep                  = protocol.TeamFlowStep
	TeamFlowStepKind              = protocol.TeamFlowStepKind
	TeamFlowRun                   = protocol.TeamFlowRun
	TeamFlowAttempt               = protocol.TeamFlowAttempt
	TeamFlowControl               = protocol.TeamFlowControl
	CommandReadTeamFlowPayload    = protocol.CommandReadTeamFlowPayload
	CommandControlTeamFlowPayload = protocol.CommandControlTeamFlowPayload
)

const (
	ReadTeamFlow             = protocol.ReadTeamFlow
	ControlTeamFlow          = protocol.ControlTeamFlow
	TeamFlowImplement        = protocol.TeamFlowImplement
	TeamFlowReview           = protocol.TeamFlowReview
	TeamFlowTest             = protocol.TeamFlowTest
	TeamFlowRunning          = protocol.TeamFlowRunning
	TeamFlowAwaitingDecision = protocol.TeamFlowAwaitingDecision
	TeamFlowCompleted        = protocol.TeamFlowCompleted
)
