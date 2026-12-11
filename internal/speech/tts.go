package speech

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"unsafe"
)

// KokoroConfig describes local file paths for a sherpa-onnx Kokoro TTS model.
type KokoroConfig struct {
	Model    string
	Voices   string
	Tokens   string
	DataDir  string
	DictDir  string
	Lexicon  string
	Lang     string
	RuleFSTs string
	Threads  int
}

// Synthesizer wraps one loaded sherpa-onnx OfflineTts handle for local speech synthesis.
type Synthesizer struct {
	mu          sync.Mutex
	handle      uintptr
	sampleRate  int32
	numSpeakers int32
}

// NewKokoroSynthesizer loads a local Kokoro ONNX TTS model via sherpa-onnx.
// If sherpa-onnx has not been loaded yet, it calls Initialize() automatically.
func NewKokoroSynthesizer(cfg KokoroConfig) (*Synthesizer, error) {
	mutex.Lock()
	ready := loaded != ""
	mutex.Unlock()
	if !ready {
		if err := Initialize(); err != nil {
			return nil, err
		}
	}
	mutex.Lock()
	hasTTS := ttsLoaded
	mutex.Unlock()
	if !hasTTS {
		return nil, fmt.Errorf("%w: sherpa-onnx offline TTS symbols unavailable", ErrUnavailable)
	}
	if strings.TrimSpace(cfg.Model) == "" || strings.TrimSpace(cfg.Voices) == "" || strings.TrimSpace(cfg.Tokens) == "" {
		return nil, ErrInvalidModel
	}
	for _, s := range []string{cfg.Model, cfg.Voices, cfg.Tokens, cfg.DataDir, cfg.DictDir, cfg.Lexicon, cfg.Lang, cfg.RuleFSTs} {
		if strings.ContainsRune(s, 0) {
			return nil, ErrInvalidModel
		}
	}
	threads := cfg.Threads
	if threads <= 0 {
		threads = min(max(runtime.NumCPU(), 1), 4)
	}

	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinStr := func(v string) *byte {
		if v == "" {
			return nil
		}
		p := cString(v)
		pinner.Pin(p)
		return p
	}

	config := offlineTtsConfig{
		maxNumSentences: 1,
		silenceScale:    0.2,
	}
	config.model.numThreads = int32(threads)
	config.model.provider = pinStr("cpu")
	config.model.kokoro = offlineTtsKokoroConfig{
		model:       pinStr(cfg.Model),
		voices:      pinStr(cfg.Voices),
		tokens:      pinStr(cfg.Tokens),
		dataDir:     pinStr(cfg.DataDir),
		lengthScale: 1.0,
		dictDir:     pinStr(cfg.DictDir),
		lexicon:     pinStr(cfg.Lexicon),
		lang:        pinStr(cfg.Lang),
	}
	config.ruleFSTs = pinStr(cfg.RuleFSTs)

	handle := createOfflineTts(&config)
	runtime.KeepAlive(&config)
	if handle == 0 {
		return nil, ErrInvalidModel
	}
	sr := offlineTtsSampleRate(handle)
	if sr <= 0 {
		sr = 24000
	}
	ns := offlineTtsNumSpeakers(handle)
	if ns <= 0 {
		ns = 1
	}
	return &Synthesizer{
		handle:      handle,
		sampleRate:  sr,
		numSpeakers: ns,
	}, nil
}

// SampleRate returns the output sample rate in Hz (24000 for Kokoro).
func (s *Synthesizer) SampleRate() int {
	if s == nil {
		return 0
	}
	return int(s.sampleRate)
}

// NumSpeakers returns the number of speaker embeddings in the loaded model.
func (s *Synthesizer) NumSpeakers() int {
	if s == nil {
		return 0
	}
	return int(s.numSpeakers)
}

// Close releases the native sherpa-onnx OfflineTts handle.
func (s *Synthesizer) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != 0 {
		destroyOfflineTts(s.handle)
		s.handle = 0
	}
}

func clampSynthesisSpeed(speed float32) float32 {
	if math.IsNaN(float64(speed)) || math.IsInf(float64(speed), 0) || speed <= 0 {
		return 1.0
	}
	if speed < 0.5 {
		return 0.5
	}
	if speed > 2.0 {
		return 2.0
	}
	return speed
}

// SynthesizeWAV generates 16-bit mono PCM WAV bytes for the given text, speaker ID, and speed.
func (s *Synthesizer) SynthesizeWAV(text string, sid int, speed float32) ([]byte, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	clean := strings.TrimSpace(text)
	if clean == "" || strings.ContainsRune(clean, 0) {
		return nil, errors.New("speech: empty or invalid synthesis text")
	}
	speed = clampSynthesisSpeed(speed)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle == 0 {
		return nil, ErrUnavailable
	}
	if sid < 0 {
		sid = 0
	}
	if s.numSpeakers > 0 && sid >= int(s.numSpeakers) {
		sid = int(s.numSpeakers) - 1
	}

	var pinner runtime.Pinner
	defer pinner.Unpin()
	textPtr := cString(clean)
	pinner.Pin(textPtr)

	audio := offlineTtsGenerate(s.handle, textPtr, int32(sid), speed)
	if audio == nil || audio.samples == nil || audio.n <= 0 {
		if audio != nil {
			destroyOfflineTtsAudio(audio)
		}
		return nil, errors.New("speech: kokoro synthesis produced no audio")
	}
	defer destroyOfflineTtsAudio(audio)

	sr := int(audio.sampleRate)
	if sr <= 0 {
		sr = int(s.sampleRate)
	}
	if sr <= 0 {
		sr = 24000
	}
	samples := unsafe.Slice(audio.samples, int(audio.n))
	return encodeFloat32MonoWAV(samples, sr), nil
}

func encodeFloat32MonoWAV(samples []float32, sampleRate int) []byte {
	dataLen := len(samples) * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))

	for i, f := range samples {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			f = 0
		} else if f > 1 {
			f = 1
		} else if f < -1 {
			f = -1
		}
		v := int16(f * 32767)
		binary.LittleEndian.PutUint16(buf[44+i*2:44+i*2+2], uint16(v))
	}
	return buf
}
