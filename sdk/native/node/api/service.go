package api

import (
	"context"

	"github.com/sailry/sailry-harness/sdk/kernel"
)

// Service adds a kernel module to the profile lifetime without exposing tools
// or replacing a plugin. Dependencies may name native modules in the assembly.
func Service(m kernel.Module) Module { return service{m} }

type service struct{ def kernel.Module }

func (m service) ID() string                                                         { return m.def.ID }
func (m service) Depends() []string                                                  { return m.def.Requires }
func (service) ReplacesPlugins() []string                                            { return nil }
func (service) Catalog() []ToolMeta                                                  { return nil }
func (service) ToolsForTurn(context.Context, Host, *AgentInvocation) ([]Tool, error) { return nil, nil }
func (m service) RegisterModule(s *kernel.Scope) error {
	if m.def.Register != nil {
		return m.def.Register(s)
	}
	return nil
}
func (m service) BootModule(s *kernel.Scope) error {
	if m.def.Boot != nil {
		return m.def.Boot(s)
	}
	return nil
}

func (m service) ValidateModule(k *kernel.Kit) error {
	if m.def.Validate != nil {
		return m.def.Validate(k)
	}
	return nil
}
