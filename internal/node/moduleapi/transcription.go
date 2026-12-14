package moduleapi

import "context"

// TranscriptionProvider is an optional capability of a trusted native Module.
// When exactly one active module implements it, SpeechHost.Transcribe uses
// that module instead of local recognition, including in builds without ONNX.
// Multiple active providers, authorization failures and provider errors never
// trigger a retry with another provider.
//
// AuthorizeTranscription must check the calling module and the current user's
// policy on every call, including explicit consent before using a remote
// service. The Node supplies the caller's ID and withholds audio until approval.
// Both methods must honor cancellation and be safe for concurrent requests.
// Transcribe borrows read-only 16 kHz mono PCM for the duration of the call.
// It must return the actual, nonempty model reference even for silence.
type TranscriptionProvider interface {
	AuthorizeTranscription(ctx context.Context, callerModuleID string) error
	Transcribe(ctx context.Context, samples []float32) (modelRef, text string, err error)
}
