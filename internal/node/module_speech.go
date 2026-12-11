package node

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/speech"
	"github.com/sailry/sailry-harness/internal/speech/models"
)

type speechRecognizerCache struct {
	mu         sync.Mutex
	graph      string
	tokens     string
	lang       speech.Language
	recognizer *speech.Recognizer
}

func (c *speechRecognizerCache) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.recognizer != nil {
		c.recognizer.Close()
		c.recognizer = nil
		c.graph = ""
		c.tokens = ""
	}
}

func (c *speechRecognizerCache) recognize(graph, tokens string, lang speech.Language, samples []float32) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.recognizer == nil || c.graph != graph || c.tokens != tokens || c.lang != lang {
		if c.recognizer != nil {
			c.recognizer.Close()
			c.recognizer = nil
			c.graph = ""
			c.tokens = ""
		}
		recognizer, err := speech.NewRecognizer(graph, tokens, lang)
		if err != nil {
			return "", err
		}
		c.recognizer = recognizer
		c.graph = graph
		c.tokens = tokens
		c.lang = lang
	}
	return c.recognizer.Recognize(samples)
}

func (h nodeModuleHost) Speak(ctx context.Context, text, voice string) (string, string, []byte, error) {
	input := protocol.CommandSynthesizeSpeechPayload{Text: text}
	if voice != "" {
		input.Voice = &voice
	}
	out, err := h.node.synthesizeSpeech(ctx, input)
	if err != nil {
		return "", "", nil, err
	}
	clip := out.Data.(protocol.SpeechAudio)
	data, err := base64.StdEncoding.DecodeString(clip.DataBase64)
	return clip.Provider.String() + "/" + clip.Model, clip.MediaType, data, err
}

func (h nodeModuleHost) SpeakWithModel(ctx context.Context, modelRef, text, voice string, speed float64) (string, string, []byte, error) {
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > model.MaxSpeechCharacters {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "speech text must contain 1–4096 characters")
	}
	v := strings.TrimSpace(voice)
	if v == "" {
		v = defaultSpeechName
	}
	if len(v) > 64 || strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "speech voice is invalid")
	}
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0 {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "speech speed must be a non-negative finite number")
	}
	ref := strings.TrimSpace(modelRef)
	if ref == "" && speed == 0 {
		return h.Speak(ctx, text, v)
	}
	r, rerr := h.moduleMediaRoute(ctx, protocol.MediaKindSpeech, ref)
	if rerr != nil {
		return "", "", nil, rerr
	}
	binding, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	if err != nil {
		return "", "", nil, mediaModelFault(err)
	}
	resolvedRef := r.provider.ID.String() + "/" + r.model
	output, err := model.SynthesizeSpeechWithOptions(ctx, binding, text, v, speed)
	if err != nil {
		return "", "", nil, mediaModelFault(err)
	}
	return resolvedRef, output.MediaType, output.Data, nil
}

func (h nodeModuleHost) GenerateMusic(ctx context.Context, modelRef, prompt, style string, instrumental bool, durationSec int) (string, string, []byte, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return "", "", nil, err
	}
	r, err := h.moduleMediaRoute(ctx, protocol.MediaKindSpeech, strings.TrimSpace(modelRef))
	if err != nil {
		return "", "", nil, err
	}
	binding, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	if err != nil {
		return "", "", nil, mediaModelFault(err)
	}
	output, err := model.GenerateMusic(ctx, binding, prompt, style, instrumental, durationSec)
	if err != nil {
		return "", "", nil, mediaModelFault(err)
	}
	return r.provider.ID.String() + "/" + r.model, output.MediaType, output.Data, nil
}

// Transcribe uses only installed recognition resources in the execution Node's
// own profile. A remote Node cannot access the requesting controller's models.
func (h nodeModuleHost) Transcribe(ctx context.Context, samples []float32) (string, string, error) {
	if len(samples) == 0 || len(samples) > speech.MaxSamples {
		return "", "", mediaFault(protocol.ErrorCodeInvalidRequest, "invalid transcription sample count")
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	dir := filepath.Join(h.node.profile.Ownership.Path, "desktop")
	var selection struct {
		Dictation struct {
			Language string            `json:"language"`
			Model    *protocol.ModelID `json:"model"`
		} `json:"dictation"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "preferences.json"))
	if err == nil {
		if err = json.Unmarshal(b, &selection); err != nil {
			return "", "", mediaFault(protocol.ErrorCodeUnavailable, "unable to read transcription model selection")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	graph, tokens, err := models.InstalledPaths(dir, selection.Dictation.Model)
	if errors.Is(err, models.ErrMissing) || errors.Is(err, os.ErrNotExist) {
		return "", "", mediaFault(protocol.ErrorCodeNotConfigured, "install the selected speech recognition model on this Node")
	}
	if err != nil {
		return "", "", err
	}
	if err = speech.Initialize(); err != nil {
		return "", "", mediaFault(protocol.ErrorCodeNotConfigured, "the local speech recognition runtime is unavailable")
	}
	if err = ctx.Err(); err != nil {
		return "", "", err
	}
	ref := "local/sensevoice-int8"
	if selection.Dictation.Model != nil {
		ref = "local/" + selection.Dictation.Model.String()
	}
	text, err := h.node.speech.recognize(graph, tokens, speech.ParseLanguage(selection.Dictation.Language), samples)
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	return ref, text, err
}
