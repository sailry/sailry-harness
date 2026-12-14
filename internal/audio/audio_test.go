package audio

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
)

type testRecorder struct {
	chunks                   [][]float32
	started, stopped, closed bool
	failed                   bool
	dropped                  int
}

func (r *testRecorder) Start() error { r.started = true; return nil }
func (r *testRecorder) Stop() error  { r.stopped = true; return nil }
func (r *testRecorder) Close()       { r.closed = true }
func (r *testRecorder) Failed() bool { return r.failed }
func (r *testRecorder) Dropped() int { return r.dropped }
func (r *testRecorder) Read(samples []float32) int {
	if len(r.chunks) == 0 {
		return 0
	}
	n := copy(samples, r.chunks[0])
	r.chunks = r.chunks[1:]
	return n / 2
}

func TestRecordNormalizesAcrossReads(t *testing.T) {
	r := &testRecorder{chunks: [][]float32{{1, 0, 1, 0}, {1, 0, -2, -2, -2, -2, -2, -2}, {0, float32(math.NaN()), 0, 0, 0, 0}}}
	var got []float32
	err := record(t.Context(), r, 48000, 2, func(v []float32) bool { got = append(got, v...); return len(got) < 3 })
	if err != nil || !slices.Equal(got, []float32{.5, -1, 0}) || !r.started || !r.stopped || !r.closed {
		t.Fatalf("record = %v, %v, %+v", got, err, r)
	}
}

func TestRecordReleasesDevice(t *testing.T) {
	for _, r := range []*testRecorder{{dropped: 1}, {failed: true}} {
		if err := record(t.Context(), r, SampleRate, 2, nil); err == nil || !r.closed || !r.stopped {
			t.Fatalf("device failure = %v, %+v", err, r)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &testRecorder{chunks: [][]float32{{1, 1}}}
	err := record(ctx, r, SampleRate, 2, func([]float32) bool { cancel(); return true })
	if !errors.Is(err, context.Canceled) || !r.closed || !r.stopped {
		t.Fatalf("cancellation = %v, %+v", err, r)
	}
}

// These public entry checks never open hardware or ask for permission.
func TestAudioInvalidInputAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := (Microphone{}).Capture(ctx, func([]float32) bool { return true }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := (Microphone{Directory: t.TempDir()}).Capture(t.Context(), nil); err == nil {
		t.Fatal("missing receiver accepted")
	}
	if err := Play(ctx, "audio/wav", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := Play(t.Context(), "audio/mpeg", []byte("invalid clip")); err == nil {
		t.Fatal("invalid audio accepted")
	}
}
