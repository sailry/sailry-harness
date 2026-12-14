package node

import "github.com/sailry/sailry-harness/internal/localmodels"

// LocalModelCapabilities registers only the built-in engines of this build.
func LocalModelCapabilities() localmodels.Capabilities {
	caps := localmodels.Capabilities{}
	registerEmbedding(caps)
	registerDecision(caps)
	registerOCR(caps)
	return caps
}
