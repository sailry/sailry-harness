//go:build !sailry_no_speech

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendAISpeech(m []moduleapi.Module) []moduleapi.Module {
	return append(m, moduleapi.AIProviderModule("ai-speech", "transcription", "speech"))
}
