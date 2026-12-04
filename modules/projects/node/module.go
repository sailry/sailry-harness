// Package projectsnode provides the compile-time native Harness Node module
// for project workspaces. Registering it enables the "project" memory kind and
// "project" memory scope on the Node.
package projectsnode

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	memorynode "github.com/sailry/sailry-harness/modules/memory/node"
)

const moduleID = "projects"

type module struct{}

// Module returns the native Harness Node module for Projects and registers
// the "project" memory kind and scope.
func Module() moduleapi.Module {
	memorynode.RegisterKind("project")
	memorynode.RegisterScope("project")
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
