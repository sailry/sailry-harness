package node

import (
	"context"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
)

func TestAccountModelWithCoreProtocols(t *testing.T) {
	ctx := t.Context()
	custom := &struct{ fantasy.LanguageModel }{}
	n := &Node{modelFactory: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return custom, nil }}
	var b model.Binding
	if got, err := n.newModel(ctx, b); err != nil || got != custom {
		t.Fatalf("factory model = %T, %v", got, err)
	}
	n.modelFactory = nil
	const source = "custom"
	b.Provider.ManagedSource = source
	b.Provider.ID = store.ManagedProviderID(source)
	b.Config.Model = "injected"
	host := n.managedModelHost()
	host.RegisterManagedModelRuntime(source, moduleapi.ManagedModelRuntimeFunc(func(_ context.Context, req moduleapi.ManagedModelRequest) (moduleapi.ManagedModelExecution, error) {
		if req.Model != b.Config.Model {
			t.Fatalf("requested model %q", req.Model)
		}
		return moduleapi.ManagedModelExecution{CustomModel: custom}, nil
	}))
	if got, err := n.newModel(ctx, b); err != nil || got != custom {
		t.Fatalf("managed model = %T, %v", got, err)
	}
}
