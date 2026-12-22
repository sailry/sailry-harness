package model

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/anthropic"
	"charm.land/fantasy/providers/google"
	"charm.land/fantasy/providers/openai"

	"github.com/MoeForge/moego/base64"
	"github.com/sailry/sailry-harness/internal/node/imagecheck"
)

// Only inspect inline input parts of the decoded request copy. Provider
// checkpoints, signatures, external URLs and stored items remain opaque.
func checkReplayImages(items []any) {
	for _, item := range items {
		value, _ := item.(map[string]any)
		var parts []any
		switch value["type"] {
		case "message", nil:
			parts, _ = value["content"].([]any)
		case "function_call_output":
			parts, _ = value["output"].([]any)
		}
		for i, part := range parts {
			input, _ := part.(map[string]any)
			url, _ := input["image_url"].(string)
			if input["type"] != "input_image" || !strings.HasPrefix(url, "data:image/") {
				continue
			}
			mime, encoded, ok := strings.Cut(url[len("data:"):], ";base64,")
			if !ok {
				continue
			}
			if data, err := base64.StdEncoding.DecodeString(encoded); err != nil || imagecheck.Invalid(mime, data) {
				parts[i] = map[string]any{"type": "input_text", "text": invalidImageNote}
			}
		}
	}
}

func requestJSON(config transportConfig, call fantasy.Call) (map[string]any, error) {
	return requestLayout(config, call, false)
}

func streamRequest(config transportConfig, call fantasy.Call) (map[string]any, error) {
	// Native compaction and persistent replay inspect the complete JSON body.
	inline := config.Kind == "responses" && nativeRequest(call) == nil && persistentOptions(call) == nil
	return requestLayout(config, call, inline)
}

func requestLayout(config transportConfig, call fantasy.Call, inline bool) (map[string]any, error) {
	body := map[string]any{"model": config.Model, "stream": true}
	var generatedResponsesInput []any
	var persistentInput []any
	switch config.Kind {
	case "anthropic":
		messages, system := []any{}, []any{}
		lastWasTool := false
		for _, message := range call.Prompt {
			blocks := []any{}
			for index, part := range message.Content {
				if items, ok := nativeItems(part); ok {
					// A signed compaction block is sent exactly as it was returned.
					blocks = append(blocks, items...)
					continue
				}
				var block map[string]any
				switch part.GetType() {
				case fantasy.ContentTypeText:
					value, _ := fantasy.AsMessagePart[fantasy.TextPart](part)
					block = map[string]any{"type": "text", "text": value.Text}
				case fantasy.ContentTypeFile:
					if message.Role == fantasy.MessageRoleTool {
						continue
					}
					value, _ := fantasy.AsMessagePart[fantasy.FilePart](part)
					block = anthropicFile(value)
				case fantasy.ContentTypeReasoning:
					value, _ := fantasy.AsMessagePart[fantasy.ReasoningPart](part)
					if metadata, ok := part.Options()[anthropic.Name].(*anthropic.ReasoningOptionMetadata); ok {
						if metadata.Signature != "" {
							block = map[string]any{"type": "thinking", "thinking": value.Text, "signature": metadata.Signature}
						} else if metadata.RedactedData != "" {
							block = map[string]any{"type": "redacted_thinking", "data": metadata.RedactedData}
						}
					}
				case fantasy.ContentTypeToolCall:
					value, _ := fantasy.AsMessagePart[fantasy.ToolCallPart](part)
					var input any
					if err := json.Unmarshal([]byte(value.Input), &input); err != nil {
						return nil, err
					}
					block = map[string]any{"type": "tool_use", "id": value.ToolCallID, "name": value.ToolName, "input": json.RawMessage(value.Input)}
				case fantasy.ContentTypeToolResult:
					value, _ := fantasy.AsMessagePart[fantasy.ToolResultPart](part)
					var content any = toolText(value.Output)
					if files := toolFiles(message); len(files) > 0 {
						// Messages takes images and documents inside the result.
						blocks := []any{}
						if content != "" {
							blocks = append(blocks, map[string]any{"type": "text", "text": content})
						}
						for _, file := range files {
							blocks = append(blocks, anthropicFile(file))
						}
						content = blocks
					}
					block = map[string]any{"type": "tool_result", "tool_use_id": value.ToolCallID, "content": content}
				}
				if block != nil {
					cache := anthropic.GetCacheControl(part.Options())
					if cache == nil && (index == len(message.Content)-1 || message.Role == fantasy.MessageRoleTool && block["type"] == "tool_result") {
						cache = anthropic.GetCacheControl(message.ProviderOptions)
					}
					if cache != nil {
						block["cache_control"] = map[string]any{"type": cache.Type}
					}
					blocks = append(blocks, block)
				}
			}
			if message.Role == fantasy.MessageRoleSystem {
				system = append(system, blocks...)
			} else if message.Role == fantasy.MessageRoleTool {
				if lastWasTool && len(messages) > 0 {
					prior := messages[len(messages)-1].(map[string]any)
					existing, _ := prior["content"].([]any)
					prior["content"] = append(existing, blocks...)
				} else {
					messages = append(messages, map[string]any{"role": "user", "content": blocks})
					lastWasTool = true
				}
			} else {
				lastWasTool = false
				messages = append(messages, map[string]any{"role": string(message.Role), "content": blocks})
			}
		}
		body["messages"], body["system"] = messages, system
		if call.MaxOutputTokens != nil {
			body["max_tokens"] = *call.MaxOutputTokens
		}
		tools := []any{}
		for index, tool := range call.Tools {
			if value, ok := tool.(fantasy.FunctionTool); ok {
				declaration := map[string]any{"name": value.Name, "description": value.Description, "input_schema": value.InputSchema}
				if index == len(call.Tools)-1 {
					declaration["cache_control"] = map[string]any{"type": "ephemeral"}
				}
				tools = append(tools, declaration)
			}
		}
		if len(tools) > 0 {
			body["tools"] = tools
		}
		if options, ok := call.ProviderOptions[anthropic.Name].(*anthropic.ProviderOptions); ok {
			if options.Thinking != nil {
				body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": options.Thinking.BudgetTokens}
			}
			if options.Effort != nil {
				body["output_config"] = map[string]any{"effort": string(*options.Effort)}
			}
			for key, value := range options.ExtraBody {
				body[key] = value
			}
		}
		if nativeRequest(call) != nil {
			// Sailry decides when; the provider's own summary prompt writes it.
			body["compaction"] = map[string]any{"type": "summarize"}
		}
	case "responses":
		input := []any{}
		persistent := persistentOptions(call)
		if persistent != nil {
			persistentInput = make([]any, 0, len(call.Prompt))
		}
		for index, message := range call.Prompt {
			start := len(input)
			for _, part := range message.Content {
				if items, ok := nativeItems(part); ok {
					checkReplayImages(items)
					input = append(input, items...)
					continue
				}
				switch part.GetType() {
				case fantasy.ContentTypeText:
					value, _ := fantasy.AsMessagePart[fantasy.TextPart](part)
					if message.Role == fantasy.MessageRoleSystem {
						body["instructions"] = value.Text
						continue
					}
					kind := "input_text"
					if message.Role == fantasy.MessageRoleAssistant {
						kind = "output_text"
					}
					input = append(input, map[string]any{"type": "message", "role": string(message.Role), "content": []any{map[string]any{"type": kind, "text": value.Text}}})
				case fantasy.ContentTypeFile:
					if message.Role == fantasy.MessageRoleTool {
						continue
					}
					value, _ := fantasy.AsMessagePart[fantasy.FilePart](part)
					var content map[string]any
					if strings.HasPrefix(value.MediaType, "image/") {
						content = map[string]any{"type": "input_image", "detail": "auto", "image_url": responseImage(value, inline)}
					} else {
						content = openAIFileData(value)
						content["type"] = "input_file"
					}
					input = append(input, map[string]any{"type": "message", "role": string(message.Role), "content": []any{content}})
				case fantasy.ContentTypeReasoning:
					if metadata, ok := part.Options()[openai.Name].(*openai.ResponsesReasoningMetadata); ok && metadata.EncryptedContent != nil {
						summary := []any{}
						for _, text := range metadata.Summary {
							summary = append(summary, map[string]any{"type": "summary_text", "text": text})
						}
						input = append(input, map[string]any{"type": "reasoning", "id": metadata.ItemID, "encrypted_content": *metadata.EncryptedContent, "summary": summary})
					}
				case fantasy.ContentTypeToolCall:
					value, _ := fantasy.AsMessagePart[fantasy.ToolCallPart](part)
					input = append(input, map[string]any{"type": "function_call", "call_id": value.ToolCallID, "name": value.ToolName, "arguments": value.Input})
				case fantasy.ContentTypeToolResult:
					value, _ := fantasy.AsMessagePart[fantasy.ToolResultPart](part)
					var output any = toolText(value.Output)
					if files := toolFiles(message); len(files) > 0 {
						// Responses takes images in a function output's content list.
						parts := []any{}
						if output != "" {
							parts = append(parts, map[string]any{"type": "input_text", "text": output})
						}
						for _, file := range files {
							parts = append(parts, map[string]any{"type": "input_image", "detail": "auto", "image_url": responseImage(file, inline)})
						}
						output = parts
					}
					input = append(input, map[string]any{"type": "function_call_output", "call_id": value.ToolCallID, "output": output})
				}
			}
			if persistentInput != nil {
				persistentInput = persistent.appendMessage(persistentInput, index, input[start:])
			}
		}
		body["store"] = false
		if call.MaxOutputTokens != nil {
			body["max_output_tokens"] = *call.MaxOutputTokens
		}
		options, _ := call.ProviderOptions[openai.Name].(*openai.ResponsesProviderOptions)
		if options != nil {
			if options.Instructions != nil {
				body["instructions"] = *options.Instructions
			}
			if options.PromptCacheKey != nil {
				body["prompt_cache_key"] = *options.PromptCacheKey
			}
			if options.ServiceTier != nil {
				body["service_tier"] = string(*options.ServiceTier)
			}
			if options.ReasoningEffort != nil {
				body["reasoning"] = map[string]any{"effort": string(*options.ReasoningEffort)}
			}
			if options.Include != nil {
				body["include"] = options.Include
			}
			if options.ParallelToolCalls != nil {
				body["parallel_tool_calls"] = *options.ParallelToolCalls
			}
		}
		// On these models top-level instructions follow the cacheable window.
		// Only move generated guidance, never request-level overrides.
		if responsesDeveloperPrefix(config.Model) {
			_, configured := config.JSON["instructions"]
			configured = configured || slices.Contains(config.Remove, "instructions")
			params, _ := call.ProviderOptions[parametersKey].(*callParameters)
			var patched bool
			if params != nil {
				_, patched = params.Body["instructions"]
				patched = patched || slices.Contains(params.Remove, "instructions")
			}
			if text := wireString(body["instructions"]); text != "" && !configured && !patched && (options == nil || options.Instructions == nil) {
				developer := map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": text}}}
				input = slices.Insert(input, 0, any(developer))
				// Persistent replay replaces input after validating the previous
				// prefix. Include the same guidance in both projections, without
				// reviving a replay rejected by appendMessage.
				if persistentInput != nil {
					persistentInput = slices.Insert(persistentInput, 0, any(developer))
				}
				delete(body, "instructions")
				// The implicit cache endpoint must be a durable message or
				// tool result, not the next step's changing resource counters.
				if meter := trailingRuntimeMeter(call); meter != "" && len(input) > 2 && persistent == nil && !hasResponsesInputOverride(config, params) {
					body["instructions"] = meter
					input = input[:len(input)-1]
				}
			}
		}
		body["input"] = input
		generatedResponsesInput = input
		body["tools"] = genericTools(call, true)
	case "google":
		delete(body, "model")
		delete(body, "stream")
		contents := []any{}
		for _, message := range call.Prompt {
			parts := []any{}
			var pending *google.ReasoningMetadata
			for _, part := range message.Content {
				var block map[string]any
				switch part.GetType() {
				case fantasy.ContentTypeText:
					value, _ := fantasy.AsMessagePart[fantasy.TextPart](part)
					block = map[string]any{"text": value.Text}
					if pending != nil && pending.ToolID == "" {
						block["thoughtSignature"] = base64.StdEncoding.EncodeToString([]byte(pending.Signature))
						pending = nil
					}
				case fantasy.ContentTypeFile:
					if message.Role == fantasy.MessageRoleTool {
						continue
					}
					value, _ := fantasy.AsMessagePart[fantasy.FilePart](part)
					block = googleFile(value)
				case fantasy.ContentTypeReasoning:
					value, _ := fantasy.AsMessagePart[fantasy.ReasoningPart](part)
					pending, _ = part.Options()[google.Name].(*google.ReasoningMetadata)
					if value.Text != "" {
						block = map[string]any{"text": value.Text, "thought": true}
						if pending != nil && pending.ToolID == "" {
							block["thoughtSignature"] = base64.StdEncoding.EncodeToString([]byte(pending.Signature))
							pending = nil
						}
					}
				case fantasy.ContentTypeToolCall:
					value, _ := fantasy.AsMessagePart[fantasy.ToolCallPart](part)
					var args any
					if err := json.Unmarshal([]byte(value.Input), &args); err != nil {
						return nil, err
					}
					block = map[string]any{"functionCall": map[string]any{"id": value.ToolCallID, "name": value.ToolName, "args": json.RawMessage(value.Input)}}
					if metadata, ok := part.Options()[google.Name].(*google.ReasoningMetadata); ok && (metadata.ToolID == "" || metadata.ToolID == value.ToolCallID) {
						block["thoughtSignature"] = base64.StdEncoding.EncodeToString([]byte(metadata.Signature))
					}
					if pending != nil && (pending.ToolID == "" || pending.ToolID == value.ToolCallID) {
						block["thoughtSignature"] = base64.StdEncoding.EncodeToString([]byte(pending.Signature))
						pending = nil
					}
				case fantasy.ContentTypeToolResult:
					value, _ := fantasy.AsMessagePart[fantasy.ToolResultPart](part)
					response := map[string]any{"id": value.ToolCallID, "name": toolName(call.Prompt, value.ToolCallID), "response": map[string]any{"content": map[string]any{"text": toolText(value.Output)}}}
					if files := toolFiles(message); len(files) > 0 {
						// Gemini 3 takes media inside the function response;
						// earlier models read it as parts beside the response.
						inline := []any{}
						for _, file := range files {
							inline = append(inline, googleFile(file))
						}
						if strings.HasPrefix(strings.ToLower(config.Model[strings.LastIndexByte(config.Model, '/')+1:]), "gemini-3") {
							response["parts"] = inline
						} else {
							parts = append(parts, inline...)
						}
					}
					block = map[string]any{"functionResponse": response}
				}
				if block != nil {
					parts = append(parts, block)
				}
			}
			if message.Role == fantasy.MessageRoleSystem {
				body["systemInstruction"] = map[string]any{"parts": parts}
			} else {
				role := "user"
				if message.Role == fantasy.MessageRoleAssistant {
					role = "model"
				}
				contents = append(contents, map[string]any{"role": role, "parts": parts})
			}
		}
		body["contents"] = contents
		generation := map[string]any{}
		if call.MaxOutputTokens != nil {
			generation["maxOutputTokens"] = *call.MaxOutputTokens
		}
		if call.Temperature != nil {
			generation["temperature"] = *call.Temperature
		}
		if options, ok := call.ProviderOptions[google.Name].(*google.ProviderOptions); ok {
			if options.CachedContent != "" {
				body["cachedContent"] = options.CachedContent
			}
			if options.ThinkingConfig != nil {
				thinking := map[string]any{}
				if options.ThinkingConfig.ThinkingBudget != nil {
					thinking["thinkingBudget"] = *options.ThinkingConfig.ThinkingBudget
				}
				if options.ThinkingConfig.ThinkingLevel != nil {
					thinking["thinkingLevel"] = strings.ToLower(*options.ThinkingConfig.ThinkingLevel)
				}
				if options.ThinkingConfig.IncludeThoughts != nil {
					thinking["includeThoughts"] = *options.ThinkingConfig.IncludeThoughts
				}
				generation["thinkingConfig"] = thinking
			}
		}
		body["generationConfig"] = generation
		declarations := []any{}
		for _, tool := range call.Tools {
			if value, ok := tool.(fantasy.FunctionTool); ok {
				declarations = append(declarations, map[string]any{"name": value.Name, "description": value.Description, "parametersJsonSchema": value.InputSchema})
			}
		}
		if len(declarations) > 0 {
			body["tools"] = []any{map[string]any{"functionDeclarations": declarations}}
		}
	default:
		messages := []any{}
		// Chat has no image tool results: the images follow the tool
		// messages of their assistant turn in one user message.
		var images []any
		attach := func() {
			if len(images) > 0 {
				messages = append(messages, map[string]any{"role": "user", "content": images})
				images = nil
			}
		}
		for _, message := range call.Prompt {
			if message.Role != fantasy.MessageRoleTool {
				attach()
			}
			wire := map[string]any{"role": string(message.Role)}
			content := []any{}
			tools := []any{}
			for _, part := range message.Content {
				switch part.GetType() {
				case fantasy.ContentTypeText:
					value, _ := fantasy.AsMessagePart[fantasy.TextPart](part)
					content = append(content, map[string]any{"type": "text", "text": value.Text})
				case fantasy.ContentTypeReasoning:
					value, _ := fantasy.AsMessagePart[fantasy.ReasoningPart](part)
					wire["reasoning_content"] = value.Text
				case fantasy.ContentTypeFile:
					if message.Role == fantasy.MessageRoleTool {
						continue
					}
					value, _ := fantasy.AsMessagePart[fantasy.FilePart](part)
					if file := chatFile(value); file != nil {
						content = append(content, file)
					}
				case fantasy.ContentTypeToolCall:
					value, _ := fantasy.AsMessagePart[fantasy.ToolCallPart](part)
					tools = append(tools, map[string]any{"type": "function", "id": value.ToolCallID, "function": map[string]any{"name": value.ToolName, "arguments": value.Input}})
				case fantasy.ContentTypeToolResult:
					value, _ := fantasy.AsMessagePart[fantasy.ToolResultPart](part)
					texts := []string{}
					if text := toolText(value.Output); text != "" {
						texts = append(texts, text)
					}
					for _, file := range toolFiles(message) {
						texts = append(texts, toolImageNext)
						images = append(images, chatImage(file))
					}
					messages = append(messages, map[string]any{"role": "tool", "tool_call_id": value.ToolCallID, "content": strings.Join(texts, " ")})
				}
			}
			if len(content) == 1 && wireObject(content[0])["type"] == "text" {
				wire["content"] = wireObject(content[0])["text"]
			} else if len(content) > 0 {
				wire["content"] = content
			}
			if len(tools) > 0 {
				wire["tool_calls"] = tools
			}
			if message.Role != fantasy.MessageRoleTool {
				messages = append(messages, wire)
			}
		}
		attach()
		body["messages"] = messages
		if call.MaxOutputTokens != nil {
			body["max_tokens"] = *call.MaxOutputTokens
		}
		body["tools"] = genericTools(call, false)
		if options, ok := call.ProviderOptions[openai.Name].(*openai.ProviderOptions); ok && options != nil && options.ParallelToolCalls != nil {
			body["parallel_tool_calls"] = *options.ParallelToolCalls
		}
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	if config.Kind != "google" && call.Temperature != nil {
		body["temperature"] = *call.Temperature
	}
	for key, value := range config.JSON {
		body[key] = value
	}
	if params, ok := call.ProviderOptions[parametersKey].(*callParameters); ok {
		if params.Developer {
			for _, message := range wireArray(body["messages"]) {
				if object := wireObject(message); object["role"] == "system" {
					object["role"] = "developer"
				}
			}
		}
		for key, value := range params.Body {
			if key == "generationConfig" {
				generation := wireObject(body[key])
				if generation == nil {
					generation = map[string]any{}
				}
				for field, setting := range wireObject(value) {
					generation[field] = setting
				}
				body[key] = generation
			} else if key == "parallel_tool_calls" {
				if _, exists := body[key]; !exists {
					body[key] = value
				}
			} else {
				body[key] = value
			}
		}
		for _, key := range params.Remove {
			delete(body, key)
		}
	}
	for _, key := range config.Remove {
		delete(body, key)
	}
	if len(generatedResponsesInput) > 0 && body["prompt"] == nil && responsesExplicitCache(body["prompt_cache_options"]) {
		// Both projections share generated input blocks. Mark them before
		// checking the replay digest, never modify provider output items.
		markResponsesCacheBreakpoints(generatedResponsesInput)
	}
	if persistentInput != nil {
		persistentOptions(call).apply(body, persistentInput)
	}
	if config.Kind == "anthropic" && body["compaction"] != nil {
		// A summarization request rejects context editing, stop sequences,
		// structured output and a forced tool; the summarizer calls no tool.
		delete(body, "context_management")
		delete(body, "stop_sequences")
		if output := wireObject(body["output_config"]); output != nil {
			delete(output, "format")
		}
		if choice := wireString(wireObject(body["tool_choice"])["type"]); choice == "any" || choice == "tool" {
			delete(body, "tool_choice")
		}
	}
	if config.Kind == "anthropic" && len(wireArray(body["tools"])) > 0 && body["tool_choice"] == nil {
		body["tool_choice"] = map[string]any{"type": "auto"}
	}
	if err := prepareAnthropicAPIKeyBody(config, body); err != nil {
		return nil, err
	}
	return body, nil
}

func genericTools(call fantasy.Call, responses bool) []any {
	tools := []any{}
	for _, tool := range call.Tools {
		value, ok := tool.(fantasy.FunctionTool)
		if !ok {
			continue
		}
		schemaJSON, _ := json.Marshal(value.InputSchema)
		schema := map[string]any{}
		json.Unmarshal(schemaJSON, &schema)
		function := map[string]any{"name": value.Name, "description": value.Description, "parameters": schema, "strict": false}
		if responses {
			function["type"] = "function"
			tools = append(tools, function)
		} else {
			// The wire encoder adapts the chat schema from its declaration bytes.
			tools = append(tools, map[string]any{"type": "function", "function": function})
		}
	}
	return tools
}

func anthropicFile(file fantasy.FilePart) map[string]any {
	kind := "image"
	if !strings.HasPrefix(file.MediaType, "image/") {
		kind = "document"
	}
	return map[string]any{"type": kind, "source": map[string]any{"type": "base64", "media_type": file.MediaType, "data": base64.StdEncoding.EncodeToString(file.Data)}}
}

func googleFile(file fantasy.FilePart) map[string]any {
	return map[string]any{"inlineData": map[string]any{"mimeType": file.MediaType, "data": base64.StdEncoding.EncodeToString(file.Data)}}
}

func openAIFileData(file fantasy.FilePart) map[string]any {
	name := file.Filename
	if name == "" && file.MediaType == "application/pdf" {
		name = "attachment.pdf"
	}
	return map[string]any{"filename": name, "file_data": dataURL(file)}
}

func chatFile(file fantasy.FilePart) map[string]any {
	switch {
	case strings.HasPrefix(file.MediaType, "image/"):
		return chatImage(file)
	case file.MediaType == "application/pdf":
		return map[string]any{"type": "file", "file": openAIFileData(file)}
	}
	if format := chatAudioFormat(file.MediaType); format != "" {
		return map[string]any{"type": "input_audio", "input_audio": map[string]any{"format": format, "data": base64.StdEncoding.EncodeToString(file.Data)}}
	}
	return nil
}

func chatImage(file fantasy.FilePart) map[string]any {
	return map[string]any{"type": "image_url", "image_url": map[string]any{"url": dataURL(file)}}
}

func toolName(messages fantasy.Prompt, id string) string {
	for index := len(messages) - 1; index >= 0; index-- {
		for _, part := range messages[index].Content {
			if value, ok := fantasy.AsMessagePart[fantasy.ToolCallPart](part); ok && value.ToolCallID == id {
				return value.ToolName
			}
		}
	}
	return fmt.Sprintf("%s", id)
}
