package node

import (
	"context"
	"database/sql"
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
	"github.com/sailry/sailry-harness/internal/node/store"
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
	return h.SpeakWithReference(ctx, modelRef, text, voice, speed, nil, "")
}

const maxReferenceAudioBytes = 16 << 20

func sanitizeReferenceAudioExt(raw string) (string, error) {
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "."))
	if ext == "" {
		return "", nil
	}
	if len(ext) > 16 || strings.ContainsFunc(ext, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	}) {
		return "", mediaFault(protocol.ErrorCodeInvalidRequest, "reference audio extension is invalid")
	}
	return ext, nil
}

func (h nodeModuleHost) SpeakWithReference(ctx context.Context, modelRef, text, voice string, speed float64, refAudio []byte, refExt string) (string, string, []byte, error) {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > model.MaxSpeechCharacters {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "speech text must contain 1–4096 characters")
	}
	v := strings.TrimSpace(voice)
	if v == "" {
		v = defaultSpeechName
	}
	if len(v) > 64 || !utf8.ValidString(v) || strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "speech voice is invalid")
	}
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0 || speed > 4.0 {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "speech speed must be between 0 and 4.0")
	}
	if len(refAudio) > maxReferenceAudioBytes {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "reference audio exceeds size limit")
	}
	cleanExt, extErr := sanitizeReferenceAudioExt(refExt)
	if extErr != nil {
		return "", "", nil, extErr
	}
	ref := strings.TrimSpace(modelRef)
	r, rerr := h.moduleMediaRoute(ctx, protocol.MediaKindSpeech, ref)
	if rerr != nil {
		return "", "", nil, rerr
	}
	binding, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	if err != nil {
		return "", "", nil, mediaModelFault(err)
	}
	resolvedRef := r.provider.ID.String() + "/" + r.model
	output, err := model.SynthesizeSpeechWithReference(ctx, binding, text, v, speed, refAudio, cleanExt)
	if err != nil {
		return "", "", nil, mediaModelFault(err)
	}
	return resolvedRef, output.MediaType, output.Data, nil
}

func (h nodeModuleHost) moduleMusicRoute(ctx context.Context, ref string) (mediaRoute, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return mediaRoute{}, mediaFault(protocol.ErrorCodeUnavailable, "node storage is unavailable")
	}
	var route mediaRoute
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var b protocol.MediaBinding
		if ref == "" {
			configured, err := store.DefaultManagedMusicBinding(ctx, db)
			if err != nil {
				return err
			}
			if configured == nil {
				return mediaFault(protocol.ErrorCodeNotConfigured, "select a compatible music model")
			}
			b = *configured
		} else {
			provider, name, ok := strings.Cut(ref, "/")
			id, err := protocol.ParseProviderID(provider)
			if !ok || err != nil || name == "" {
				return mediaFault(protocol.ErrorCodeInvalidRequest, "expected provider-id/model reference")
			}
			b.Provider = id
			b.Model = name
		}
		p, _, err := store.MediaProvider(ctx, db, protocol.MediaKindSpeech, b)
		if err != nil {
			return err
		}
		if p == nil {
			return mediaFault(protocol.ErrorCodeNotConfigured, "selected music model is unavailable or lacks this capability")
		}
		managed := strings.TrimSpace(p.ManagedSource) != "" &&
			p.ID == store.ManagedProviderID(p.ManagedSource) &&
			h.node.hasManagedRuntime(p.ManagedSource)
		if !managed && (p.Authentication != protocol.AuthenticationApiKey || p.Credential == nil) {
			return mediaFault(protocol.ErrorCodeNotConfigured, "select a user API-key media provider")
		}
		for _, m := range p.Models {
			if m.ID == b.Model && !m.Locked {
				if ch, ok := model.MediaChannelFor(protocol.MediaKindSpeech, *p, m); ok && model.ModelSupportsMusic(m) {
					route = mediaRoute{provider: *p, model: b.Model, channel: ch, assigned: true}
					return nil
				}
			}
		}
		return mediaFault(protocol.ErrorCodeNotConfigured, "selected model does not support music generation")
	})
	return route, err
}

func (h nodeModuleHost) GenerateMusic(ctx context.Context, modelRef, prompt, style string, instrumental bool, durationSec int) (string, string, []byte, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return "", "", nil, err
	}
	if durationSec < 0 || durationSec > 600 {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "music duration must be between 0 and 600 seconds")
	}
	if len(style) > 256 || !utf8.ValidString(style) {
		return "", "", nil, mediaFault(protocol.ErrorCodeInvalidRequest, "music style is invalid")
	}
	r, err := h.moduleMusicRoute(ctx, strings.TrimSpace(modelRef))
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
