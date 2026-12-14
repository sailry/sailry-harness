package api

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

// TranscriptionProvider lets one active native module replace recognition for
// SpeechHost.Transcribe. AuthorizeTranscription must check the caller and user
// consent before receiving audio, especially before any off-device processing.
// Transcribe borrows read-only 16 kHz mono PCM for up to five minutes and must
// report the actual model reference. Failures never switch providers.
type TranscriptionProvider = moduleapi.TranscriptionProvider
