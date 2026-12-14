package node

import (
	"context"
	"maps"
	"slices"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/localmodels/questions"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func decisionUnavailable() error {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "local decision runtime is unavailable in this build"}
}

// dispatchDecision follows command admission and plugin authorization. This
// ephemeral inference never executes actions or resolves approval requests.
func (node *Node) dispatchDecision(ctx context.Context, request protocol.Request) (link.Admission, error) {
	provider, _, err := activeInferenceProvider[moduleapi.DecisionProvider](node, "decision")
	if err != nil {
		return link.Admission{}, err
	}
	if provider == nil && !features.Decision && !node.hasAICapability(protocol.AIDecision) {
		return link.Admission{}, decisionUnavailable()
	}
	input, ok := request.Command.Data.(*protocol.DecisionRequest)
	if !ok || input == nil {
		return link.Admission{}, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid decision request")
	}
	if err := node.begin(); err != nil {
		return link.Admission{}, err
	}
	completion := make(chan link.Response, 1)
	go func() {
		defer node.work.Done()
		defer close(completion)
		operation, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(node.ctx, cancel)()
		completion <- response(node.runDecision(operation, provider, input, request.Plugin))
	}()
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID}, Completion: completion}, nil
}

func (node *Node) runDecision(ctx context.Context, provider moduleapi.DecisionProvider, request *protocol.DecisionRequest, plugin *protocol.PluginContext) (protocol.Output, error) {
	if provider == nil {
		if node.hasAICapability(protocol.AIDecision) {
			s, err := node.inferenceSettings(ctx)
			if err != nil {
				return protocol.Output{}, err
			}
			if b, ok := s.Bindings[protocol.AIDecision]; ok && (request.Model == nil || *request.Model == b.Model) {
				if err := questions.ValidateRequest(request); err != nil {
					return protocol.Output{}, err
				}
				out, err := node.runAI(ctx, protocol.AIRequest{Capability: protocol.AIDecision, Decision: request, ExpectedRevision: &s.Revision}, plugin != nil)
				if err != nil {
					return protocol.Output{}, err
				}
				if out.Decision == nil {
					return protocol.Output{}, mediaFault(protocol.ErrorCodeUnavailable, "missing decision response")
				}
				return protocol.Output{Kind: "decision", Data: *out.Decision}, nil
			}
		}
		return node.decide(ctx, request)
	}
	settings := node.localModels.registry.Settings()
	choice := localmodels.Choice(&settings, protocol.ModelsKindDecision)
	model := request.Model
	if model == nil {
		model = choice.Model
	}
	if model == nil || *model != provider.DecisionModel() {
		return node.decide(ctx, request)
	}
	if !choice.Enabled {
		return protocol.Output{}, mediaFault(protocol.ErrorCodeNotConfigured, "local decision service is disabled")
	}
	if !localmodels.ValidID(*model) {
		return protocol.Output{}, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid decision request")
	}
	if err := questions.ValidateRequest(request); err != nil {
		return protocol.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return protocol.Output{}, err
	}
	user, ok := store.UserFromContext(ctx)
	if !ok || user.State != "active" {
		return protocol.Output{}, permissionDenied()
	}
	access := moduleapi.DecisionAccess{ModelID: *model, UserID: user.ID.String(), LocalUser: user.Local}
	if plugin != nil {
		access.Plugin = plugin.Package.Name
		access.PluginDigest = plugin.Package.Digest
	}
	err := provider.AuthorizeDecision(ctx, access)
	if ctx.Err() != nil {
		return protocol.Output{}, ctx.Err()
	}
	if err != nil {
		return protocol.Output{}, permissionDenied()
	}
	// Authorization can involve a user prompt. A disabled or changed selection
	// must invalidate permission before the provider sees any question.
	current := node.localModels.registry.Settings()
	if !localmodels.SameChoice(choice, localmodels.Choice(&current, protocol.ModelsKindDecision)) {
		return protocol.Output{}, mediaFault(protocol.ErrorCodeConflict, "decision settings changed")
	}
	input := make([]moduleapi.DecisionQuestion, 0, len(request.Questions))
	for _, id := range slices.Sorted(maps.Keys(request.Questions)) {
		input = append(input, questions.Describe(id, request.Questions[id]))
	}
	result, err := provider.Decide(ctx, access, request.State, input)
	if ctx.Err() != nil {
		return protocol.Output{}, ctx.Err()
	}
	if err != nil {
		return protocol.Output{}, mediaFault(protocol.ErrorCodeUnavailable, "decision provider failed")
	}
	return decisionResponse(request, result)
}

func decisionResponse(request *protocol.DecisionRequest, result moduleapi.DecisionResult) (protocol.Output, error) {
	invalid := mediaFault(protocol.ErrorCodeUnavailable, "invalid decision provider response")
	if len(result.Probabilities) != len(request.Questions) {
		return protocol.Output{}, invalid
	}
	answers := make(map[string]protocol.DecisionAnswer, len(request.Questions))
	// Always use the original option keys and labels, even if the provider
	// modified its own copy. A provider can return only probabilities.
	for id, q := range request.Questions {
		answer, err := questions.Answer(questions.Describe(id, q), result.Probabilities[id])
		if err != nil {
			return protocol.Output{}, invalid
		}
		answers[id] = answer
	}
	return protocol.Output{Kind: "decision", Data: protocol.DecisionResponse{Answers: answers, Usage: protocol.DecisionUsage{InputTokens: result.InputTokens, OutputTokens: result.OutputTokens}}}, nil
}
