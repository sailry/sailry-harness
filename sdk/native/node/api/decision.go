package api

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

// DecisionProvider replaces inference for one selected model in the existing
// decide command. Authorize each request before reading its state or questions.
// Local inference permission never implies consent for off-device processing.
// The Node builds advisory answers from bounded probability distributions.
type DecisionProvider = moduleapi.DecisionProvider

type (
	DecisionAccess   = moduleapi.DecisionAccess
	DecisionQuestion = moduleapi.DecisionQuestion
	DecisionOption   = moduleapi.DecisionOption
	DecisionResult   = moduleapi.DecisionResult
)
