// Package audio records mono PCM and plays synthesized clips independently
// of speech recognition and synthesis. Device access starts only on request.
package audio

import (
	"context"

	"github.com/sailry/sailry-harness/internal/audio"
)

// SampleRate is the microphone output rate in Hz.
const SampleRate = audio.SampleRate

type (
	// Microphone opens the selected device, or the system default for an empty
	// DeviceID. Capture emits borrowed 16 kHz float32 mono PCM until its callback
	// returns false or the context is cancelled. Devices lists input devices.
	Microphone  = audio.Microphone
	Device      = audio.Device
	CaptureFunc = audio.CaptureFunc
	PlayFunc    = audio.PlayFunc
)

var ErrPermission = audio.ErrPermission

// Level returns loudness on a 60 dB scale from zero to one.
func Level(samples []float32) float32 { return audio.Level(samples) }

// Play streams a WAV or MP3 clip until it ends or ctx is cancelled.
func Play(ctx context.Context, mime string, data []byte) error { return audio.Play(ctx, mime, data) }
