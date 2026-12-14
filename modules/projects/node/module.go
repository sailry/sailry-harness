// Package projectsnode provides the compile-time native Harness Node module
// for project workspaces. It contributes the project kind and scope when
// memory is enabled.
package projectsnode

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
)

const moduleID = "projects"

type module struct{}

// Module returns the native Harness Node module for Projects and registers
// the "project" memory kind and scope when memory is enabled.
func Module() moduleapi.Module {
	registerProjectMemory()
	return module{}
}

func (module) ID() string                { return moduleID }
func (module) ReplacesPlugins() []string { return nil }
func (module) Catalog() []moduleapi.ToolMeta {
	return nil
}

func (module) ToolsForTurn(context.Context, moduleapi.Host, *store.AgentInvocation) ([]engine.Tool, error) {
	return nil, nil
}
