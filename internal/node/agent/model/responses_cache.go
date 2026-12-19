package model

import (
	"encoding/json"
	"strings"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/observation"
)

func responsesDeveloperPrefix(id string) bool {
	model := strings.ToLower(id[strings.LastIndexByte(id, '/')+1:])
	version, gpt := strings.CutPrefix(model, "gpt-")
	family, _, _ := strings.Cut(version, "-")
	return gpt && (family == "6.2" || family == "6.3")
}

// Use the engine's request-local provenance, never tags in user or tool text.
func trailingRuntimeMeter(call fantasy.Call) string {
	if len(call.Prompt) < 2 {
		return ""
	}
	last := call.Prompt[len(call.Prompt)-1]
	if last.Role != fantasy.MessageRoleUser || len(last.Content) != 1 {
		return ""
	}
	part, ok := last.Content[0].(fantasy.TextPart)
	if !ok {
		return ""
	}
	inventory, _ := call.ProviderOptions[observation.ProviderKey].(*observation.Inventory)
	if inventory == nil || inventory.RuntimeMeter != part.Text {
		return ""
	}
	return inventory.RuntimeMeter
}

func hasResponsesInputOverride(config transportConfig, params *callParameters) bool {
	for _, key := range []string{"input", "previous_response_id", "conversation", "prompt"} {
		if _, ok := config.JSON[key]; ok {
			return true
		}
		if params != nil {
			if _, ok := params.Body[key]; ok {
				return true
			}
		}
	}
	return false
}

func responsesExplicitCache(options any) bool {
	if raw, ok := options.(json.RawMessage); ok {
		var object map[string]any
		return json.Unmarshal(raw, &object) == nil && object["mode"] == "explicit"
	}
	return wireObject(options)["mode"] == "explicit"
}

// Keep each eligible endpoint on replay. The service limits writes per request
// and can still look up older marked prefixes on continuations and forks.
func markResponsesCacheBreakpoints(input []any) {
	developerPrefix := true
	for _, value := range input {
		item := wireObject(value)
		developerPrefix = developerPrefix && item["type"] == "message" && item["role"] == "developer"
		var blocks []any
		switch item["type"] {
		case "message":
			if !developerPrefix && item["role"] != "user" {
				continue
			}
			blocks = wireArray(item["content"])
		case "function_call_output":
			if text, ok := item["output"].(string); ok {
				blocks = []any{map[string]any{"type": "input_text", "text": text}}
				item["output"] = blocks
			} else {
				blocks = wireArray(item["output"])
			}
		default:
			continue
		}
		if len(blocks) == 0 {
			continue
		}
		last := wireObject(blocks[len(blocks)-1])
		switch last["type"] {
		case "input_text", "input_image", "input_file":
			if _, marked := last["prompt_cache_breakpoint"]; !marked {
				last["prompt_cache_breakpoint"] = map[string]any{"mode": "explicit"}
			}
		}
	}
}
