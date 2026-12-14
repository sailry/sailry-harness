//go:build sailry_no_skills

package node

import "github.com/sailry/sailry-harness/internal/node/store"

func (*Node) appendSkillManager(tools []agentTool, _ *store.AgentInvocation) []agentTool {
	return tools
}
