package speech

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

func TestEncodeFloat32MonoWAV(t *testing.T) {
	samples := []float32{-1.5, -1.0, 0.0, float32(math.NaN()), float32(math.Inf(1)), 0.5, 1.0, 2.0}
	wav := encodeFloat32MonoWAV(samples, 24000)

	if want := 44 + len(samples)*2; len(wav) != want {
		t.Fatalf("len(wav) = %d, want %d", len(wav), want)
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[12:16]) != "fmt " || string(wav[36:40]) != "data" {
		t.Fatalf("invalid WAV header markers: %q %q", wav[0:16], wav[36:40])
	}
	if sr := binary.LittleEndian.Uint32(wav[24:28]); sr != 24000 {
		t.Fatalf("sampleRate = %d, want 24000", sr)
	}
	if dataLen := binary.LittleEndian.Uint32(wav[40:44]); dataLen != uint32(len(samples)*2) {
		t.Fatalf("dataLen = %d, want %d", dataLen, len(samples)*2)
	}

	got := make([]int16, len(samples))
	for i := range samples {
		got[i] = int16(binary.LittleEndian.Uint16(wav[44+i*2 : 44+i*2+2]))
	}
	if got[0] != -32767 || got[1] != -32767 || got[2] != 0 || got[3] != 0 || got[4] != 0 || got[6] != 32767 || got[7] != 32767 {
		t.Fatalf("unexpected PCM samples: %v", got)
	}
	if got[5] < 16380 || got[5] > 16385 {
		t.Fatalf("got[5] = %d, want ~16383", got[5])
	}
}

func TestNewKokoroSynthesizerValidation(t *testing.T) {
	mutex.Lock()
	prevLoaded, prevTTS := loaded, ttsLoaded
	loaded = "fixture-loaded"
	ttsLoaded = false
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		loaded, ttsLoaded = prevLoaded, prevTTS
		mutex.Unlock()
	})

	if _, err := NewKokoroSynthesizer(KokoroConfig{Model: "m", Voices: "v", Tokens: "t"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable when ttsLoaded=false, got %v", err)
	}

	mutex.Lock()
	ttsLoaded = true
	mutex.Unlock()

	for _, cfg := range []KokoroConfig{
		{},
		{Model: "m", Voices: "v"},
		{Model: "m", Voices: "v", Tokens: "t\x00bad"},
		{Model: "m", Voices: "v", Tokens: "t", DataDir: "d\x00ir"},
	} {
		if _, err := NewKokoroSynthesizer(cfg); !errors.Is(err, ErrInvalidModel) {
			t.Fatalf("NewKokoroSynthesizer(%+v) = %v, want ErrInvalidModel", cfg, err)
		}
	}
}

func TestSynthesizerNilAndClosedGuards(t *testing.T) {
	var nilSynth *Synthesizer
	if nilSynth.SampleRate() != 0 || nilSynth.NumSpeakers() != 0 {
		t.Fatalf("nil synthesizer returned non-zero metadata")
	}
	nilSynth.Close()
	if _, err := nilSynth.SynthesizeWAV("hello", 0, 1.0); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil SynthesizeWAV err = %v, want ErrUnavailable", err)
	}

	closed := &Synthesizer{sampleRate: 24000, numSpeakers: 4}
	if closed.SampleRate() != 24000 || closed.NumSpeakers() != 4 {
		t.Fatalf("unexpected synthesizer metadata")
	}
	closed.Close()
	if _, err := closed.SynthesizeWAV("   ", 0, 1.0); err == nil {
		t.Fatal("expected error for empty text")
	}
	if _, err := closed.SynthesizeWAV("hi\x00there", 0, 1.0); err == nil {
		t.Fatal("expected error for NUL byte in text")
	}
	if _, err := closed.SynthesizeWAV("hello", 0, 1.0); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("closed SynthesizeWAV err = %v, want ErrUnavailable", err)
	}
	if got := clampSynthesisSpeed(float32(math.NaN())); got != 1.0 {
		t.Fatalf("clampSynthesisSpeed(NaN) = %v, want 1.0", got)
	}
	if got := clampSynthesisSpeed(float32(math.Inf(1))); got != 1.0 {
		t.Fatalf("clampSynthesisSpeed(+Inf) = %v, want 1.0", got)
	}
	if got := clampSynthesisSpeed(0.1); got != 0.5 {
		t.Fatalf("clampSynthesisSpeed(0.1) = %v, want 0.5", got)
	}
	if got := clampSynthesisSpeed(4.0); got != 2.0 {
		t.Fatalf("clampSynthesisSpeed(4.0) = %v, want 2.0", got)
	}
}
