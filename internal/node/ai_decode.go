package node

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"mime"
	"strconv"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Google returns mono little-endian linear PCM for speech. Wrap it before
// handing it to existing audio players instead of labeling raw bytes as WAV.
func aiWAV(pcm []byte, rate int) []byte {
	wav := make([]byte, 44+len(pcm))
	copy(wav, "RIFF")
	put := binary.LittleEndian.PutUint32
	put(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	put(wav[16:], 16)
	wav[20], wav[22] = 1, 1
	put(wav[24:], uint32(rate))
	put(wav[28:], uint32(rate*2))
	wav[32], wav[34] = 2, 16
	copy(wav[36:], "data")
	put(wav[40:], uint32(len(pcm)))
	copy(wav[44:], pcm)
	return wav
}

type aiCompletion struct {
	Text    *string
	Choices []struct{ Message struct{ Content *string } }
	Output  []struct {
		Content []struct {
			Type string
			Text *string
		}
	}
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text       *string
				Thought    bool
				InlineData *struct {
					MIMEType string
					Data     []byte
				}
			}
		}
	}
	Usage struct {
		Prompt     uint64 `json:"prompt_tokens"`
		Completion uint64 `json:"completion_tokens"`
		Input      uint64 `json:"input_tokens"`
		Output     uint64 `json:"output_tokens"`
	}
	UsageMetadata struct{ PromptTokenCount, CandidatesTokenCount uint64 }
}

func (c *aiCompletion) gemini(speech bool) (protocol.AIResult, error) {
	var out protocol.AIResult
	if len(c.Candidates) == 0 {
		return out, errAIResponse
	}
	var text strings.Builder
	found := false
	for _, p := range c.Candidates[0].Content.Parts {
		if p.Thought {
			continue
		}
		if !speech && p.Text != nil {
			text.WriteString(*p.Text)
			found = true
		}
		if speech && p.InlineData != nil {
			mt, params, err := mime.ParseMediaType(p.InlineData.MIMEType)
			if err != nil {
				return out, errAIResponse
			}
			data := p.InlineData.Data
			if mt == "audio/l16" || mt == "audio/pcm" {
				rate := 24000
				if s := params["rate"]; s != "" {
					rate, err = strconv.Atoi(s)
				}
				if err != nil || rate < 8000 || rate > 96000 || len(data) == 0 || len(data)%2 != 0 {
					return out, errAIResponse
				}
				mt, data = "audio/wav", aiWAV(data, rate)
			}
			return protocol.AIResult{MIME: mt, Data: data}, nil
		}
	}
	if !found {
		return out, errAIResponse
	}
	out.Text = text.String()
	return out, nil
}

func decodeAI(binding model.Binding, b protocol.AIBinding, r protocol.AIRequest, response moduleapi.AIHTTPOutput) (protocol.AIResult, error) {
	var out protocol.AIResult
	gemini := binding.Provider.Api == protocol.ConversationModelApiGemini
	body := response.Body
	if r.Capability == protocol.AISpeech && !gemini {
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) == 0 || trimmed[0] == '<' || trimmed[0] == '{' || trimmed[0] == '[' {
			return out, errAIResponse
		}
		mt := response.ContentType
		if mt == "application/octet-stream" || mt == "" {
			mt = "audio/mpeg"
		}
		return protocol.AIResult{MIME: mt, Data: body}, nil
	}
	if r.Capability == protocol.AIEmbedding || r.Capability == protocol.AIRerank {
		return decodeAIRanking(body, r, gemini)
	}
	var c aiCompletion
	if json.Unmarshal(body, &c) != nil {
		return out, errAIResponse
	}
	switch {
	case gemini:
		var err error
		out, err = c.gemini(r.Capability == protocol.AISpeech)
		if err != nil {
			return out, err
		}
	case r.Capability == protocol.AITranscription:
		if c.Text == nil {
			return out, errAIResponse
		}
		out.Text = *c.Text
	case usesResponses(binding.Provider, b):
		var parts []string
		for _, m := range c.Output {
			for _, p := range m.Content {
				if p.Type == "output_text" && p.Text != nil {
					parts = append(parts, *p.Text)
				}
			}
		}
		if len(parts) == 0 {
			return out, errAIResponse
		}
		out.Text = strings.Join(parts, "")
	default:
		if len(c.Choices) == 0 || c.Choices[0].Message.Content == nil {
			return out, errAIResponse
		}
		out.Text = *c.Choices[0].Message.Content
	}
	if r.Capability == protocol.AIDecision {
		var result struct {
			Probabilities map[string][]float64 `json:"probabilities"`
		}
		if json.Unmarshal([]byte(out.Text), &result) != nil {
			return protocol.AIResult{}, errAIResponse
		}
		decision, err := decisionResponse(r.Decision, moduleapi.DecisionResult{
			Probabilities: result.Probabilities,
			InputTokens:   max(c.Usage.Input, c.Usage.Prompt, c.UsageMetadata.PromptTokenCount),
			OutputTokens:  max(c.Usage.Output, c.Usage.Completion, c.UsageMetadata.CandidatesTokenCount),
		})
		if err != nil {
			return protocol.AIResult{}, err
		}
		value := decision.Data.(protocol.DecisionResponse)
		out = protocol.AIResult{Decision: &value}
	}
	return out, nil
}

func decodeAIRanking(data []byte, r protocol.AIRequest, gemini bool) (protocol.AIResult, error) {
	var out protocol.AIResult
	var items struct {
		Data []struct {
			Index     *int
			Embedding []float32
		}
		Embeddings []struct{ Values []float32 }
		Results    []struct {
			Index *int
			Score *float64 `json:"relevance_score"`
		}
	}
	if json.Unmarshal(data, &items) != nil {
		return out, errAIResponse
	}
	n := len(r.Texts)
	seen := make([]bool, n)
	valid := func(i *int) bool {
		if i == nil || *i < 0 || *i >= n || seen[*i] {
			return false
		}
		seen[*i] = true
		return true
	}
	switch {
	case r.Capability == protocol.AIRerank:
		if len(items.Results) != n {
			return out, errAIResponse
		}
		out.Scores = make([]float64, n)
		for _, x := range items.Results {
			if !valid(x.Index) || x.Score == nil {
				return out, errAIResponse
			}
			out.Scores[*x.Index] = *x.Score
		}
	case gemini:
		for _, x := range items.Embeddings {
			out.Vectors = append(out.Vectors, x.Values)
		}
	default:
		if len(items.Data) != n {
			return out, errAIResponse
		}
		out.Vectors = make([][]float32, n)
		for _, x := range items.Data {
			if !valid(x.Index) {
				return out, errAIResponse
			}
			out.Vectors[*x.Index] = x.Embedding
		}
	}
	return out, nil
}
