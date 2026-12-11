package node

import "context"

// SpeechHost synthesizes text and recognizes 16 kHz mono PCM with the Node's
// configured speech models. Each result identifies the model actually used.
type SpeechHost interface {
	Speak(ctx context.Context, text, voice string) (modelRef, mediaType string, data []byte, err error)
	Transcribe(ctx context.Context, samples []float32) (modelRef, text string, err error)
}

// SpeechModelHost is an optional extension of SpeechHost that allows modules to
// target an explicit model reference for speech synthesis (with speed) or music
// generation, falling back to the Node's assigned speech model when modelRef is empty.
type SpeechModelHost interface {
	SpeechHost
	SpeakWithModel(ctx context.Context, modelRef, text, voice string, speed float64) (resolvedRef, mediaType string, data []byte, err error)
	GenerateMusic(ctx context.Context, modelRef, prompt, style string, instrumental bool, durationSec int) (resolvedRef, mediaType string, data []byte, err error)
}
