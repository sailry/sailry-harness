//go:build !sailry_no_knowledge

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendAIKnowledge(m []moduleapi.Module) []moduleapi.Module {
	return append(m, moduleapi.AIProviderModule("ai-knowledge", "embedding", "rerank"))
}
