package desktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func capabilityPage(t *testing.T, s *settings.State, width int, lang string) *ui.Tester {
	t.Helper()
	s.SetNativePages(shell.Assemble(Register).SettingsPages)
	s.Open(settings.Media)
	tt := uitest.Fast(func(c *ui.Context) { i18n.Bind(c, testCatalog); settings.Page(c, s, nil, settings.Look{}) }, width, 850, lang)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt
}

func TestCapabilityRows(t *testing.T) {
	s := settings.New()
	p := protocol.ConversationProvider{ID: protocol.NewProviderID(), Api: protocol.ConversationModelApiChatCompletions, Enabled: true, Name: "Example", Revision: 7, Models: []protocol.ConversationModel{{ID: "scan", Vision: true}, {ID: "BAAI/bge-m3"}, {ID: "image-embedding", Inputs: []string{"image"}}, {ID: "locked", Vision: true, Locked: true}}}
	v := protocol.DefaultAISettings()
	v.Capabilities = []protocol.AICapability{protocol.AIVision, protocol.AIImage, protocol.AIVideo, protocol.AIOCR, protocol.AIEmbedding}
	v.Drivers = []protocol.AIDriver{{ID: "openai", Label: "OpenAI", Capabilities: []protocol.AICapability{protocol.AIOCR, protocol.AIEmbedding}, Models: map[protocol.AICapability][]string{protocol.AIOCR: {"not-configured"}}}}
	v.Bindings[protocol.AISpeech] = protocol.AIBinding{Model: "hidden"}
	var saved protocol.AISettings
	s.AI = &settings.AIEditor{Save: func(next protocol.AISettings) { saved = next }}
	s.AI.Update(v, []protocol.ConversationProvider{p})
	tt := capabilityPage(t, s, 720, "en")
	var last ui.Rect
	for i, label := range []string{"Image understanding", "Image generation", "Video generation", "OCR", "Embeddings"} {
		row, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || row.Expanded || row.Value == "" ||
			i > 0 && (row.Bounds.X != last.X || row.Bounds.W != last.W || row.Bounds.Y <= last.Y+last.H) {
			t.Fatalf("%s: %+v %q", label, row, tt.Texts())
		}
		last = row.Bounds
	}
	for _, label := range []string{"Capability", "Driver", "Channel", "Vector dimensions", "Save", "Speech synthesis", "hidden"} {
		if slices.Contains(tt.Texts(), label) {
			t.Fatal(tt.Texts())
		}
	}
	click(t, tt, ui.RoleButton, "OCR")
	s.Refresh()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "scan"); !ok {
		t.Fatal("an unchanged settings refresh dismissed the capability picker")
	}
	for _, id := range []string{"locked", "not-configured", "BAAI/bge-m3"} {
		if _, ok := tt.AccessByRole(ui.RoleListItem, id); ok {
			t.Fatal(id)
		}
	}
	click(t, tt, ui.RoleListItem, "scan")
	b := saved.Bindings[protocol.AIOCR]
	if b.Model != "scan" || b.Provider != p.ID || b.ProviderRevision != 7 || b.Adapter != "auto" || b.AllowBackground || saved.Bindings[protocol.AISpeech].Model != "hidden" {
		t.Fatal(saved)
	}
	v.Bindings = saved.Bindings
	s.AI.Update(v, []protocol.ConversationProvider{p})
	s.Refresh()
	tt.Frame()
	click(t, tt, ui.RoleButton, "Embeddings")
	if _, ok := tt.AccessByRole(ui.RoleListItem, "image-embedding"); ok {
		t.Fatal("image-only model offered for text batches")
	}
	click(t, tt, ui.RoleListItem, "BAAI/bge-m3")
	if b := saved.Bindings[protocol.AIEmbedding]; b.Model != "BAAI/bge-m3" || b.Dimension != 0 || b.AllowBackground {
		t.Fatal(saved)
	}
	click(t, tt, ui.RoleButton, "OCR")
	click(t, tt, ui.RoleListItem, "Off")
	if _, ok := saved.Bindings[protocol.AIOCR]; ok {
		t.Fatal("failed to clear")
	}
}

func TestExtensionCapabilityEditor(t *testing.T) {
	const k protocol.AICapability = "acme.extract"
	s := settings.New()
	p := protocol.ConversationProvider{ID: protocol.NewProviderID(), Enabled: true, Name: "Example", Revision: 7, Models: []protocol.ConversationModel{{ID: "extract-v1"}}}
	v := protocol.DefaultAISettings()
	v.Capabilities = []protocol.AICapability{k}
	v.Specs = []protocol.AICapabilitySpec{{ID: k, Label: "Extract"}}
	v.Drivers = []protocol.AIDriver{{ID: "module:acme", Capabilities: v.Capabilities, Models: map[protocol.AICapability][]string{k: {"extract-v1"}}}}
	var saved protocol.AISettings
	s.AI = &settings.AIEditor{Save: func(next protocol.AISettings) { saved = next }}
	s.AI.Update(v, []protocol.ConversationProvider{p})
	tt := capabilityPage(t, s, 720, "en")
	click(t, tt, ui.RoleButton, "Extract")
	click(t, tt, ui.RoleListItem, "extract-v1")
	if b := saved.Bindings[k]; b.Adapter != "module:acme" || b.Model != "extract-v1" || b.Provider != p.ID {
		t.Fatal(saved)
	}
	if _, ok := v.Bindings[k]; ok {
		t.Fatal("mutated committed bindings")
	}
}

func TestCapabilityRowSummaries(t *testing.T) {
	s := settings.New()
	p := protocol.ConversationProvider{ID: protocol.NewProviderID(), Api: protocol.ConversationModelApiChatCompletions, Enabled: true, Revision: 1, Models: []protocol.ConversationModel{{ID: "scan", Vision: true}}}
	v := protocol.DefaultAISettings()
	v.Capabilities = []protocol.AICapability{protocol.AIVision, protocol.AIImage, protocol.AIVideo, protocol.AIOCR}
	v.Drivers = []protocol.AIDriver{{ID: "openai", Capabilities: []protocol.AICapability{protocol.AIOCR}}}
	v.Bindings[protocol.AIOCR] = protocol.AIBinding{Model: "scan", Adapter: "auto", Provider: p.ID, ProviderRevision: p.Revision}
	s.AI = &settings.AIEditor{}
	s.AI.Update(v, []protocol.ConversationProvider{p})
	tt := capabilityPage(t, s, 380, "zh-CN")
	for _, key := range []string{"media_image_understanding", "media_image_generation", "media_video_generation", "settings_ocr"} {
		label := testCatalog.In("zh-CN", key)
		row, ok := tt.AccessByRole(ui.RoleButton, label)
		if label == key || !ok || row.Bounds.X < 0 || row.Bounds.X+row.Bounds.W > 380 {
			t.Fatalf("%s: %+v %q", key, row, tt.Texts())
		}
		if key == "settings_ocr" && row.Value != "scan" {
			t.Fatal(row.Value)
		}
	}
	p.Revision++
	s.AI.Update(v, []protocol.ConversationProvider{p})
	s.Refresh()
	tt.Frame()
	if row, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("zh-CN", "settings_ocr")); !ok || row.Description != testCatalog.In("zh-CN", "media_model_unavailable") {
		t.Fatal(row)
	}
}

func TestOCRModelRouting(t *testing.T) {
	p := protocol.ConversationProvider{ID: protocol.NewProviderID(), Revision: 2, Api: protocol.ConversationModelApiChatCompletions}
	m := protocol.ConversationModel{ID: "doc-reader", Vision: true}
	cfg := protocol.DefaultAISettings()
	driver := protocol.AIDriver{ID: "module:scan", Capabilities: []protocol.AICapability{protocol.AIOCR}}
	cfg.Drivers = []protocol.AIDriver{driver}
	if _, ok := modelAdapter(cfg, protocol.AIOCR, p, m); ok {
		t.Fatal("unmatched extension claimed a model")
	}
	cfg.Drivers[0].Models = map[protocol.AICapability][]string{protocol.AIOCR: {m.ID}}
	if id, ok := modelAdapter(cfg, protocol.AIOCR, p, m); !ok || id != driver.ID {
		t.Fatal("declared OCR model did not match")
	}
	other := cfg.Drivers[0]
	other.ID = "module:alternate"
	cfg.Drivers = append(cfg.Drivers, other)
	if _, ok := modelAdapter(cfg, protocol.AIOCR, p, m); ok {
		t.Fatal("ambiguous driver picked silently")
	}
	cfg.Bindings[protocol.AIOCR] = protocol.AIBinding{Provider: p.ID, ProviderRevision: p.Revision, Model: m.ID, Adapter: other.ID}
	if id, ok := modelAdapter(cfg, protocol.AIOCR, p, m); !ok || id != other.ID {
		t.Fatal("existing assignment lost")
	}
	p.Revision++
	if _, ok := modelAdapter(cfg, protocol.AIOCR, p, m); ok {
		t.Fatal("trusted a stale account revision")
	}
}

func TestAudioInputAndSynthesisAreIndependent(t *testing.T) {
	cfg := protocol.DefaultAISettings()
	cfg.Drivers = []protocol.AIDriver{{ID: "gemini", Capabilities: []protocol.AICapability{protocol.AISpeech, protocol.AITranscription}}}
	p := protocol.ConversationProvider{Api: protocol.ConversationModelApiGemini}
	m := protocol.ConversationModel{ID: "listen", Inputs: []string{"audio"}, Outputs: []string{"text", "audio"}}
	if _, ok := modelAdapter(cfg, protocol.AITranscription, p, m); !ok {
		t.Fatal("missing audio input")
	}
	if _, ok := modelAdapter(cfg, protocol.AISpeech, p, m); ok {
		t.Fatal("native audio output advertised synthesis")
	}
	m.Outputs = []string{"audio", "music"}
	m.Generates = []protocol.MediaGeneration{protocol.MediaGenerationSpeech}
	if _, ok := modelAdapter(cfg, protocol.AISpeech, p, m); ok {
		t.Fatal("legacy music-only entry offered as TTS")
	}
	m.Outputs = append(m.Outputs, "tts")
	if _, ok := modelAdapter(cfg, protocol.AISpeech, p, m); !ok {
		t.Fatal("dual use model missing from TTS")
	}
}
