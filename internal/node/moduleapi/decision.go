package moduleapi

import (
	"context"

	"github.com/sailry/sailry-harness/internal/localmodels/questions"
)

// DecisionAccess is verified by the Node before a provider sees any question
// or state. Plugin and PluginDigest are empty for ordinary controller calls.
type DecisionAccess struct {
	ModelID, UserID, Plugin, PluginDigest string
	LocalUser                             bool
}

// DecisionOption and DecisionQuestion expose the validated scoring order.
type DecisionOption = questions.Option
type DecisionQuestion = questions.Question

// DecisionResult must contain exactly one distribution per question ID.
// Entries follow Options order, are finite in [0,1] and sum to one.
type DecisionResult struct {
	Probabilities             map[string][]float64
	InputTokens, OutputTokens uint64
}

// DecisionProvider is a trusted native module overriding one immutable local
// model ID. AuthorizeDecision must check policy for every request. Permission
// to run decisions does not authorize sending data off-device. Require separate
// explicit consent for that. Do not retain inputs. Respect cancellation and
// concurrent calls. Decisions are advisory and cannot approve any operation.
type DecisionProvider interface {
	DecisionModel() string
	AuthorizeDecision(ctx context.Context, access DecisionAccess) error
	Decide(ctx context.Context, access DecisionAccess, state string, questions []DecisionQuestion) (DecisionResult, error)
}
