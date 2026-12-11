package node

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

// SpeechHost synthesizes text and recognizes 16 kHz mono PCM with the Node's
// configured speech models. Each result identifies the model actually used.
type SpeechHost = moduleapi.SpeechHost

// SpeechModelHost is an optional extension of SpeechHost that allows modules to
// target an explicit model reference for speech synthesis (with speed) or music
// generation. When modelRef is empty, SpeakWithModel falls back to the Node's
// assigned TTS speech model, while GenerateMusic selects a music-capable model.
type SpeechModelHost = moduleapi.SpeechModelHost

// SpeechReferenceHost is an optional extension of SpeechModelHost that passes
// bounded reference audio for voice cloning when supported by the provider.
type SpeechReferenceHost = moduleapi.SpeechReferenceHost
