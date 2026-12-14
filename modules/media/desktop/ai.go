package desktop

import (
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func capabilityLabel(c *ui.Context, a *settings.AIEditor, k protocol.AICapability) string {
	for _, spec := range a.Saved.Specs {
		if spec.ID == k && spec.Label != "" {
			return spec.Label
		}
	}
	key := map[protocol.AICapability]string{protocol.AIOCR: "settings_ocr", protocol.AIDecision: "settings_decision", protocol.AIEmbedding: "ai_embedding", protocol.AIRerank: "ai_rerank", protocol.AITranscription: "ai_transcription", protocol.AISpeech: "media_speech_synthesis", protocol.AIImage: "media_image_generation", protocol.AIVideo: "media_video_generation", protocol.AIVision: "media_image_understanding"}[k]
	if key == "" {
		return string(k)
	}
	return i18n.T(c, key)
}

// A suggestion never adds a model to another provider's catalog. A named
// extension match takes precedence over the automatic protocol route.
func modelAdapter(saved protocol.AISettings, k protocol.AICapability, p protocol.ConversationProvider, m protocol.ConversationModel) (string, bool) {
	// The built-in embedding request carries text batches. A catalog name
	// cannot make an image-only model accept text.
	if k == protocol.AIEmbedding && !m.AcceptsInput("text") {
		return "", false
	}
	current := saved.Bindings[k]
	pinned := current.Provider == p.ID && current.Model == m.ID && current.ProviderRevision == p.Revision
	builtin := p.Api.SupportsAI(k) && !(k == protocol.AISpeech && m.MusicOnly())
	var exact string
	var matches int
	var compatible bool
	for _, d := range saved.Drivers {
		if !slices.Contains(d.Capabilities, k) {
			continue
		}
		if !strings.HasPrefix(d.ID, "module:") {
			if builtin && (d.ID == "gemini") == (p.Api == protocol.ConversationModelApiGemini) {
				compatible = true
				if pinned && current.Adapter == d.ID {
					return d.ID, true
				}
			}
			continue
		}
		if pinned && current.Adapter == d.ID {
			return d.ID, true
		}
		if names := d.Models[k]; slices.Contains(names, m.ID) {
			matches++
			exact = d.ID
		}
	}
	if pinned && compatible && !strings.HasPrefix(current.Adapter, "module:") {
		return current.Adapter, true
	}
	if exact != "" {
		return exact, matches == 1
	}
	if compatible && modelSupports(k, m) {
		return "auto", true
	}
	return "", false
}

func modelSupports(k protocol.AICapability, m protocol.ConversationModel) bool {
	id := strings.ToLower(m.ID)
	switch k {
	case protocol.AIOCR:
		return m.AcceptsInput("image") || strings.Contains(id, "ocr")
	case protocol.AITranscription:
		return m.AcceptsInput("audio") || strings.Contains(id, "whisper") || strings.Contains(id, "transcrib") || strings.Contains(id, "sensevoice") || strings.Contains(id, "asr")
	case protocol.AISpeech:
		return slices.Contains(m.Generates, protocol.MediaGenerationSpeech) || !m.CustomCapabilities && (strings.Contains(id, "tts") || strings.Contains(id, "cosyvoice"))
	case protocol.AIEmbedding:
		return !strings.Contains(id, "rerank") && (strings.Contains(id, "embed") || strings.Contains(id, "bge-") || strings.Contains(id, "gte-") || strings.Contains(id, "e5-"))
	case protocol.AIRerank:
		return strings.Contains(id, "rerank")
	case protocol.AIDecision:
		return m.AcceptsInput("text") && (len(m.Outputs) == 0 || slices.Contains(m.Outputs, "text"))
	}
	return false
}

func saveBinding(a *settings.AIEditor, k protocol.AICapability, b protocol.AIBinding) {
	if a.Pending || a.Save == nil {
		return
	}
	next := protocol.AISettings{Revision: a.Saved.Revision, Bindings: maps.Clone(a.Saved.Bindings)}
	if next.Bindings == nil {
		next.Bindings = map[protocol.AICapability]protocol.AIBinding{}
	}
	if b.Model == "" {
		delete(next.Bindings, k)
	} else {
		next.Bindings[k] = b
	}
	a.Save(next)
}
