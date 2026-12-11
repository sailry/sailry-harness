// Package speech exposes local offline speech synthesis powered by the
// bundled sherpa-onnx runtime.
package speech

import internal "github.com/sailry/sailry-harness/internal/speech"

type (
	KokoroConfig = internal.KokoroConfig
	Synthesizer  = internal.Synthesizer
)

var (
	ErrUnavailable  = internal.ErrUnavailable
	ErrInvalidModel = internal.ErrInvalidModel
)

// Initialize loads the packaged sherpa-onnx runtime beside the executable.
func Initialize() error {
	return internal.Initialize()
}

// Load loads the pinned sherpa-onnx runtime from directory.
func Load(directory string) error {
	return internal.Load(directory)
}

// NewKokoroSynthesizer creates an offline Kokoro TTS synthesizer.
func NewKokoroSynthesizer(cfg KokoroConfig) (*Synthesizer, error) {
	return internal.NewKokoroSynthesizer(cfg)
}
