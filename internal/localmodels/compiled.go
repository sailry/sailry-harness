package localmodels

import (
	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Retain saved choices and registrations for other builds, but never probe
// their files or contact a model hub for a runtime excluded from this build.
func compiled(kind protocol.ModelsKind) bool {
	switch kind {
	case protocol.ModelsKindEmbedding:
		return features.ONNX
	case protocol.ModelsKindOcr:
		return features.OCR
	case protocol.ModelsKindDecision:
		return features.Decision
	case protocol.ModelsKindSpeech:
		return features.Speech
	}
	return true
}

func requireCompiled(kind protocol.ModelsKind) error {
	if !compiled(kind) {
		return newFault(protocol.ErrorCodeUnavailable, "local "+string(kind)+" runtime is unavailable in this build")
	}
	return nil
}

// A product may still supply its own implementation to an isolated Registry.
// Only the built-in providers are selected by build tags.
func (registry *Registry) inspectable(definition *protocol.ModelsDefinition) bool {
	kind := Kind(definition.Format)
	return compiled(kind) || registry.capabilities[kind].Load != nil
}
