package providers

import (
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// PersistentMode identifies the driver for an explicitly requested long task.
// A zero value on Request keeps ordinary inference unchanged.
type PersistentMode string

const (
	PersistentManaged   PersistentMode = "managed"
	PersistentCodex     PersistentMode = "codex"
	PersistentResponses PersistentMode = "responses"
)

// PersistentModeFor uses the captured account and transport. Compatible
// gateways are not assumed to implement either OpenAI protocol extension.
func PersistentModeFor(provider protocol.ConversationProvider, listed *protocol.ConversationModel) PersistentMode {
	if provider.Api != protocol.ConversationModelApiResponses || listed == nil || !listed.Tools ||
		listed.CustomCapabilities && !listed.Reasoning || provider.Binding != nil && *provider.Binding != nil && (**provider.Binding).Adapter != nil {
		return PersistentManaged
	}
	if provider.Binding != nil && *provider.Binding != nil {
		for _, policy := range (**provider.Binding).Policies {
			if !slices.Contains(policy.Models, listed.ID) {
				continue
			}
			for key := range policy.Body {
				switch key {
				case "reasoning", "reasoning_effort", "truncation", "conversation", "previous_response_id", "include", "store", "prompt", "context_management", "background", "tools", "input", "prompt_cache_options":
					return PersistentManaged
				}
			}
		}
	}
	endpoint := strings.TrimRight(provider.Endpoint, "/")
	switch provider.Authentication {
	case protocol.AuthenticationChatGptOAuth:
		if endpoint == "https://chatgpt.com/backend-api/codex" && listed.Capabilities != nil && listed.Capabilities.Persistent != nil {
			return PersistentCodex
		}
	case protocol.AuthenticationApiKey:
		if endpoint == "https://api.openai.com/v1" && listed.ID == "gpt-6.3-astra" {
			return PersistentResponses
		}
	}
	return PersistentManaged
}
