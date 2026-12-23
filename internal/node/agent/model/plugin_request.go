package model

import (
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"sort"

	"charm.land/fantasy"
	"github.com/MoeForge/moego/base64"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const pluginRequestKey = "sailry.plugin.request"

type pluginCallRequest struct {
	Body json.RawMessage
	// Local ACP state. The plugin receives only Body, with attributed text.
	replies          map[int]string
	runtimeMessages  map[int]bool
	checkpointPrefix int
	speaker          *canonical.Presentation
}

func (*pluginCallRequest) Options() {}

func (carrier *pluginCallRequest) markRuntime(index int) {
	if carrier.runtimeMessages == nil {
		carrier.runtimeMessages = make(map[int]bool)
	}
	carrier.runtimeMessages[index] = true
}

func (value pluginCallRequest) MarshalJSON() ([]byte, error) {
	type plain pluginCallRequest
	return json.Marshal(plain(value))
}

func (value *pluginCallRequest) UnmarshalJSON(raw []byte) error {
	type plain pluginCallRequest
	return json.Unmarshal(raw, (*plain)(value))
}

func BuildPluginCall(binding Binding, request Request) (fantasy.Call, error) {
	carrier := &pluginCallRequest{speaker: request.ReplySpeaker}
	input, err := carrier.build(binding, request)
	if err != nil {
		return fantasy.Call{}, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return fantasy.Call{}, &Failure{Kind: InvalidRequest, Message: "invalid model adapter request"}
	}
	carrier.Body = raw
	call := fantasy.Call{MaxOutputTokens: request.MaxOutputTokens, Temperature: request.Temperature, Headers: maps.Clone(request.Headers),
		ProviderOptions: fantasy.ProviderOptions{pluginRequestKey: carrier}}
	for _, tool := range request.Tools {
		call.Tools = append(call.Tools, tool)
	}
	SetToolSchemas(&call, request.ToolSchemas)
	return call, nil
}

func (model *pluginModel) request(call fantasy.Call) (protocol.PluginModelAdapterWireRequest, error) {
	carrier, ok := call.ProviderOptions[pluginRequestKey].(*pluginCallRequest)
	if !ok || carrier == nil {
		return protocol.PluginModelAdapterWireRequest{}, &Failure{Kind: InvalidRequest, Message: "captured plugin model request is unavailable"}
	}
	var request protocol.PluginModelAdapterWireRequest
	if json.Unmarshal(carrier.Body, &request) != nil {
		return request, &Failure{Kind: InvalidRequest, Message: "captured plugin model request is invalid"}
	}
	capabilities := model.capture.Declaration.Capabilities
	if err := validatePluginCapabilities(request, capabilities); err != nil {
		return request, err
	}
	if model.capture.Declaration.SchemaDialect == protocol.PluginModelAdapterDialectOpenAi {
		names := map[string]bool{}
		for _, tool := range request.Tools {
			if names[tool.Name] {
				return request, &Failure{Kind: InvalidRequest, Message: "model tool schema is invalid"}
			}
			names[tool.Name] = true
		}
	}
	return request, nil
}

func (carrier *pluginCallRequest) build(binding Binding, request Request) (protocol.PluginModelAdapterWireRequest, error) {
	input := protocol.DefaultPluginModelAdapterWireRequest()
	input.Version, input.Model, input.Stream, input.Session, input.Endpoint = "v1", binding.Config.Model, true, binding.Session.String(), binding.Provider.Endpoint
	input.Features = maps.Clone(binding.Config.Features)
	if len(request.Tools) != 0 {
		input.DeferredTools = slices.Clone(request.DeferredTools)
	}
	input.ToolChoice = protocol.PluginModelAdapterWireChoice{Kind: "auto"}
	input.Reasoning.Effort = binding.Config.Effort
	if input.Reasoning.Effort.Kind == "default" {
		if entry := metadata(binding); entry != nil {
			input.Reasoning.Effort = entry.DefaultEffort
		}
	}
	if PluginBound(binding.Provider) {
		input.Reasoning.Replay = (**binding.Provider.Binding).Adapter.Capabilities.Reasoning
	}
	input.Temperature = request.Temperature
	if request.MaxOutputTokens != nil {
		if *request.MaxOutputTokens < 0 {
			return input, &Failure{Kind: InvalidRequest, Message: "model output limit is invalid"}
		}
		value := uint64(*request.MaxOutputTokens)
		input.MaxOutputTokens = &value
	} else if limit := OutputLimit(binding, false); limit > 0 {
		value := uint64(limit)
		input.MaxOutputTokens = &value
	}
	if request.System != "" {
		value := request.System
		input.System = &value
	}
	for _, tool := range request.Tools {
		schema := slices.Clone(request.ToolSchemas[tool.Name])
		if len(schema) == 0 {
			var err error
			schema, err = json.Marshal(tool.InputSchema)
			if err != nil {
				return input, &Failure{Kind: InvalidRequest, Message: "model tool schema is invalid"}
			}
		}
		description := tool.Description
		input.Tools = append(input.Tools, protocol.PluginModelAdapterWireTool{Name: tool.Name, Description: &description, Parameters: schema})
	}
	// What discovery recorded about the model comes first; a declared policy
	// of the same name replaces it.
	if entry := metadata(binding); entry != nil && entry.Capabilities != nil {
		for key, raw := range entry.Capabilities.Options {
			input.Options[key] = slices.Clone(raw)
		}
	}
	if binding.Provider.Binding != nil && *binding.Provider.Binding != nil {
		for _, policy := range (**binding.Provider.Binding).Policies {
			if slices.Contains(policy.Models, binding.Config.Model) {
				for key, raw := range policy.Body {
					input.Options[key] = slices.Clone(raw)
				}
			}
		}
	}
	for _, key := range []string{"thinking_effort", "disable_prompt_cache", "cache_ttl", "emit_clear_thinking", "preserve_thinking_context", "preserve_unsigned_thinking", "thinking_budget", "budget_tokens", "enable_thinking", "sailry_effort"} {
		delete(input.Options, key)
	}
	if raw, exists := input.Options["top_p"]; exists {
		if json.Unmarshal(raw, &input.TopP) != nil {
			return input, &Failure{Kind: InvalidRequest, Message: "model request options are invalid"}
		}
		delete(input.Options, "top_p")
	}
	if raw, exists := input.Options["stop"]; exists {
		if json.Unmarshal(raw, &input.Stop) != nil {
			return input, &Failure{Kind: InvalidRequest, Message: "model request options are invalid"}
		}
		delete(input.Options, "stop")
	}
	records := request.visibleRecords()
	calls := map[string]string{}
	appendBackground := func(text string) {
		if text != "" {
			parts := []protocol.PluginModelAdapterWirePart{{Kind: "text", Data: &protocol.PluginModelAdapterWirePartTextPayload{Text: text}}}
			carrier.markRuntime(len(input.Messages))
			input.Messages = append(input.Messages, protocol.PluginModelAdapterWireMessage{Kind: "assistant", Data: &protocol.PluginModelAdapterWireMessageAssistantPayload{Parts: parts}})
		}
	}
	for _, record := range records {
		record = request.audienceRecord(record)
		message, background, err := record.ModelContent()
		if err != nil {
			return input, err
		}
		if message == nil {
			appendBackground(background)
			continue
		}
		role := "user"
		if message.Role == canonical.Assistant {
			role = "assistant"
		}
		label, labeled := request.SpeakerLabels[record.ID]
		var labelText *protocol.PluginModelAdapterWirePartTextPayload
		parts := []protocol.PluginModelAdapterWirePart{}
		flush := func() {
			if len(parts) != 0 {
				var data any = &protocol.PluginModelAdapterWireMessageUserPayload{Parts: parts}
				if role == "assistant" {
					data = &protocol.PluginModelAdapterWireMessageAssistantPayload{Parts: parts}
					if record.Provenance.HostInitiated {
						carrier.markRuntime(len(input.Messages))
					}
				}
				if rt := record.Metadata.Runtime; rt != nil && rt.CompactionInputAfter != "" {
					carrier.checkpointPrefix = len(input.Messages) + 1
				}
				wire := protocol.PluginModelAdapterWireMessage{Kind: role, Data: data}
				speaker := record.Metadata.Presentation
				if role == "assistant" && (labelText != nil || speaker != nil && speaker.Speaker != "") {
					var source *canonical.ModelSource
					if record.Metadata.Execution != nil {
						source = record.Metadata.Execution.Source
					}
					digest, _ := acpStoredReply(wire)
					if carrier.replies == nil {
						carrier.replies = make(map[int]string)
					}
					carrier.replies[len(input.Messages)] = acpAuthoredReply(digest, speaker, source)
				}
				if labelText != nil {
					labelText.Text = label.text(labelText.Text)
					labelText = nil
				}
				input.Messages = append(input.Messages, wire)
				parts = []protocol.PluginModelAdapterWirePart{}
			}
		}
		blocks := slices.Clone(message.Content)
		sort.SliceStable(blocks, func(before, after int) bool { return blocks[before].Index < blocks[after].Index })
		redacted := map[uint64][]string{}
		if keepReasoning(binding, record) {
			for _, block := range blocks {
				if content, ok := block.Data.(*canonical.RedactedThinking); ok {
					for index, data := range content.Data {
						before := message.PartCount
						if index < len(content.Before) && content.Before[index] != nil {
							before = *content.Before[index]
						}
						redacted[before] = append(redacted[before], data)
					}
				}
			}
		}
		appendRedacted := func(index uint64) {
			for _, replay := range redacted[index] {
				value := replay
				parts = append(parts, protocol.PluginModelAdapterWirePart{Kind: "reasoning", Data: &protocol.PluginModelAdapterWirePartReasoningPayload{Replay: &value}})
			}
			delete(redacted, index)
		}
		for _, block := range blocks {
			appendRedacted(block.Index)
			if record.Metadata.Input != nil && record.Metadata.Input.CapabilityPart != nil && *record.Metadata.Input.CapabilityPart == block.Index {
				continue
			}
			switch content := block.Data.(type) {
			case *canonical.TextContent:
				text := &protocol.PluginModelAdapterWirePartTextPayload{Text: content.Text}
				parts = append(parts, protocol.PluginModelAdapterWirePart{Kind: "text", Data: text})
				if labeled && block.Index == label.Block {
					labelText = text
				}
			case *canonical.Thinking:
				if !keepReasoning(binding, record) {
					continue
				}
				text := content.Text
				parts = append(parts, protocol.PluginModelAdapterWirePart{Kind: "reasoning", Data: &protocol.PluginModelAdapterWirePartReasoningPayload{Text: &text, Replay: content.Signature}})
			case *canonical.ToolRequest:
				if content.Error != nil {
					continue
				}
				calls[content.ID] = content.Name
				parts = append(parts, protocol.PluginModelAdapterWirePart{Kind: "tool_call", Data: &protocol.PluginModelAdapterWirePartToolCallPayload{ID: content.ID, Name: content.Name, Arguments: content.Arguments}})
			case *canonical.ToolResponse:
				flush()
				result, err := payloadText(content.Result, request.Assets)
				if err != nil {
					return input, err
				}
				raw := json.RawMessage(result)
				if !json.Valid(raw) {
					raw, _ = json.Marshal(result)
				}
				if content.Format == canonical.JSON {
					var value any
					_ = json.Unmarshal(raw, &value)
					raw, _ = json.Marshal(map[string]any{"content": []any{map[string]any{"type": "text", "text": result}}, "structuredContent": value, "isError": content.Status == canonical.ToolErrorStatus})
				}
				if content.Format != canonical.MCPError {
					// The adapter reads tool images as content of the result.
					if raw, err = toolMediaParts(binding, raw, *content, request.Assets); err != nil {
						return input, err
					}
				}
				name := content.Name
				if captured := calls[content.ID]; captured != "" {
					name = captured
				}
				input.Messages = append(input.Messages, protocol.PluginModelAdapterWireMessage{Kind: "tool", Data: &protocol.PluginModelAdapterWireMessageToolPayload{
					CallID: content.ID, Name: name, IsError: content.Status == canonical.ToolErrorStatus || content.Format == canonical.MCPError,
					Parts: []protocol.PluginModelAdapterWirePart{{Kind: "json", Data: &protocol.PluginModelAdapterWirePartJsonPayload{Value: raw}}},
				}})
			case *canonical.AssetContent:
				if block.Kind == "image" {
					var image protocol.PluginModelAdapterWireImage
					address := &url.URL{}
					if content.Asset.URI != nil {
						address, _ = url.Parse(*content.Asset.URI)
					}
					if address != nil && address.Host != "" && (address.Scheme == "https" || address.Scheme == "http") {
						image = protocol.PluginModelAdapterWireImage{Kind: "url", Data: &protocol.PluginModelAdapterWireImageUrlPayload{Url: *content.Asset.URI}}
					} else {
						data, err := assetBytes(content.Asset, request.Assets)
						if damagedImage(content.Asset.Mime, data, err) {
							parts = append(parts, omittedImagePart())
							continue
						}
						if err != nil {
							return input, err
						}
						image = protocol.PluginModelAdapterWireImage{Kind: "inline", Data: &protocol.PluginModelAdapterWireImageInlinePayload{DataBase64: base64.StdEncoding.EncodeToString(data)}}
					}
					parts = append(parts, protocol.PluginModelAdapterWirePart{Kind: "image", Data: &protocol.PluginModelAdapterWirePartImagePayload{MediaType: content.Asset.Mime, Data: image}})
				} else {
					data, err := assetBytes(content.Asset, request.Assets)
					if err != nil {
						return input, err
					}
					parts = append(parts, protocol.PluginModelAdapterWirePart{Kind: "file", Data: &protocol.PluginModelAdapterWirePartFilePayload{MediaType: content.Asset.Mime, DataBase64: base64.StdEncoding.EncodeToString(data)}})
				}
			case *canonical.FileContent:
				data, err := base64.StdEncoding.DecodeString(content.File.URI)
				mediaType := ""
				if content.File.Mime != nil {
					mediaType = *content.File.Mime
				}
				if damagedImage(mediaType, data, err) {
					parts = append(parts, omittedImagePart())
					continue
				}
				if err != nil {
					return input, &Failure{Kind: InvalidRequest, Message: "file content was not resolved"}
				}
				parts = append(parts, protocol.PluginModelAdapterWirePart{Kind: "file", Data: &protocol.PluginModelAdapterWirePartFilePayload{MediaType: mediaType, DataBase64: content.File.URI}})
			}
		}
		appendRedacted(message.PartCount)
		flush()
		appendBackground(background)
	}
	return input, nil
}

func omittedImagePart() protocol.PluginModelAdapterWirePart {
	return protocol.PluginModelAdapterWirePart{Kind: "text", Data: &protocol.PluginModelAdapterWirePartTextPayload{Text: invalidImageNote}}
}

func validatePluginCapabilities(request protocol.PluginModelAdapterWireRequest, capabilities protocol.PluginModelAdapterCapabilities) error {
	unsupported := func() error {
		return &Failure{Kind: InvalidRequest, Message: "model adapter does not support the requested capability"}
	}
	if !capabilities.Tools && len(request.Tools) > 0 || !capabilities.Reasoning && request.Reasoning.Effort.Kind != "default" && request.Reasoning.Effort.Kind != "none" {
		return unsupported()
	}
	for _, message := range request.Messages {
		var parts []protocol.PluginModelAdapterWirePart
		switch value := message.Data.(type) {
		case *protocol.PluginModelAdapterWireMessageUserPayload:
			parts = value.Parts
		case *protocol.PluginModelAdapterWireMessageAssistantPayload:
			parts = value.Parts
		case *protocol.PluginModelAdapterWireMessageToolPayload:
			if !capabilities.Tools {
				return unsupported()
			}
			parts = value.Parts
		}
		for _, part := range parts {
			if part.Kind == "reasoning" && !capabilities.Reasoning || part.Kind == "image" && !capabilities.Vision || part.Kind == "file" && !capabilities.Files || part.Kind == "tool_call" && !capabilities.Tools {
				return unsupported()
			}
		}
	}
	return nil
}
