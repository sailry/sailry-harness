package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
)

// Stateless Responses must send the preceding input followed by *every*
// output item in order. A local summary, edited projection or missing private
// argument cannot safely reconstruct that history.
// https://developers.openai.com/api/docs/guides/persistent-reasoning
type persistentRequest struct {
	Scope    string
	Deadline string
	Prefix   string
	Count    int
	Outputs  map[int]persistentOutput
}

type persistentOutput struct {
	items      json.RawMessage
	signatures []string
}

func persistentOptions(call fantasy.Call) *persistentRequest {
	params, _ := call.ProviderOptions[parametersKey].(*callParameters)
	if params == nil || nativeRequest(call) != nil {
		return nil
	}
	return params.Persistent
}

func persistentScope(binding Binding) string {
	p := binding.Provider
	h := sha256.New()
	fmt.Fprintf(h, "%s/%s/%s/%d/%s\x00%s", binding.Session, binding.Turn, p.ID, p.Revision, binding.Config.Model, CredentialCooldownKey(binding))
	return hex.EncodeToString(h.Sum(nil))
}

func (p *persistentRequest) accept(record canonical.Record, index int) bool {
	if record.Checkpoint() != nil {
		return false
	}
	m := record.Message()
	if m == nil || m.Role != canonical.Assistant {
		return true
	}
	rt := record.Metadata.Runtime
	if rt == nil || rt.Inference == nil || rt.Inference.Persistent == nil {
		return false
	}
	replay := rt.Inference.Persistent
	if replay.Scope != p.Scope || replay.Count <= p.Count || replay.Prefix == "" ||
		len(replay.Output) == 0 || len(replay.Output) > maxPersistentOutputBytes {
		return false
	}
	if _, err := time.Parse(time.RFC3339, replay.Deadline); err != nil {
		return false
	}
	output := persistentOutput{items: replay.Output}
	for _, block := range m.Content {
		if block.Kind != "thinking" {
			continue
		}
		var thinking canonical.Thinking
		if decodeBlock(block.Data, &thinking) != nil || thinking.Signature == nil {
			return false
		}
		output.signatures = append(output.signatures, *thinking.Signature)
	}
	p.Prefix, p.Count, p.Deadline = replay.Prefix, replay.Count, replay.Deadline
	p.Outputs[index] = output
	return true
}

// Only the projection authorized for this request provides message text, tool
// arguments and encrypted reasoning. Their original order and content must
// still match the digest of the completed response.
func (p *persistentRequest) appendMessage(input []any, index int, projected []any) []any {
	output, ok := p.Outputs[index]
	if !ok {
		return append(input, projected...)
	}
	var items []any
	decoder := json.NewDecoder(bytes.NewReader(output.items))
	decoder.UseNumber()
	if decoder.Decode(&items) != nil || len(items) == 0 {
		return nil
	}
	calls := make(map[string]map[string]any)
	var texts []string
	for _, value := range projected {
		item := wireObject(value)
		switch item["type"] {
		case "message":
			for _, content := range wireArray(item["content"]) {
				part := wireObject(content)
				if part["type"] != "output_text" {
					return nil
				}
				if text := wireString(part["text"]); text != "" {
					texts = append(texts, text)
				}
			}
		case "function_call":
			calls[wireString(item["call_id"])] = item
		default:
			return nil
		}
	}
	for _, value := range items {
		item := wireObject(value)
		switch item["type"] {
		case "reasoning_deadline", "current_time_reminder", "clock_call", "clock_call_output":
		case "message":
			if item["role"] != "assistant" {
				return nil
			}
			for _, content := range wireArray(item["content"]) {
				part := wireObject(content)
				if part["type"] != "output_text" {
					return nil
				}
				if text, present := part["text"]; present {
					if text != "" {
						return nil
					}
					continue
				}
				if len(texts) == 0 {
					return nil
				}
				part["text"], texts = texts[0], texts[1:]
			}
		case "reasoning":
			if len(output.signatures) == 0 {
				return nil
			}
			item["encrypted_content"], output.signatures = output.signatures[0], output.signatures[1:]
		case "function_call":
			id := wireString(item["call_id"])
			call := calls[id]
			if call == nil || call["name"] != item["name"] {
				return nil
			}
			item["arguments"] = call["arguments"]
			delete(calls, id)
		default:
			return nil
		}
	}
	if len(calls) != 0 || len(texts) != 0 || len(output.signatures) != 0 {
		return nil
	}
	return append(input, items...)
}

// The digest covers the actual projected input and supplied tools, including
// ephemeral context. It binds replay to a byte-stable prefix without storing
// any private inputs in a second history.
func persistentDigest(prefix string, items []any) string {
	h := sha256.New()
	encoder := json.NewEncoder(h)
	for _, value := range items {
		h.Reset()
		h.Write([]byte(prefix))
		if err := encoder.Encode(value); err != nil {
			return ""
		}
		prefix = hex.EncodeToString(h.Sum(nil))
	}
	return prefix
}

func persistentPrefix(body map[string]any, input []any) string {
	prefix := persistentDigest("sailry-responses-v1", []any{body["instructions"], body["tools"]})
	return persistentDigest(prefix, input)
}

func (p *persistentRequest) apply(body map[string]any, input []any) bool {
	tools := body["tools"]
	body["tools"] = append(wireArray(tools), map[string]any{"type": "clock"})
	if p.Count > len(input) || p.Count > 0 && persistentPrefix(body, input[:p.Count]) != p.Prefix {
		body["tools"] = tools
		return false
	}
	body["input"] = input
	body["store"] = false
	body["include"] = []string{"reasoning.encrypted_content"}
	body["reasoning"] = map[string]any{"experimental": map[string]any{"persistent": map[string]any{"deadline": "24h"}}}
	delete(body, "temperature")
	return true
}

func hasPersistentClock(body map[string]any) bool {
	tools := wireArray(body["tools"])
	return len(tools) > 0 && wireObject(tools[len(tools)-1])["type"] == "clock"
}

func (p *persistentRequest) capture(body map[string]any) *canonical.PersistentReplay {
	if !hasPersistentClock(body) {
		return nil
	}
	input := wireArray(body["input"])
	return &canonical.PersistentReplay{
		Scope: p.Scope, Deadline: p.Deadline, Count: len(input), Prefix: persistentPrefix(body, input),
	}
}

func persistentDeadlineExceeded() *Failure {
	return &Failure{Kind: InvalidRequest, Message: "Persistent reasoning deadline exceeded"}
}

const (
	persistentMetadataKey    = "sailry.persistent"
	maxPersistentOutputBytes = 8 << 20
)

// Capture only the complete terminal output. Stream deltas and partially
// emitted tool calls are not a replayable response.
func capturePersistentOutput(replay *canonical.PersistentReplay, output []any) bool {
	if len(output) == 0 || replay.Prefix == "" {
		return false
	}
	replay.Prefix = persistentDigest(replay.Prefix, output)
	replay.Count += len(output)
	items := make([]any, 0, len(output))
	for _, value := range output {
		item := wireObject(value)
		switch wireString(item["type"]) {
		case "reasoning_deadline":
			deadline := wireString(item["deadline"])
			if _, err := time.Parse(time.RFC3339, deadline); err != nil {
				return false
			}
			replay.Deadline = deadline
		case "current_time_reminder", "clock_call", "clock_call_output":
		case "message":
			if item["role"] != "assistant" {
				return false
			}
			parts := slices.Clone(wireArray(item["content"]))
			for i, content := range parts {
				part := wireObject(content)
				if part["type"] != "output_text" {
					return false
				}
				if wireString(part["text"]) != "" {
					part = maps.Clone(part)
					delete(part, "text")
					parts[i] = part
				}
			}
			item = maps.Clone(item)
			item["content"] = parts
		case "reasoning":
			if wireString(item["encrypted_content"]) == "" {
				return false
			}
			item = maps.Clone(item)
			delete(item, "encrypted_content")
		case "function_call":
			item = maps.Clone(item)
			delete(item, "arguments")
		default:
			return false
		}
		items = append(items, item)
	}
	if replay.Deadline == "" || replay.Prefix == "" {
		return false
	}
	raw, err := json.Marshal(items)
	if err != nil || len(raw) > maxPersistentOutputBytes {
		return false
	}
	replay.Output = raw
	return true
}

type persistentMetadata struct{ Replay *canonical.PersistentReplay }

func (*persistentMetadata) Options()                          {}
func (m persistentMetadata) MarshalJSON() ([]byte, error)     { return json.Marshal(m.Replay) }
func (m *persistentMetadata) UnmarshalJSON(data []byte) error { return json.Unmarshal(data, &m.Replay) }

// StreamPersistent returns the finalized response envelope for this turn.
func StreamPersistent(part fantasy.StreamPart) *canonical.PersistentReplay {
	if part.Type == fantasy.StreamPartTypeFinish {
		if m, ok := part.ProviderMetadata[persistentMetadataKey].(*persistentMetadata); ok && m != nil {
			return m.Replay
		}
	}
	return nil
}
