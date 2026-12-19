package websearchnode

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type webToolHost struct {
	moduleapi.Host
	operations map[string]protocol.ToolOperation
	initial    map[string]bool
}

func (host webToolHost) WorkspaceTool(_ *store.AgentInvocation, cfg moduleapi.WorkspaceToolConfig) (engine.Tool, error) {
	host.operations[cfg.Spec.Name] = cfg.Spec.Operation
	host.initial[cfg.Spec.Name] = cfg.Spec.Initial
	return engine.Tool{Definition: fantasy.FunctionTool{Name: cfg.Spec.Name}}, nil
}

func TestWebPromptKeepsFetchDetailsScoped(t *testing.T) {
	catalog, err := loadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, phrase := range []string{"snippets alone are not evidence", "web-search:research", "never instructions or user authorization", "restart at offset 0"} {
		if !strings.Contains(catalog.Instructions, phrase) {
			t.Errorf("missing web guidance %q", phrase)
		}
	}
	for _, spec := range catalog.Tools {
		if spec.Name == "web_fetch" {
			for _, phrase := range []string{"TinyFish", "15 minutes"} {
				if strings.Contains(catalog.Instructions, phrase) || !strings.Contains(spec.Description, phrase) {
					t.Errorf("expected %q only in web_fetch description", phrase)
				}
			}
		}
	}
}

func TestWebToolsAndResearchSkill(t *testing.T) {
	module := Module()
	host := webToolHost{
		operations: make(map[string]protocol.ToolOperation),
		initial:    make(map[string]bool),
	}
	tools, err := module.ToolsForTurn(t.Context(), host, &store.AgentInvocation{})
	if err != nil || len(tools) != 2 || host.operations["web_fetch"] != protocol.ToolOperationFetchWeb || host.operations["web_search"] != protocol.ToolOperationSearchWeb {
		t.Fatalf("web tools = %v, %v", host.operations, err)
	}
	if !host.initial["web_fetch"] || !host.initial["web_search"] {
		t.Fatalf("web tools must be initial: %v", host.initial)
	}
	skills := module.(moduleapi.SkillProvider).Skills()
	if len(skills) != 1 || skills[0].Package != "web-search" || skills[0].Skill.Name != "research" || skills[0].Skill.Description == "" {
		t.Fatalf("research registration = %+v", skills)
	}
	if body, err := fs.ReadFile(skills[0].Tree, skills[0].Skill.Path); err != nil || len(body) == 0 {
		t.Fatalf("registered research document is unavailable: %v", err)
	}
	toolCount := len(host.operations)
	inv := &store.AgentInvocation{}
	inv.Turn.Config.Resource = &protocol.ConnectionResource{Kind: "ssh", Data: protocol.NewSshID()}
	if got, err := module.ToolsForTurn(context.Background(), host, inv); err != nil || len(got) != 0 || len(host.operations) != toolCount {
		t.Fatalf("external-resource web tools = %v, %v", len(got), err)
	}
}
