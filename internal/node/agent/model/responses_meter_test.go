package model

import (
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/observation"
)

func TestResponsesRuntimeMeterBoundaries(t *testing.T) {
	t.Parallel()
	const meter = "<runtime-meter>ctx: 179k/400k (44%) | step: 3 | elapsed: 30s</runtime-meter>"
	for _, variant := range []string{"user text", "changed text", "legacy", "explicit", "override", "removed", "policy", "managed context"} {
		t.Run(variant, func(t *testing.T) {
			cfg := transportConfig{Kind: "responses", Model: "compatible/gpt-6.3-astra", JSON: map[string]any{}}
			call := requestCall(t, "chat")
			params := &callParameters{Body: map[string]any{}}
			inventory := &observation.Inventory{System: systemText, RuntimeMeter: meter}
			call.ProviderOptions = fantasy.ProviderOptions{parametersKey: params, observation.ProviderKey: inventory}
			call.Prompt = append(call.Prompt, fantasy.Message{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: meter}}})
			var instructions any
			index := "input.2"
			switch variant {
			case "user text":
				inventory.RuntimeMeter = ""
			case "changed text":
				inventory.RuntimeMeter = meter + " (old)"
			case "legacy":
				cfg.Model = "gpt-6.1-sol"
				instructions = systemText
				index = "input.1"
			case "explicit":
				cfg.JSON["prompt_cache_options"] = map[string]any{"mode": "explicit"}
				instructions = meter
			case "override":
				cfg.JSON["instructions"] = "fixed"
				instructions = "fixed"
				index = "input.1"
			case "removed":
				cfg.Remove = []string{"instructions"}
				index = "input.1"
			case "policy":
				params.Body["instructions"] = "policy"
				instructions = "policy"
				index = "input.1"
			case "managed context":
				cfg.JSON["previous_response_id"] = "prior"
			}
			body, err := requestJSON(cfg, call)
			if err != nil {
				t.Fatal(err)
			}
			checkValue(t, body, "instructions", instructions)
			if variant == "explicit" {
				checkValue(t, body, "input.1.content.0.prompt_cache_breakpoint.mode", "explicit")
				checkValue(t, body, "input.2", nil)
			} else {
				checkValue(t, body, index+".role", "user")
				checkValue(t, body, index+".content.0.text", meter)
			}
		})
	}
}
