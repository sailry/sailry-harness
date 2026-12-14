package node

import (
	"errors"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCompiledLocalModels(t *testing.T) {
	caps := LocalModelCapabilities()
	for kind, want := range map[protocol.ModelsKind]bool{
		protocol.ModelsKindEmbedding: features.ONNX,
		protocol.ModelsKindDecision:  features.Decision,
		protocol.ModelsKindOcr:       features.OCR,
	} {
		if _, got := caps[kind]; got != want {
			t.Fatalf("runtime for %s: got %t, want %t", kind, got, want)
		}
	}
	unavailable := func(err error) {
		t.Helper()
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeUnavailable {
			t.Fatalf("expected unavailable, got %v", err)
		}
	}
	// None of the disabled paths must require a profile, model or worker.
	if !features.ONNX {
		unavailable(caps.Ensure(protocol.ModelsKindEmbedding))
	}
	if !features.OCR {
		unavailable(caps.Ensure(protocol.ModelsKindOcr))
		_, err := (nodeModuleHost{}).RecognizePage(t.Context(), "image.png", nil, 0)
		unavailable(err)
		if new(Node).knowledgeOCR() != nil {
			t.Fatal("OCR still registered with knowledge source")
		}
	}
	if !features.Decision {
		unavailable(caps.Ensure(protocol.ModelsKindDecision))
		_, err := new(Node).dispatchDecision(t.Context(), protocol.Request{})
		unavailable(err)
	}
	if !features.Speech {
		_, _, err := (nodeModuleHost{}).Transcribe(t.Context(), nil)
		unavailable(err)
	}
}
