package node

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/audiowire"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Keep provider validation free of the local speech runtime in trimmed builds.
const maxTranscriptionSamples = 16_000 * 300

func (h nodeModuleHost) Transcribe(ctx context.Context, samples []float32) (string, string, error) {
	if h.node == nil {
		return "", "", mediaFault(protocol.ErrorCodeUnavailable, "transcription host is unavailable")
	}
	provider, _, err := activeInferenceProvider[moduleapi.TranscriptionProvider](h.node, "transcription")
	if err != nil {
		return "", "", err
	}
	var settings protocol.AISettings
	if provider == nil {
		if h.node.hasAICapability(protocol.AITranscription) {
			settings, err = h.node.inferenceSettings(ctx)
			if err != nil {
				return "", "", err
			}
		}
		if _, ok := settings.Bindings[protocol.AITranscription]; !ok {
			return h.transcribeLocal(ctx, samples)
		}
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if h.moduleID == "" || !h.node.modules.HasModule(h.moduleID) {
		return "", "", mediaFault(protocol.ErrorCodePermissionDenied, "transcription requires a registered caller")
	}
	if len(samples) == 0 || len(samples) > maxTranscriptionSamples {
		return "", "", mediaFault(protocol.ErrorCodeInvalidRequest, "invalid transcription sample count")
	}
	for _, sample := range samples {
		if v := float64(sample); math.IsNaN(v) || math.IsInf(v, 0) {
			return "", "", mediaFault(protocol.ErrorCodeInvalidRequest, "invalid transcription sample")
		}
	}
	if provider == nil {
		output, err := h.node.runAI(ctx, protocol.AIRequest{Capability: protocol.AITranscription, ExpectedRevision: &settings.Revision, MIME: "audio/wav", Data: audiowire.WAV(samples)}, false)
		return output.Model, output.Text, err
	}
	if err := provider.AuthorizeTranscription(ctx, h.moduleID); err != nil {
		return "", "", err
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	// A window into a longer recording must not expose subsequent samples.
	ref, text, err := provider.Transcribe(ctx, samples[:len(samples):len(samples)])
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(ref) == "" || !utf8.ValidString(ref) || !utf8.ValidString(text) {
		return "", "", mediaFault(protocol.ErrorCodeUnavailable, "invalid transcription result")
	}
	return ref, text, nil
}
