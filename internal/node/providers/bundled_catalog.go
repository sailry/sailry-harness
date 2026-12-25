package providers

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"sync"
)

//go:embed data/model-catalog.json
var bundledCatalogJSON []byte

var bundledCatalog = sync.OnceValues(func() (*CatalogDownload, error) {
	return ParseCatalog(bundledCatalogJSON)
})

// BundledCatalog provides the build's validated offline metadata snapshot.
// Its returned entries and bodies are shared and must not be modified.
func BundledCatalog() (*CatalogDownload, error) {
	return bundledCatalog()
}

// BundledCatalogProvider resolves an unambiguous catalog endpoint from the
// pinned snapshot independently of which model metadata snapshot is active.
func BundledCatalogProvider(endpoint string) (string, error) {
	catalog, err := BundledCatalog()
	if err != nil {
		return "", err
	}
	return catalog.endpoints[strings.TrimRight(endpoint, "/")], nil
}

// CanonicalModelInfo holds the normalized short ID, models.dev canonical
// display name, canonical model family/brand slug, and output kind ("chat",
// "image", "video", "audio", "embedding") for a model identifier.
type CanonicalModelInfo struct {
	ID          string // short ID after last '/', e.g. "claude-sonnet-4-6"
	Name        string // models.dev canonical name, or ID if unlisted
	Family      string // canonical brand slug ("openai", "anthropic", "gemini", "deepseek", ...)
	Kind        string // "chat", "image", "video", "audio", "embedding" (empty if unknown)
	ReleaseDate string // ISO date "YYYY-MM-DD" from models.dev release_date / last_updated
}

// CanonicalModelShortID returns the last '/'-delimited segment of a model
// identifier (e.g. "openai/gpt-5.4" -> "gpt-5.4").
func CanonicalModelShortID(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.LastIndex(s, "/"); i >= 0 && i+1 < len(s) {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

var canonicalModelIndex = sync.OnceValue(func() map[string]CanonicalModelInfo {
	catalog, err := BundledCatalog()
	if err != nil || catalog == nil {
		return nil
	}
	return buildCanonicalModelIndex(catalog)
})

func buildCanonicalModelIndex(catalog *CatalogDownload) map[string]CanonicalModelInfo {
	index := make(map[string]CanonicalModelInfo, 2048)
	priority := make(map[string]int, 2048)
	for _, entry := range catalog.Entries {
		// ParseCatalog already validated the entry. Decode only display fields
		// and avoid constructing the full capability metadata again.
		var meta struct {
			Name       *string `json:"name"`
			Modalities struct {
				Outputs []string `json:"output"`
			} `json:"modalities"`
			CanonicalModelID string `json:"canonical_model_id"`
			ReleaseDate      string `json:"release_date"`
			LastUpdated      string `json:"last_updated"`
		}
		_ = json.Unmarshal(entry.Body, &meta)
		shortID := CanonicalModelShortID(entry.ID)
		if shortID == "" {
			continue
		}
		key := strings.ToLower(shortID)
		fam, prio := catalogProviderFamily(entry.Provider, key)
		if fam == "" {
			fam = InferModelFamily(shortID)
		}
		name := entry.ID
		if meta.Name != nil {
			name = strings.TrimSpace(*meta.Name)
		}
		if name == "" {
			name = shortID
		}
		// Prefer first-party providers over aggregators, and exact short IDs
		// over prefixed variants when priorities tie.
		exactBonus := 0
		if !strings.Contains(entry.ID, "/") {
			exactBonus = 1
		}
		canonID := shortID
		if cid := CanonicalModelShortID(meta.CanonicalModelID); cid != "" {
			canonID = cid
		}
		relDate := strings.TrimSpace(meta.ReleaseDate)
		if relDate == "" {
			relDate = strings.TrimSpace(meta.LastUpdated)
		}
		score := prio*2 + exactBonus
		if prev, exists := priority[key]; !exists || score > prev {
			if existing, ok := index[key]; ok && relDate == "" {
				relDate = existing.ReleaseDate
			}
			priority[key] = score
			index[key] = CanonicalModelInfo{
				ID:          canonID,
				Name:        name,
				Family:      fam,
				Kind:        classifyOutputsKind(meta.Modalities.Outputs),
				ReleaseDate: relDate,
			}
		} else if existing := index[key]; existing.ReleaseDate == "" && relDate != "" {
			existing.ReleaseDate = relDate
			index[key] = existing
		}
	}
	return index
}

// LookupCanonicalModel resolves a provider-local or prefixed model ID against
// the bundled models.dev catalog and family heuristics.
func LookupCanonicalModel(rawID string) CanonicalModelInfo {
	shortID := CanonicalModelShortID(rawID)
	if shortID == "" {
		return CanonicalModelInfo{}
	}
	key := strings.ToLower(shortID)
	if idx := canonicalModelIndex(); idx != nil {
		if info, ok := idx[key]; ok {
			if info.Family == "" {
				info.Family = InferModelFamily(shortID)
			}
			return info
		}
	}
	return CanonicalModelInfo{
		ID:     shortID,
		Name:   shortID,
		Family: InferModelFamily(shortID),
	}
}

func catalogProviderFamily(provider, lowerShortID string) (family string, priority int) {
	switch strings.ToLower(provider) {
	case "openai":
		return "openai", 10
	case "anthropic":
		return "anthropic", 10
	case "google":
		return "gemini", 10
	case "deepseek":
		return "deepseek", 10
	case "alibaba", "alibaba-cn", "qwen":
		return "qwen", 10
	case "zhipuai", "zhipuai-coding-plan", "zai", "zai-coding-plan":
		return "zhipu", 10
	case "moonshotai", "moonshotai-cn":
		return "moonshot", 10
	case "minimax", "minimax-cn", "minimax-coding-plan":
		return "minimax", 10
	case "xai":
		return "xai", 10
	case "mistral":
		return "mistral", 10
	case "meta":
		return "meta", 10
	case "google-vertex", "google-vertex-anthropic":
		if fam := InferModelFamily(lowerShortID); fam != "" {
			return fam, 7
		}
		return "gemini", 7
	case "amazon-bedrock", "azure", "github-copilot":
		return InferModelFamily(lowerShortID), 5
	default:
		return InferModelFamily(lowerShortID), 1
	}
}

// InferModelFamily infers a canonical brand slug from a short model ID when
// the model is unlisted or supplied through an aggregator/proxy channel.
func InferModelFamily(shortID string) string {
	s := strings.ToLower(CanonicalModelShortID(shortID))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "claude"):
		return "anthropic"
	case strings.HasPrefix(s, "gpt"), strings.HasPrefix(s, "chatgpt"), strings.Contains(s, "codex"),
		hasOpenAIReasonerPrefix(s):
		return "openai"
	case strings.Contains(s, "gemini"), strings.Contains(s, "gemma"):
		return "gemini"
	case strings.Contains(s, "deepseek"):
		return "deepseek"
	case strings.Contains(s, "qwen"), strings.HasPrefix(s, "qwq"), strings.HasPrefix(s, "qvq"):
		return "qwen"
	case strings.HasPrefix(s, "glm"), strings.Contains(s, "chatglm"):
		return "zhipu"
	case strings.Contains(s, "kimi"), strings.Contains(s, "moonshot"):
		return "moonshot"
	case strings.Contains(s, "minimax"), strings.HasPrefix(s, "abab"):
		return "minimax"
	case strings.Contains(s, "grok"):
		return "xai"
	case strings.Contains(s, "mistral"), strings.Contains(s, "codestral"), strings.Contains(s, "pixtral"),
		strings.Contains(s, "devstral"), strings.Contains(s, "ministral"), strings.Contains(s, "mixtral"):
		return "mistral"
	case strings.Contains(s, "llama"):
		return "meta"
	default:
		return ""
	}
}

func hasOpenAIReasonerPrefix(s string) bool {
	for _, p := range []string{"o1", "o3", "o4"} {
		if s == p || strings.HasPrefix(s, p+"-") || strings.HasPrefix(s, p+".") {
			return true
		}
	}
	return false
}

func classifyOutputsKind(outputs []string) string {
	if len(outputs) == 0 {
		return ""
	}
	if slices.Contains(outputs, "text") {
		return "chat"
	}
	switch {
	case slices.Contains(outputs, "image"):
		return "image"
	case slices.Contains(outputs, "video"):
		return "video"
	case slices.Contains(outputs, "audio"), slices.Contains(outputs, "music"):
		return "audio"
	default:
		return "embedding"
	}
}

// ClassifyModelKind resolves whether a model is a language/chat model ("chat")
// or a specialized non-language model ("image", "video", "audio", "embedding").
// Explicit channel outputs take precedence, then models.dev metadata, then ID
// heuristics, defaulting to "chat".
func ClassifyModelKind(rawID string, outputs []string) string {
	if kind := classifyOutputsKind(outputs); kind != "" {
		return kind
	}
	if info := LookupCanonicalModel(rawID); info.Kind != "" {
		return info.Kind
	}
	if kind := InferModelKind(rawID); kind != "" {
		return kind
	}
	return "chat"
}

// InferModelKind classifies well-known non-chat model IDs when explicit output
// modalities are unavailable (e.g. custom proxy channels).
func InferModelKind(rawID string) string {
	s := strings.ToLower(CanonicalModelShortID(rawID))
	if s == "" {
		return ""
	}
	switch {
	case strings.Contains(s, "embedding"), strings.HasPrefix(s, "embed-"), strings.HasSuffix(s, "-embed"),
		strings.HasPrefix(s, "bge-"), strings.HasPrefix(s, "e5-"), strings.HasPrefix(s, "gte-"),
		strings.Contains(s, "rerank"), strings.Contains(s, "moderation"):
		return "embedding"
	case strings.Contains(s, "dall-e"), strings.Contains(s, "gpt-image"), strings.Contains(s, "chatgpt-image"),
		strings.HasPrefix(s, "imagen"), strings.Contains(s, "-imagen"),
		strings.HasPrefix(s, "flux"), strings.Contains(s, "midjourney"), strings.Contains(s, "stable-diffusion"),
		strings.HasPrefix(s, "sdxl"), strings.HasPrefix(s, "sd3"),
		strings.Contains(s, "ideogram"), strings.Contains(s, "recraft"), strings.Contains(s, "kolors"),
		strings.Contains(s, "cogview"), strings.Contains(s, "jimeng"), strings.Contains(s, "seedream"),
		strings.Contains(s, "wanx"), strings.Contains(s, "qwen-image"), strings.Contains(s, "grok-2-image"),
		strings.Contains(s, "grok-imagine"),
		(!strings.Contains(s, "gemini") && (strings.Contains(s, "-image-") || strings.HasSuffix(s, "-image"))):
		return "image"
	case strings.HasPrefix(s, "sora"), strings.Contains(s, "-sora"),
		strings.HasPrefix(s, "veo"), strings.Contains(s, "-veo"),
		strings.HasPrefix(s, "kling"), strings.Contains(s, "cogvideo"), strings.Contains(s, "seedance"),
		strings.HasPrefix(s, "vidu"), strings.Contains(s, "hailuo"), strings.Contains(s, "minimax-video"):
		return "video"
	case strings.HasPrefix(s, "tts-"), strings.HasSuffix(s, "-tts"), strings.Contains(s, "-tts-"),
		strings.HasPrefix(s, "whisper"), strings.Contains(s, "-whisper"),
		strings.Contains(s, "transcribe"), strings.Contains(s, "cosyvoice"),
		strings.Contains(s, "fish-speech"), strings.HasPrefix(s, "eleven_"),
		strings.HasPrefix(s, "suno"), strings.HasPrefix(s, "lyria"):
		return "audio"
	default:
		return ""
	}
}
