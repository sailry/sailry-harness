// Package audio records mono PCM and plays synthesized clips without linking
// a recognition or synthesis runtime. Device access starts only on request.
package audio

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/audiowire"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/shipped"
	"github.com/sailry/sailry-harness/internal/speech/capture"
)

// SampleRate is the recording format in Hz. Samples are mono float32 PCM.
const SampleRate = audiowire.SampleRate

// CaptureFunc calls emit serially with borrowed PCM until it returns false
// or ctx ends. The capture device is released before CaptureFunc returns.
type CaptureFunc func(ctx context.Context, emit func([]float32) bool) error

// PlayFunc plays a complete encoded clip and stops on cancellation.
type PlayFunc func(ctx context.Context, mime string, data []byte) error

type Device = capture.Device

// Microphone uses the system default for an empty DeviceID and the packaged
// capture library for an empty Directory. Release requires a sealed package.
type Microphone struct {
	Directory string
	DeviceID  string
	Release   bool
}

var ErrPermission = errors.New("microphone permission denied")

func (m Microphone) load() error {
	directory := m.Directory
	if directory == "" || core.Release() {
		var err error
		directory, err = shipped.Directory()
		if err != nil {
			return err
		}
	}
	return capture.Load(directory, m.Release || core.Release())
}

// Devices lists microphones without starting a recording.
func (m Microphone) Devices() ([]Device, error) {
	if err := m.load(); err != nil {
		return nil, err
	}
	return capture.Devices()
}

// Level returns the loudness on a 60 dB scale from zero to one.
func Level(samples []float32) float32 { return capture.Level(samples) }

// Capture requests system permission, opens one input and emits short chunks
// of normalized audio. Stopping a capture never stops another session.
func (m Microphone) Capture(ctx context.Context, emit func([]float32) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if emit == nil || strings.ContainsRune(m.DeviceID, 0) {
		return errors.New("invalid microphone configuration")
	}
	if err := m.load(); err != nil {
		return err
	}
	allowed, err := capture.Request(ctx)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrPermission
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	device, err := capture.Open(m.DeviceID)
	if err != nil {
		return err
	}
	return record(ctx, device, device.SampleRate, device.Channels, emit)
}

type recorder interface {
	Start() error
	Stop() error
	Read([]float32) int
	Failed() bool
	Dropped() int
	Close()
}

func record(ctx context.Context, r recorder, rate uint32, channels int, emit func([]float32) bool) (err error) {
	defer r.Close()
	if rate < 8000 || rate > 192000 || channels < 1 || channels > 64 {
		return errors.New("unsupported microphone format")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = r.Start(); err != nil {
		return err
	}
	defer func() {
		if stopped := r.Stop(); err == nil {
			err = stopped
		}
	}()
	samples := make([]float32, int(rate/50)*channels)
	mono := make([]float32, 0, SampleRate/50+1)
	sampler := audiowire.NewSampler(rate)
	add := func(sample float32) { mono = append(mono, sample) }
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.Failed() {
			return errors.New("microphone disconnected")
		}
		if r.Dropped() != 0 {
			return errors.New("microphone dropped audio frames")
		}
		n := r.Read(samples)
		if n == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick.C:
				continue
			}
		}
		mono = mono[:0]
		for frame := 0; frame < n; frame++ {
			var sum float32
			for _, v := range samples[frame*channels : (frame+1)*channels] {
				sum += v
			}
			sampler.Push(sum/float32(channels), add)
		}
		if len(mono) > 0 && !emit(mono) {
			return nil
		}
	}
}
