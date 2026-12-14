//go:build sailry_no_hooks

package node

import (
	"context"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
)

func (*Node) turnHooks(context.Context, *store.AgentInvocation) engine.HookBinding { return nil }

const hooksAvailable = false
