package moduleapi

import "context"

// SpeechHost synthesizes text and recognizes 16 kHz mono PCM with the Node's
// configured speech models. Each result identifies the model actually used.
type SpeechHost interface {
	Speak(ctx context.Context, text, voice string) (modelRef, mediaType string, data []byte, err error)
	Transcribe(ctx context.Context, samples []float32) (modelRef, text string, err error)
}

// SpeechModelHost is an optional extension of SpeechHost that allows modules to
// target an explicit model reference for speech synthesis (with speed) or music
// generation. When modelRef is empty, SpeakWithModel falls back to the Node's
// assigned TTS speech model, while GenerateMusic selects a music-capable model.
type SpeechModelHost interface {
	SpeechHost
	SpeakWithModel(ctx context.Context, modelRef, text, voice string, speed float64) (resolvedRef, mediaType string, data []byte, err error)
	GenerateMusic(ctx context.Context, modelRef, prompt, style string, instrumental bool, durationSec int) (resolvedRef, mediaType string, data []byte, err error)
}

// SpeechReferenceHost is an optional extension of SpeechModelHost that passes
// bounded reference audio for voice cloning when supported by the provider.
type SpeechReferenceHost interface {
	SpeechModelHost
	SpeakWithReference(ctx context.Context, modelRef, text, voice string, speed float64, refAudio []byte, refExt string) (resolvedRef, mediaType string, data []byte, err error)
}
