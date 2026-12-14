package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSpawnAgentDefaultCaptureIsEager(t *testing.T) {
	t.Parallel()
	_, x := delegationFixture(t)
	spawn := findTool(x.tools, "spawn_agent")
	if spawn == nil || spawn.Deferred {
		t.Fatalf("production capture path deferred spawn_agent: tool=%+v", spawn)
	}
}

func TestSpawnAgentReportsUnconfiguredAndUnavailableRolesActionably(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	args, _ := json.Marshal(map[string]string{"role": "reviewer", "task": "Review the change"})
	result := f.r.spawnChild(x, canonical.ToolRequest{ID: "absent", Name: "spawn_agent"}, args)
	if result.Failure == nil || !strings.Contains(result.Failure.Message, `role "reviewer"`) ||
		!strings.Contains(result.Failure.Message, "no available roles are configured") || !strings.Contains(result.Failure.Message, "configure a team role") ||
		!strings.Contains(result.Failure.Message, "omit role") || strings.Contains(result.Failure.Message, "/") {
		t.Fatalf("unconfigured-role error was not accurate and actionable or exposed a path: %+v", result)
	}

	x.inv.Turn.Roles.Profiles = []protocol.RoleProfile{{Key: "unusable", Name: "Unusable", Tools: roleBuiltin("missing_capability")}}
	args, _ = json.Marshal(map[string]string{"role": "unusable", "task": "Review the change"})
	result = f.r.spawnChild(x, canonical.ToolRequest{ID: "unusable-roster", Name: "spawn_agent"}, args)
	if result.Failure == nil || !strings.Contains(result.Failure.Message, `role "unusable"`) ||
		!strings.Contains(result.Failure.Message, "required tools are unavailable") || !strings.Contains(result.Failure.Message, "restore the role's required capabilities") ||
		!strings.Contains(result.Failure.Message, "omit role") || strings.Contains(result.Failure.Message, "/") {
		t.Fatalf("unavailable-role error was not actionable: %+v", result)
	}
}

func roleBuiltin(name string) *[]protocol.PluginConversationTool {
	return &[]protocol.PluginConversationTool{{Kind: "builtin", Data: &protocol.PluginConversationToolBuiltinPayload{Name: name}}}
}
