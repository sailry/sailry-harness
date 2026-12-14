package protocol

import (
	"encoding/json"
	"regexp"
)

// AICapability selects an explicitly bound inference endpoint.
type AICapability string

var aiKindName = regexp.MustCompile(`^[a-z][a-z0-9_]*([.-][a-z0-9_]+)*$`)

// Valid reports whether this is a bounded, stable capability identifier.
// Products can register their own names without extending the wire union.
func (c AICapability) Valid() bool { return len(c) <= 96 && aiKindName.MatchString(string(c)) }

const (
	AIVision        AICapability = "vision"
	AIImage         AICapability = "image"
	AIVideo         AICapability = "video"
	AIOCR           AICapability = "ocr"
	AITranscription AICapability = "transcription"
	AISpeech        AICapability = "speech"
	AIEmbedding     AICapability = "embedding"
	AIRerank        AICapability = "rerank"
	AIDecision      AICapability = "decision"
)

// AIBinding contains references and policy only. The Node pins the provider
// revision on save so an endpoint or account change requires fresh consent.
type AIBinding struct {
	// Options is a non-secret JSON object validated against the selected
	// module's schema together with the built-in binding fields.
	Options          string     `json:"options,omitempty"`
	Provider         ProviderID `json:"provider"`
	ProviderRevision uint64     `json:"provider_revision,omitempty"`
	Model            string     `json:"model"`
	Adapter          string     `json:"adapter,omitempty"`
	Voice            string     `json:"voice,omitempty"`
	Dimension        int        `json:"dimension,omitempty"`
	AllowBackground  bool       `json:"allow_background,omitempty"`
}

// AIDriver advertises a channel adapter. Models are suggestions, not an
// allowlist. Schema is a JSON Schema for the supported binding options.
type AIDriver struct {
	ID           string                    `json:"id"`
	Label        string                    `json:"label"`
	Capabilities []AICapability            `json:"capabilities"`
	Models       map[AICapability][]string `json:"models,omitempty"`
	Schema       json.RawMessage           `json:"schema,omitempty"`
}

// AICapabilitySpec describes a feature independently of its available drivers.
// Input and Output are JSON Schemas for extension payloads.
type AICapabilitySpec struct {
	ID     AICapability    `json:"id"`
	Label  string          `json:"label"`
	Input  json.RawMessage `json:"input,omitempty"`
	Output json.RawMessage `json:"output,omitempty"`
}

type AISettings struct {
	Specs        []AICapabilitySpec         `json:"specs,omitempty"`
	Capabilities []AICapability             `json:"capabilities,omitempty"`
	Drivers      []AIDriver                 `json:"drivers,omitempty"`
	Revision     uint64                     `json:"revision"`
	Bindings     map[AICapability]AIBinding `json:"bindings"`
}

func DefaultAISettings() AISettings { return AISettings{Bindings: map[AICapability]AIBinding{}} }

// AIRequest never specifies a provider or claims a background permission.
// Data contains encoded media bytes. For reranking Text is the query, Texts
// are documents. Query indicates interactive embedding rather than indexing.
type AIRequest struct {
	// Dimension optionally requests the vector width required by this caller.
	Dimension        int              `json:"dimension,omitempty"`
	Input            json.RawMessage  `json:"input,omitempty"`
	Job              string           `json:"job,omitempty"`
	Capability       AICapability     `json:"capability"`
	ExpectedRevision *uint64          `json:"expected_revision,omitempty"`
	Text             string           `json:"text,omitempty"`
	Texts            []string         `json:"texts,omitempty"`
	Data             []byte           `json:"data,omitempty"`
	MIME             string           `json:"mime,omitempty"`
	Voice            string           `json:"voice,omitempty"`
	Query            bool             `json:"query,omitempty"`
	Decision         *DecisionRequest `json:"decision,omitempty"`
}

type AIUsage struct {
	InputTokens  uint64 `json:"input_tokens,omitempty"`
	OutputTokens uint64 `json:"output_tokens,omitempty"`
}

type AIResult struct {
	Output   json.RawMessage   `json:"output,omitempty"`
	Job      string            `json:"job,omitempty"`
	Usage    *AIUsage          `json:"usage,omitempty"`
	Model    string            `json:"model"`
	Text     string            `json:"text,omitempty"`
	MIME     string            `json:"mime,omitempty"`
	Data     []byte            `json:"data,omitempty"`
	Vectors  [][]float32       `json:"vectors,omitempty"`
	Scores   []float64         `json:"scores,omitempty"`
	Decision *DecisionResponse `json:"decision,omitempty"`
}

// SupportsAI reports the capabilities served by the built-in API codecs.
// Module adapters and the conversation media tools have separate contracts.
func (api ConversationModelApi) SupportsAI(kind AICapability) bool {
	switch kind {
	case AIOCR, AITranscription, AISpeech, AIEmbedding, AIDecision:
	case AIRerank:
		if api == ConversationModelApiGemini {
			return false
		}
	default:
		return false
	}
	switch api {
	case ConversationModelApiGemini, ConversationModelApiChatCompletions, ConversationModelApiResponses, ConversationModelApiAzureOpenAi, ConversationModelApiAzureAi, ConversationModelApiDeepSeek:
		return true
	}
	return false
}
