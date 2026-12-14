package node

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type decisionFixture struct {
	serviceTestModule
	authorize func(context.Context, moduleapi.DecisionAccess) error
	decide    func(context.Context, moduleapi.DecisionAccess, string, []moduleapi.DecisionQuestion) (moduleapi.DecisionResult, error)
}

func (*decisionFixture) DecisionModel() string { return "fixture" }
func (p *decisionFixture) AuthorizeDecision(ctx context.Context, a moduleapi.DecisionAccess) error {
	return p.authorize(ctx, a)
}
func (p *decisionFixture) Decide(ctx context.Context, a moduleapi.DecisionAccess, s string, q []moduleapi.DecisionQuestion) (moduleapi.DecisionResult, error) {
	return p.decide(ctx, a, s, q)
}

func decisionInput() *protocol.DecisionRequest {
	id := "fixture"
	return &protocol.DecisionRequest{Model: &id, State: "example", Questions: map[string]protocol.DecisionQuestion{
		"a": {Kind: "choice", Data: protocol.DecisionQuestionChoicePayload{Instructions: "pick", Criteria: map[string]*string{"z": nil, "b": nil}}},
		"b": {Kind: "noul", Data: protocol.DecisionQuestionNoulPayload{Instructions: "present?"}},
		"c": {Kind: "score", Data: protocol.DecisionQuestionScorePayload{Instructions: "rate", Criteria: []string{"low", "high"}}},
	}}
}

func TestDecisionProviderNativeModule(t *testing.T) {
	var approved moduleapi.DecisionAccess
	p := &decisionFixture{serviceTestModule: "classifier"}
	p.authorize = func(_ context.Context, a moduleapi.DecisionAccess) error {
		approved = a
		return nil
	}
	p.decide = func(_ context.Context, a moduleapi.DecisionAccess, state string, q []moduleapi.DecisionQuestion) (moduleapi.DecisionResult, error) {
		if a != approved || !a.LocalUser || a.ModelID != "fixture" || a.UserID == "" || a.Plugin != "" || state != "example" || len(q) != 3 || q[0].Options[0].Key != "b" || q[1].Options[1].Key != "true" || q[2].Options[0].Key != "0" {
			return moduleapi.DecisionResult{}, errors.New("unexpected request")
		}
		// A provider cannot replace options or add an action to the answer.
		q[0].Options[1].Key = "injected"
		*q[2].Options[0].Description = "changed"
		return moduleapi.DecisionResult{Probabilities: map[string][]float64{"a": {0.2, 0.8}, "b": {0.25, 0.75}, "c": {0.5, 0.5}}, InputTokens: 21}, nil
	}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{p}})
	out := commandFixture(t, n, protocol.Command{Kind: "decide", Data: decisionInput()})
	result := out.Data.(protocol.DecisionResponse)
	choice := result.Answers["a"].Data.(protocol.DecisionAnswerChoicePayload)
	binary := result.Answers["b"].Data.(protocol.DecisionAnswerNoulPayload)
	score := result.Answers["c"].Data.(protocol.DecisionAnswerScorePayload)
	if out.Kind != "decision" || result.Usage.InputTokens != 21 || choice.Choice != "z" || binary.Noul != 0.75 || score.Score != 0.5 || score.Legend[0] != "low" {
		t.Fatalf("bad decision: %+v", result)
	}
}

func TestDecisionProviderAuthorization(t *testing.T) {
	p := &decisionFixture{serviceTestModule: "classifier"}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{p}})
	req := func() protocol.Request {
		return protocol.NewRequest(n.ID(), protocol.Command{Kind: "decide", Data: decisionInput()})
	}
	blocked := req()
	blocked.Plugin = &protocol.PluginContext{Package: protocol.PluginReference{Name: "unregistered"}}
	if result := dispatchFixture(t, n, n.ID(), blocked); result.Fault == nil {
		t.Fatal("unregistered plugin reached inference")
	}
	invalid := req()
	invalid.Command.Data.(*protocol.DecisionRequest).Questions = nil
	if result := dispatchFixture(t, n, n.ID(), invalid); result.Fault == nil || result.Fault.Code != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("invalid input: %+v", result)
	}
	other := req()
	*other.Command.Data.(*protocol.DecisionRequest).Model = "another-model"
	if result := dispatchFixture(t, n, n.ID(), other); result.Fault == nil || !features.Decision && result.Fault.Code != protocol.ErrorCodeUnavailable {
		t.Fatalf("unmatched local model: %+v", result)
	}
	p.authorize = func(context.Context, moduleapi.DecisionAccess) error { return errors.New("denied") }
	if result := dispatchFixture(t, n, n.ID(), req()); result.Fault == nil || result.Fault.Code != protocol.ErrorCodePermissionDenied {
		t.Fatalf("authorization failure: %+v", result)
	}
	p.authorize = func(context.Context, moduleapi.DecisionAccess) error { return nil }
	p.decide = func(context.Context, moduleapi.DecisionAccess, string, []moduleapi.DecisionQuestion) (moduleapi.DecisionResult, error) {
		return moduleapi.DecisionResult{}, errors.New("private failure")
	}
	if result := dispatchFixture(t, n, n.ID(), req()); result.Fault == nil || result.Fault.Code != protocol.ErrorCodeUnavailable || result.Fault.Message == "private failure" {
		t.Fatalf("provider fault: %+v", result)
	}
	p.authorize = nil
	settings := n.localModels.registry.Settings()
	settings.Choices[protocol.ModelsKindDecision] = protocol.ModelsLocalChoice{Enabled: false}
	commandFixture(t, n, protocol.Command{Kind: "save_local_model_settings", Data: settings})
	if result := dispatchFixture(t, n, n.ID(), req()); result.Fault == nil || result.Fault.Code != protocol.ErrorCodeNotConfigured {
		t.Fatalf("disabled: %+v", result)
	}
}

func TestDecisionProviderInvalidAnswer(t *testing.T) {
	for _, values := range [][]float64{nil, {0.5}, {-1, 2}, {math.NaN(), 1}, {0.2, 0.3}, {math.Inf(1), 0}} {
		result := moduleapi.DecisionResult{Probabilities: map[string][]float64{"a": values, "b": {0, 1}, "c": {0, 1}}}
		if _, err := decisionResponse(decisionInput(), result); !isFaultCode(err, protocol.ErrorCodeUnavailable) {
			t.Fatalf("invalid probabilities accepted: %v", values)
		}
	}
}

func TestDecisionProviderCancellationAndConflict(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &decisionFixture{serviceTestModule: "classifier", authorize: func(context.Context, moduleapi.DecisionAccess) error { cancel(); return nil }}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{p}})
	request := protocol.NewRequest(n.ID(), protocol.Command{Kind: "decide", Data: decisionInput()})
	admission, err := n.Dispatch(ctx, n.ID(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result := <-admission.Completion; result.Fault == nil || result.Fault.Code != protocol.ErrorCodeCancelled {
		t.Fatalf("cancellation: %+v", result)
	}
	conflicting := &Node{modules: moduleapi.Assembly{Modules: []moduleapi.Module{p, &decisionFixture{serviceTestModule: "another"}}}}
	if _, err := conflicting.dispatchDecision(t.Context(), request); !isFaultCode(err, protocol.ErrorCodeConflict) {
		t.Fatalf("duplicate providers: %v", err)
	}
}
