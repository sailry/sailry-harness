package moduleapi

import (
	"context"
	"slices"

	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// AICapabilityProvider contributes features independently of wire adapters.
type AICapabilityProvider interface {
	AICapabilities() []protocol.AICapability
}
type aiFeature struct {
	id    string
	kinds []protocol.AICapability
}

func AIProviderModule(id string, kinds ...protocol.AICapability) Module {
	return aiFeature{id, slices.Clone(kinds)}
}

func (m aiFeature) ID() string { return m.id }

func (m aiFeature) AICapabilities() []protocol.AICapability { return slices.Clone(m.kinds) }

func (aiFeature) ReplacesPlugins() []string { return nil }

func (aiFeature) Catalog() []ToolMeta { return nil }

func (aiFeature) ToolsForTurn(context.Context, Host, *contract.AgentInvocation) ([]toolapi.Tool, error) {
	return nil, nil
}

// AISpecProvider optionally describes extension payloads and their UI labels.
type AISpecProvider interface {
	AISpecs() []protocol.AICapabilitySpec
}
type describedAI struct {
	aiFeature
	specs []protocol.AICapabilitySpec
}

func (m describedAI) AISpecs() []protocol.AICapabilitySpec { return slices.Clone(m.specs) }

func AIExtension(id string, specs ...protocol.AICapabilitySpec) Module {
	m := describedAI{aiFeature: aiFeature{id: id}, specs: slices.Clone(specs)}
	for _, s := range specs {
		m.kinds = append(m.kinds, s.ID)
	}
	return m
}

// AIHost is the typed request/reply boundary. The Node picks the single
// configured driver, keeps credentials private and verifies the principal.
type AIHost interface {
	RunAI(context.Context, protocol.AIRequest) (protocol.AIResult, error)
}

// AIDriverModule adapts a codec without requiring a tool catalog or service.
func AIDriverModule(id string, adapter AIAdapter) Module {
	if adapter == nil {
		panic("missing AI adapter")
	}
	return aiDriver{Module: aiFeature{id: id}, AIAdapter: adapter}
}

type aiDriver struct {
	Module
	AIAdapter
}
