package model

import (
	"encoding/json"
	"fmt"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/anthropic"
	"charm.land/fantasy/providers/google"
	"charm.land/fantasy/providers/openai"
	"github.com/MoeForge/moego/base64"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func applyProviderMetadata(block *canonical.Block, part fantasy.StreamPart) error {
	for key, raw := range part.ProviderMetadata {
		switch key {
		case anthropic.Name:
			value, ok := raw.(*anthropic.ReasoningOptionMetadata)
			if !ok || value == nil {
				continue
			}
			if value.RedactedData != "" {
				block.Kind = "redacted_thinking"
				block.Data = &canonical.RedactedThinking{Data: []string{value.RedactedData}, Before: []*uint64{nil}}
				continue
			}
			if value.Signature != "" {
				thinking := canonical.Thinking{}
				if block.Kind == "thinking" && block.Data != nil {
					if err := decodeBlock(block.Data, &thinking); err != nil {
						return err
					}
				}
				signature := value.Signature
				thinking.Signature = &signature
				block.Kind = "thinking"
				block.Data = &thinking
			}
		case openai.Name:
			value, ok := raw.(*openai.ResponsesReasoningMetadata)
			if !ok || value == nil {
				continue
			}
			thinking := canonical.Thinking{}
			if block.Kind == "thinking" && block.Data != nil {
				if err := decodeBlock(block.Data, &thinking); err != nil {
					return err
				}
			}
			if value.EncryptedContent != nil {
				signature := *value.EncryptedContent
				thinking.Signature = &signature
			}
			if thinking.Text == "" {
				for i, text := range value.Summary {
					if i > 0 {
						thinking.Text += "\n"
					}
					thinking.Text += text
				}
			}
			block.Kind = "thinking"
			block.Data = &thinking
		case google.Name:
			value, ok := raw.(*google.ReasoningMetadata)
			if !ok || value == nil || value.Signature == "" {
				continue
			}
			signature := base64.StdEncoding.EncodeToString([]byte(value.Signature))
			if block.Kind == "tool_request" {
				var call canonical.ToolRequest
				if err := decodeBlock(block.Data, &call); err != nil {
					return err
				}
				if value.ToolID != "" && value.ToolID != call.ID {
					return fmt.Errorf("tool thought signature identity does not match")
				}
				fields := map[string]json.RawMessage{}
				if call.Provider != nil {
					for key, value := range *call.Provider {
						fields[key] = value
					}
				}
				fields["thoughtSignature"], _ = json.Marshal(signature)
				call.Provider = &fields
				block.Data = &call
			} else {
				thinking := canonical.Thinking{}
				if block.Kind == "thinking" && block.Data != nil {
					if err := decodeBlock(block.Data, &thinking); err != nil {
						return err
					}
				}
				thinking.Signature = &signature
				block.Kind = "thinking"
				block.Data = &thinking
			}
		}
	}
	return nil
}

func providerOutput(part fantasy.StreamPart) bool {
	for _, value := range part.ProviderMetadata {
		switch metadata := value.(type) {
		case *anthropic.ReasoningOptionMetadata:
			if metadata.Signature != "" || metadata.RedactedData != "" {
				return true
			}
		case *google.ReasoningMetadata:
			if metadata.Signature != "" {
				return true
			}
		case *openai.ResponsesReasoningMetadata:
			if metadata.EncryptedContent != nil || len(metadata.Summary) > 0 {
				return true
			}
		}
	}
	return false
}

func cacheOptions(binding Binding) fantasy.ProviderOptions {
	// Foundry can resolve an aliased deployment to native Claude Messages
	// after capture. Only the Messages serializer reads these options.
	switch binding.Provider.Api {
	case protocol.ConversationModelApiAnthropic, protocol.ConversationModelApiAzureAi, protocol.ConversationModelApiBedrock:
		return fantasy.ProviderOptions{anthropic.Name: &anthropic.ProviderCacheControlOptions{CacheControl: anthropic.CacheControl{Type: "ephemeral"}}}
	}
	return nil
}
func setReasoningSignature(part *fantasy.ReasoningPart, binding Binding, value canonical.Thinking) error {
	if value.Signature != nil {
		switch binding.Provider.Api.Family() {
		case "anthropic":
			part.ProviderOptions[anthropic.Name] = &anthropic.ReasoningOptionMetadata{Signature: *value.Signature}
		case "responses":
			metadata := &openai.ResponsesReasoningMetadata{EncryptedContent: value.Signature}
			if value.Text != "" {
				metadata.Summary = []string{value.Text}
			}
			part.ProviderOptions[openai.Name] = metadata
		case "gemini":
			decoded, err := base64.StdEncoding.DecodeString(*value.Signature)
			if err != nil {
				return &Failure{Kind: InvalidRequest, Message: "stored thought signature is invalid"}
			}
			part.ProviderOptions[google.Name] = &google.ReasoningMetadata{Signature: string(decoded)}
		}
	}
	return nil
}

func redactedOptions(data string) fantasy.ProviderOptions {
	return fantasy.ProviderOptions{anthropic.Name: &anthropic.ReasoningOptionMetadata{RedactedData: data}}
}

func setToolSignature(options fantasy.ProviderOptions, signature, id string) {
	options[google.Name] = &google.ReasoningMetadata{Signature: signature, ToolID: id}
}
