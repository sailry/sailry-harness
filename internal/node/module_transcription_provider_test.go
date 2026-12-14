package node

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type transcriptionFixture struct {
	serviceTestModule
	authorize func(context.Context, string) error
	recognize func(context.Context, []float32) (string, string, error)
}

func (p transcriptionFixture) AuthorizeTranscription(ctx context.Context, caller string) error {
	return p.authorize(ctx, caller)
}

func (p transcriptionFixture) Transcribe(ctx context.Context, samples []float32) (string, string, error) {
	return p.recognize(ctx, samples)
}

type workspaceTranscriptionFixture struct {
	transcriptionFixture
	moduleapi.WorkspaceExtension
}

func TestTranscriptionProviderNativeModule(t *testing.T) {
	caller := catalogProductModule{"captions"}
	approved := false
	provider := transcriptionFixture{
		serviceTestModule: "recognizer",
		authorize: func(ctx context.Context, id string) error {
			if id != caller.ID() {
				t.Fatalf("wrong caller %q", id)
			}
			approved = true
			return nil
		},
		recognize: func(ctx context.Context, samples []float32) (string, string, error) {
			if !approved || len(samples) != 2 || cap(samples) != 2 || samples[1] != -0.5 {
				t.Fatal("unauthorized or incorrect audio window")
			}
			approved = false
			return "fixture/asr", "hello", nil
		},
	}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{caller, provider}})
	for range 2 {
		ref, text, err := n.moduleHostFor(caller).Transcribe(t.Context(), []float32{0, -0.5, 1}[:2])
		if err != nil || ref != "fixture/asr" || text != "hello" {
			t.Fatalf("custom transcription = %q, %q, %v", ref, text, err)
		}
	}
}

func TestTranscriptionProviderSelection(t *testing.T) {
	caller := catalogProductModule{"captions"}
	inactive := workspaceTranscriptionFixture{transcriptionFixture: transcriptionFixture{serviceTestModule: "unbound"}}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{caller}})
	host := n.moduleHostFor(caller)
	want := protocol.ErrorCodeNotConfigured
	if !features.Speech {
		want = protocol.ErrorCodeUnavailable
	}
	if _, _, err := host.Transcribe(t.Context(), []float32{1}); !isFaultCode(err, want) {
		t.Fatalf("default recognizer = %v, want %s", err, want)
	}
	other := &Node{modules: moduleapi.Assembly{Modules: []moduleapi.Module{caller, inactive,
		transcriptionFixture{serviceTestModule: "one"}, transcriptionFixture{serviceTestModule: "two"}}}}
	if _, _, err := other.moduleHostFor(caller).Transcribe(t.Context(), []float32{1}); !isFaultCode(err, protocol.ErrorCodeConflict) {
		t.Fatalf("ambiguous recognizers = %v", err)
	}
}

func TestTranscriptionProviderValidationAndFailure(t *testing.T) {
	caller := catalogProductModule{"captions"}
	p := &transcriptionFixture{serviceTestModule: "asr"}
	inactive := workspaceTranscriptionFixture{transcriptionFixture: transcriptionFixture{serviceTestModule: "unbound"}}
	n := &Node{modules: moduleapi.Assembly{Modules: []moduleapi.Module{caller, p, inactive}}}
	h := n.moduleHostFor(caller)
	for _, audio := range [][]float32{nil, {float32(math.NaN())}, {float32(math.Inf(-1))}, make([]float32, maxTranscriptionSamples+1)} {
		if _, _, err := h.Transcribe(t.Context(), audio); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("invalid audio = %v", err)
		}
	}
	audio := []float32{0.2}
	if _, _, err := n.moduleHostByID("unknown").Transcribe(t.Context(), audio); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("unknown caller = %v", err)
	}
	check := func(ctx context.Context, want error) {
		t.Helper()
		if ref, text, err := h.Transcribe(ctx, audio); !errors.Is(err, want) || ref != "" || text != "" {
			t.Fatalf("failed transcription = %q, %q, %v, want %v", ref, text, err, want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check(ctx, context.Canceled)
	denied := errors.New("consent denied")
	p.authorize = func(context.Context, string) error { return denied }
	check(t.Context(), denied)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	p.authorize = func(context.Context, string) error { stop(); return nil }
	check(ctx, context.Canceled)
	p.authorize = func(context.Context, string) error { return nil }
	failed := errors.New("recognition failed")
	p.recognize = func(context.Context, []float32) (string, string, error) { return "model", "partial", failed }
	check(t.Context(), failed)
	ctx, abort := context.WithCancel(t.Context())
	defer abort()
	p.recognize = func(context.Context, []float32) (string, string, error) { abort(); return "model", "late", nil }
	check(ctx, context.Canceled)
	p.recognize = func(context.Context, []float32) (string, string, error) { return " ", "unattributed", nil }
	if _, _, err := h.Transcribe(t.Context(), audio); !isFaultCode(err, protocol.ErrorCodeUnavailable) {
		t.Fatalf("missing model reference = %v", err)
	}
}
