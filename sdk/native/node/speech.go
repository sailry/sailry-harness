package node

import "context"

// SpeechHost synthesizes text and recognizes 16 kHz mono PCM with the Node's
// configured speech models. Each result identifies the model actually used.
type SpeechHost interface {
	Speak(ctx context.Context, text, voice string) (modelRef, mediaType string, data []byte, err error)
	Transcribe(ctx context.Context, samples []float32) (modelRef, text string, err error)
}
