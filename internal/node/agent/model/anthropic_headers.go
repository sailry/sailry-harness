package model

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

func anthropicBetaHeader(endpoint string, oauth, apiKey bool, raw []byte, configHeaders, callHeaders map[string]string) string {
	var betas []string
	seen := map[string]bool{}
	addList := func(value string) {
		for _, part := range strings.Split(value, ",") {
			token := strings.TrimSpace(part)
			if token == "" || seen[token] {
				continue
			}
			seen[token] = true
			betas = append(betas, token)
		}
	}
	if apiKey {
		addList("claude-code-20250219")
		var payload struct {
			Thinking struct {
				Type string `json:"type"`
			} `json:"thinking"`
			OutputConfig struct {
				Effort string `json:"effort"`
			} `json:"output_config"`
		}
		if json.Unmarshal(raw, &payload) == nil {
			if payload.Thinking.Type == "adaptive" || payload.Thinking.Type == "enabled" {
				addList("interleaved-thinking-2025-05-14")
			}
			if payload.OutputConfig.Effort != "" {
				addList("effort-2025-11-24")
			}
		}
	}
	for _, headers := range []map[string]string{configHeaders, callHeaders} {
		for key, value := range headers {
			if strings.EqualFold(key, "anthropic-beta") {
				addList(value)
			}
		}
	}
	for _, beta := range anthropicReplayBetas(raw) {
		addList(beta)
	}
	if !oauth && isOfficialAnthropicEndpoint(endpoint) {
		var payload struct {
			Thinking struct {
				Type string `json:"type"`
			} `json:"thinking"`
			Tools []json.RawMessage `json:"tools"`
			Speed string            `json:"speed"`
		}
		if json.Unmarshal(raw, &payload) == nil {
			if payload.Thinking.Type == "enabled" && len(payload.Tools) > 0 {
				addList("interleaved-thinking-2025-05-14")
			}
			if payload.Speed == "fast" {
				addList("fast-mode-2026-02-01")
			}
		}
	}
	return strings.Join(betas, ",")
}

// Both API-key and OAuth requests need the betas for the replay controls
// and compaction blocks present in the actual outgoing body.
func anthropicReplayBetas(raw []byte) []string {
	var payload struct {
		Thinking struct {
			BlockBinding *struct{} `json:"block_binding"`
		} `json:"thinking"`
		Compaction json.RawMessage `json:"compaction"`
		Messages   []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	var betas []string
	if payload.Thinking.BlockBinding != nil {
		betas = append(betas, "thinking-binding-controls-2026-08-01")
	}
	if len(payload.Compaction) > 0 && string(payload.Compaction) != "null" {
		return append(betas, anthropicCompactBeta)
	}
	for _, message := range payload.Messages {
		var blocks []struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(message.Content, &blocks) == nil && slices.ContainsFunc(blocks, func(block struct {
			Type string `json:"type"`
		}) bool {
			return block.Type == "compaction"
		}) {
			return append(betas, anthropicCompactBeta)
		}
	}
	return betas
}

func isOfficialAnthropicEndpoint(endpoint string) bool {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Hostname(), "api.anthropic.com")
}
