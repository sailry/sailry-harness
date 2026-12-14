//go:build !sailry_no_decision

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendAIDecision(m []moduleapi.Module) []moduleapi.Module {
	return append(m, moduleapi.AIProviderModule("ai-decision", "decision"))
}
