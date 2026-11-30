package model

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLightweightEffort(t *testing.T) {
	t.Parallel()
	budget := func(tokens int32) protocol.Effort { return protocol.Effort{Kind: "budget", Data: tokens} }
	for _, row := range []struct {
		name    string
		model   protocol.ConversationModel
		effort  string
		output  int64
		budgets int64
	}{
		{"named efforts", protocol.ConversationModel{Reasoning: true, Efforts: []protocol.Effort{{Kind: "high"}, {Kind: "minimal"}, {Kind: "low"}}}, "minimal", 1024, 0},
		{"none first", protocol.ConversationModel{Reasoning: true, Efforts: []protocol.Effort{{Kind: "medium"}, {Kind: "none"}}}, "none", 1024, 0},
		{"named before budgets", protocol.ConversationModel{Reasoning: true, Efforts: []protocol.Effort{budget(1024), {Kind: "high"}}}, "high", 1024, 0},
		{"budgets only", protocol.ConversationModel{Reasoning: true, Efforts: []protocol.Effort{budget(4096), budget(2048)}}, "budget", 1024 + 2048, 2048},
		{"no reasoning", protocol.ConversationModel{Efforts: []protocol.Effort{{Kind: "low"}}}, "default", 1024, 0},
		{"no efforts", protocol.ConversationModel{Reasoning: true}, "default", 1024, 0},
	} {
		provider := protocol.DefaultConversationProvider()
		provider.ID = protocol.NewProviderID()
		row.model.ID = "fixture"
		provider.Models = []protocol.ConversationModel{row.model}
		binding := Binding{Provider: provider, Config: protocol.SessionConfig{Provider: provider.ID, Model: "fixture", Effort: protocol.Effort{Kind: "xhigh"}}}
		light, output := Lightweight(binding, 1024)
		if light.Config.Effort.Kind != row.effort || output != row.output || row.budgets != 0 && effortBudget(light.Config.Effort) != row.budgets {
			t.Errorf("%s: effort %+v with output %d, want %s with %d", row.name, light.Config.Effort, output, row.effort, row.output)
		}
		if binding.Config.Effort.Kind != "xhigh" {
			t.Errorf("%s: the turn's binding changed", row.name)
		}
	}
}
