// Request layouts derive from rig-core 0.46.0 and the reviewed Sailry wire
// adapter. MIT and Apache-2.0; see LICENSE.rig.
package model

// Concrete request layouts follow the pinned Rig wire encoders. Raw declarations
// keep their own JSON order; SDKs continue to own HTTP and stream decoding.
import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"
	"sort"
	"unicode/utf8"

	"charm.land/fantasy"
)

type sourceCache struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitempty"`
}
type sourceAsset struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}
type sourceAnthropicBlock struct {
	Type      string          `json:"type"`
	Text      *string         `json:"text,omitempty"`
	Thinking  *string         `json:"thinking,omitempty"`
	Signature *string         `json:"signature,omitempty"`
	Data      *string         `json:"data,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   any             `json:"content,omitempty"`
	// A compaction block returns its encrypted state and tool changes, which
	// the API requires back unchanged.
	EncryptedContent *string      `json:"encrypted_content,omitempty"`
	ToolChanges      any          `json:"tool_changes,omitempty"`
	Source           *sourceAsset `json:"source,omitempty"`
	IsError          *bool        `json:"is_error,omitempty"`
	CacheControl     *sourceCache `json:"cache_control,omitempty"`
}
type sourceAnthropicMessage struct {
	Role    string                 `json:"role"`
	Content []sourceAnthropicBlock `json:"content"`
}
type sourceAnthropicTool struct {
	Name                string          `json:"name"`
	Description         *string         `json:"description,omitempty"`
	InputSchema         json.RawMessage `json:"input_schema"`
	EagerInputStreaming *bool           `json:"eager_input_streaming,omitempty"`
	DeferLoading        *bool           `json:"defer_loading,omitempty"`
	CacheControl        *sourceCache    `json:"cache_control,omitempty"`
}
type sourceChatFunction struct {
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
	Strict      bool            `json:"strict"`
}
type sourceChatTool struct {
	Type     string             `json:"type"`
	Function sourceChatFunction `json:"function"`
}
type sourceChatMessage struct {
	Role             string  `json:"role"`
	ToolCallID       string  `json:"tool_call_id,omitempty"`
	Content          any     `json:"content,omitempty"`
	ToolCalls        any     `json:"tool_calls,omitempty"`
	ReasoningContent *string `json:"reasoning_content,omitempty"`
}
type sourceResponsesTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Parameters  json.RawMessage `json:"parameters"`
	Strict      bool            `json:"strict"`
	Description *string         `json:"description,omitempty"`
}
type sourceResponsePart struct {
	Type                  string          `json:"type"`
	Text                  *string         `json:"text,omitempty"`
	Detail                string          `json:"detail,omitempty"`
	ImageURL              sourceImageURL  `json:"image_url,omitzero"`
	Filename              string          `json:"filename,omitempty"`
	FileData              string          `json:"file_data,omitempty"`
	Annotations           json.RawMessage `json:"annotations,omitempty"`
	PromptCacheBreakpoint json.RawMessage `json:"prompt_cache_breakpoint,omitempty"`
}

// sourceResponseContent is a message's content: the part list Sailry writes,
// or the plain string a replayed native window can carry.
type sourceResponseContent struct {
	Text  *string
	Parts []sourceResponsePart
}

func (content sourceResponseContent) IsZero() bool {
	return content.Text == nil && len(content.Parts) == 0
}

// Encode into the parent stream so content uses the same escaping policy
// without an intermediate JSON buffer and a second validation pass.
func (content sourceResponseContent) MarshalJSONTo(enc *jsontext.Encoder) error {
	if content.Text != nil {
		return enc.WriteToken(jsontext.String(*content.Text))
	}
	return jsonv2.MarshalEncode(enc, content.Parts)
}

func (content *sourceResponseContent) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		content.Text = new(string)
		return json.Unmarshal(data, content.Text)
	}
	return json.Unmarshal(data, &content.Parts)
}

type sourceResponseItem struct {
	Type             string                `json:"type"`
	ID               string                `json:"id,omitempty"`
	Role             string                `json:"role,omitempty"`
	Status           string                `json:"status,omitempty"`
	Phase            string                `json:"phase,omitempty"`
	Content          sourceResponseContent `json:"content,omitzero"`
	CallID           string                `json:"call_id,omitempty"`
	Name             string                `json:"name,omitempty"`
	Arguments        string                `json:"arguments,omitempty"`
	Output           any                   `json:"output,omitempty"`
	EncryptedContent *string               `json:"encrypted_content,omitempty"`
	Summary          json.RawMessage       `json:"summary,omitempty"`
}
type sourceInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}
type sourceGoogleCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}
type sourceGoogleResponse struct {
	Name     string `json:"name"`
	ID       string `json:"id,omitempty"`
	Response any    `json:"response"`
	Parts    any    `json:"parts,omitempty"`
}
type sourceGooglePart struct {
	Text             *string               `json:"text,omitempty"`
	Thought          *bool                 `json:"thought,omitempty"`
	ThoughtSignature string                `json:"thoughtSignature,omitempty"`
	InlineData       *sourceInlineData     `json:"inlineData,omitempty"`
	FunctionCall     *sourceGoogleCall     `json:"functionCall,omitempty"`
	FunctionResponse *sourceGoogleResponse `json:"functionResponse,omitempty"`
}
type sourceGoogleContent struct {
	Parts []sourceGooglePart `json:"parts"`
	Role  string             `json:"role"`
}
type sourceGoogleSystem struct {
	Parts []sourceGooglePart `json:"parts"`
}
type sourceGoogleDeclaration struct {
	Name                 string          `json:"name"`
	Description          *string         `json:"description,omitempty"`
	ParametersJSONSchema json.RawMessage `json:"parametersJsonSchema"`
}
type sourceGoogleTools struct {
	FunctionDeclarations []sourceGoogleDeclaration `json:"functionDeclarations"`
}

func decodeSource(value any, target any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

// Keep generated messages, tool results and encrypted reasoning out of the intermediate
// JSON round trip. Only the exact shapes produced by requestJSON take this
// path. Replay items and overrides keep the standard decoder and ordering.
func sourceResponseInput(value any) ([]sourceResponseItem, error) {
	items, _ := value.([]any)
	if len(items) == 0 {
		var result []sourceResponseItem
		err := decodeSource(value, &result)
		return result, err
	}
	result := make([]sourceResponseItem, len(items))
	var fallback []any
	var positions []int
	for i, raw := range items {
		item, _ := raw.(map[string]any)
		if directResponseItem(item, &result[i]) {
			continue
		}
		fallback = append(fallback, raw)
		positions = append(positions, i)
	}
	if len(fallback) != 0 {
		var decoded []sourceResponseItem
		if err := decodeSource(fallback, &decoded); err != nil {
			return nil, err
		}
		for i, pos := range positions {
			result[pos] = decoded[i]
		}
	}
	return result, nil
}

func directResponseItem(item map[string]any, dst *sourceResponseItem) bool {
	kind, _ := item["type"].(string)
	switch kind {
	case "message":
		role, ok := item["role"].(string)
		parts, _ := item["content"].([]any)
		if len(item) != 3 || !ok || !utf8.ValidString(role) || len(parts) != 1 {
			return false
		}
		part, _ := parts[0].(map[string]any)
		var block sourceResponsePart
		block.Type, _ = part["type"].(string)
		switch block.Type {
		case "input_text", "output_text":
			text, ok := part["text"].(string)
			if len(part) != 2 || !ok || !utf8.ValidString(text) {
				return false
			}
			block.Text = &text
		case "input_image":
			detail, hasDetail := part["detail"].(string)
			if len(part) != 3 || !hasDetail || !utf8.ValidString(detail) {
				return false
			}
			switch url := part["image_url"].(type) {
			case string:
				if !utf8.ValidString(url) {
					return false
				}
				block.ImageURL.value = url
			case sourceImageURL:
				block.ImageURL = url
			default:
				return false
			}
			block.Detail = detail
		case "input_file":
			name, hasName := part["filename"].(string)
			data, hasData := part["file_data"].(string)
			if len(part) != 3 || !hasName || !hasData || !utf8.ValidString(name) || !utf8.ValidString(data) {
				return false
			}
			block.Filename, block.FileData = name, data
		default:
			return false
		}
		*dst = sourceResponseItem{Type: kind, Role: role, Content: sourceResponseContent{Parts: []sourceResponsePart{block}}}
		return true
	case "function_call_output":
		id, ok := item["call_id"].(string)
		if len(item) != 3 || !ok || !utf8.ValidString(id) {
			return false
		}
		text, plain := item["output"].(string)
		parts, _ := item["output"].([]any)
		if plain && utf8.ValidString(text) || stringMapParts(parts) {
			*dst = sourceResponseItem{Type: kind, CallID: id, Output: item["output"]}
			return true
		}
	case "function_call":
		id, hasID := item["call_id"].(string)
		name, hasName := item["name"].(string)
		args, hasArgs := item["arguments"].(string)
		if len(item) == 4 && hasID && hasName && hasArgs && utf8.ValidString(id) && utf8.ValidString(name) && utf8.ValidString(args) {
			*dst = sourceResponseItem{Type: kind, CallID: id, Name: name, Arguments: args}
			return true
		}
	case "reasoning":
		id, hasID := item["id"].(string)
		content, hasContent := item["encrypted_content"].(string)
		summary, hasSummary := item["summary"].([]any)
		if len(item) == 4 && hasID && hasContent && hasSummary && utf8.ValidString(id) && utf8.ValidString(content) && (len(summary) == 0 || stringMapParts(summary)) {
			// Summary is a RawMessage and retains the original HTML escaping.
			raw, err := json.Marshal(summary)
			if err != nil {
				return false
			}
			*dst = sourceResponseItem{Type: kind, ID: id, EncryptedContent: &content, Summary: raw}
			return true
		}
	}
	return false
}

func stringMapParts(parts []any) bool {
	for _, raw := range parts {
		part, ok := raw.(map[string]any)
		if !ok {
			return false
		}
		for key, value := range part {
			if _, ok := value.(sourceImageURL); ok && key == "image_url" {
				continue
			}
			s, ok := value.(string)
			if !ok || !utf8.ValidString(key) || !utf8.ValidString(s) {
				return false
			}
		}
	}
	return len(parts) > 0
}

func sourceRequestBytes(config transportConfig, call fantasy.Call, body map[string]any) ([]byte, error) {
	return prepareSourceRequest(config, call, body, nil)
}

func prepareSourceRequest(config transportConfig, call fantasy.Call, body map[string]any, deferred *responseImages) ([]byte, error) {
	var prefix, suffix []string
	switch config.Kind {
	case "anthropic":
		prefix = []string{"model", "messages", "max_tokens", "system", "tools"}
		suffix = []string{"stream", "tool_choice"}
	case "responses":
		prefix = []string{"model", "instructions", "temperature", "tools"}
		suffix = []string{"stream", "input", "max_output_tokens"}
		if meter := trailingRuntimeMeter(call); meter != "" && body["instructions"] == meter && responsesDeveloperPrefix(config.Model) {
			prefix = []string{"model", "temperature", "tools"}
			suffix = append(suffix, "instructions")
		} else if slices.Contains(config.Order, "instructions") {
			prefix = []string{"model", "temperature", "tools"}
		}
	case "google":
		prefix = []string{"contents", "generationConfig", "tools", "systemInstruction"}
	default:
		prefix = []string{"model", "messages", "tools", "temperature"}
		suffix = []string{"max_tokens", "max_completion_tokens", "stream", "stream_options"}
	}
	order := append([]string(nil), prefix...)
	order = append(order, config.Order...)
	if params, ok := call.ProviderOptions[parametersKey].(*callParameters); ok {
		order = append(order, params.Order...)
	}
	var remaining []string
	for key := range body {
		if !slices.Contains(order, key) && !slices.Contains(suffix, key) {
			remaining = append(remaining, key)
		}
	}
	// The source model path adds these defaults before automatic reasoning fields.
	if config.Kind == "responses" && len(config.Order) == 0 {
		for _, key := range []string{"store", "prompt_cache_key", "include", "reasoning"} {
			if !slices.Contains(order, key) {
				order = append(order, key)
			}
		}
	}
	sort.Strings(remaining)
	order = append(order, remaining...)
	order = append(order, suffix...)
	return prepareSourceFields(config.Kind, body, order, call, deferred)
}

// These are the source wire's fixed struct fields and flattened request options.
// Every value is marshaled by encoding/json; this does not parse or repair JSON.
func encodeSourceFields(kind string, body map[string]any, order []string, call fantasy.Call) ([]byte, error) {
	return prepareSourceFields(kind, body, order, call, nil)
}

func prepareSourceFields(kind string, body map[string]any, order []string, call fantasy.Call, deferred *responseImages) ([]byte, error) {
	var output bytes.Buffer
	var images responseImages
	output.WriteByte('{')
	written := map[string]bool{}
	separator := ""
	for _, key := range order {
		value, exists := body[key]
		if !exists || written[key] {
			continue
		}
		written[key] = true
		// The typed input DTO would discard timing items and output metadata
		// required for stateless continuation. Ordinary and downgraded requests
		// retain their original encoding.
		prepared := value
		if key != "input" || kind != "responses" || persistentOptions(call) == nil || !hasPersistentClock(body) {
			var err error
			prepared, err = sourceValue(kind, key, value, call)
			if err != nil {
				return nil, err
			}
		}
		output.WriteString(separator)
		separator = ","
		writeClaudeJSON(&output, key)
		output.WriteByte(':')
		if items, ok := prepared.([]sourceResponseItem); ok && len(items) > 0 {
			if err := writeResponseItems(&output, items, &images, deferred != nil); err != nil {
				return nil, err
			}
		} else {
			writeClaudeJSON(&output, prepared)
		}
	}
	output.WriteByte('}')
	if deferred != nil && len(images) > 0 {
		*deferred = images
		return output.Bytes(), nil
	}
	return images.finish(output.Bytes())
}

// Count the large fields before writing. Missing even one image or a long
// message can cause the buffer to double near the end of a request.
func writeResponseItems(out *bytes.Buffer, items []sourceResponseItem, images *responseImages, deferred bool) error {
	var size, media, inline int
	for i := range items {
		item := &items[i]
		size += len(item.Arguments) + len(item.Summary)
		if item.EncryptedContent != nil {
			size += len(*item.EncryptedContent)
		}
		if item.Content.Text != nil {
			size += len(*item.Content.Text)
		}
		for _, part := range item.Content.Parts {
			if part.Text != nil {
				size += len(*part.Text)
			}
			inline += part.ImageURL.inlineSize()
			media += len(part.ImageURL.value) + len(part.FileData)
		}
		switch output := item.Output.(type) {
		case string:
			size += len(output)
		case []any:
			for _, raw := range output {
				part, _ := raw.(map[string]any)
				text, _ := part["text"].(string)
				pending, _ := part["image_url"].(sourceImageURL)
				inline += pending.inlineSize()
				image, _ := part["image_url"].(string)
				size += len(text)
				media += len(image)
			}
		}
	}
	// Allow for common escapes, field names and punctuation.
	size += size/8 + 64*len(items) + media
	if inline > 0 || media >= 64<<10 {
		// Stream large media into the destination. The streaming encoder
		// maintains 25% spare capacity in a bytes.Buffer, including its prefix.
		// The same spare space can hold deferred image data after encoding.
		spare := (size + out.Len()) / 4
		if !deferred {
			spare = max(spare, inline)
		}
		out.Grow(size + spare + 512)
		if inline > 0 {
			return images.write(out, items)
		}
		return jsonv2.MarshalWrite(out, items, json.DefaultOptionsV1(), jsontext.EscapeForHTML(false))
	}
	// Encode ordinary histories one item at a time to keep scratch space
	// bounded without retaining extra capacity for the entire request.
	out.Grow(size)
	out.WriteByte('[')
	for i := range items {
		if i > 0 {
			out.WriteByte(',')
		}
		writeClaudeJSON(out, &items[i])
	}
	out.WriteByte(']')
	return nil
}

func sourceValue(kind, key string, value any, call fantasy.Call) (any, error) {
	switch key {
	case "thinking":
		return sourcePolicyBytes(value, nil, []string{"type", "budget_tokens", "display"}, sourcePolicyRaw(call, key), call)
	case "reasoning":
		return sourcePolicyBytes(value, nil, []string{"effort", "summary"}, sourcePolicyRaw(call, key), call)
	case "generationConfig":
		var initial []string
		if call.MaxOutputTokens != nil {
			initial = append(initial, "maxOutputTokens")
		}
		if call.Temperature != nil {
			initial = append(initial, "temperature")
		}
		return sourcePolicyBytes(value, initial, []string{"maxOutputTokens", "temperature", "topP", "topK", "thinkingConfig"}, sourcePolicyRaw(call, key), call)
	case "systemInstruction":
		var result sourceGoogleSystem
		return &result, decodeSource(value, &result)
	case "contents":
		var result []sourceGoogleContent
		err := decodeSource(value, &result)
		return result, err
	case "input":
		if kind == "responses" {
			return sourceResponseInput(value)
		}
	case "messages":
		if kind == "anthropic" {
			var result []sourceAnthropicMessage
			err := decodeSource(value, &result)
			return result, err
		}
		var result []sourceChatMessage
		err := decodeSource(value, &result)
		return result, err
	case "system":
		if kind == "anthropic" {
			var result []sourceAnthropicBlock
			err := decodeSource(value, &result)
			return result, err
		}
	case "tools":
		return sourceTools(kind, value, call)
	}
	return value, nil
}

func sourceTools(kind string, value any, call fantasy.Call) (any, error) {
	switch kind {
	case "anthropic":
		var result []sourceAnthropicTool
		if err := decodeSource(value, &result); err != nil {
			return nil, err
		}
		for i := range result {
			var err error
			result[i].InputSchema, err = declarationSchema(call, result[i].Name, result[i].InputSchema, "anthropic")
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	case "responses":
		var result []sourceResponsesTool
		if err := decodeSource(value, &result); err != nil {
			return nil, err
		}
		clock := len(result) > 0 && result[len(result)-1].Type == "clock" && persistentOptions(call) != nil
		if clock {
			result = result[:len(result)-1]
		}
		for i := range result {
			var err error
			result[i].Parameters, err = declarationSchema(call, result[i].Name, result[i].Parameters, "responses")
			if err != nil {
				return nil, err
			}
		}
		if clock {
			tools := make([]any, len(result), len(result)+1)
			for i, tool := range result {
				tools[i] = tool
			}
			return append(tools, map[string]any{"type": "clock"}), nil
		}
		return result, nil
	case "google":
		tools := wireArray(value)
		if tools != nil {
			if len(tools) != 1 {
				return nil, fmt.Errorf("Gemini function declaration group is invalid")
			}
			value = tools[0]
		}
		var result sourceGoogleTools
		if err := decodeSource(value, &result); err != nil {
			return nil, err
		}
		for i := range result.FunctionDeclarations {
			var err error
			tool := &result.FunctionDeclarations[i]
			tool.ParametersJSONSchema, err = declarationSchema(call, tool.Name, tool.ParametersJSONSchema, "google")
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	default:
		var result []sourceChatTool
		if err := decodeSource(value, &result); err != nil {
			return nil, err
		}
		for i := range result {
			var err error
			tool := &result[i].Function
			tool.Parameters, err = declarationSchema(call, tool.Name, tool.Parameters, "chat")
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	}
}

// Captured native option objects remain extensible. Keep the typed wire prefix,
// then the original policy member order and newly inserted source fields. The
// standard decoder reads only this concrete native-options object's members;
// opaque extension values remain raw JSON and never pass through a closed DTO.
func sourcePolicyRaw(call fantasy.Call, name string) json.RawMessage {
	if params, ok := call.ProviderOptions[parametersKey].(*callParameters); ok {
		return params.Raw[name]
	}
	return nil
}
func sourcePolicyBytes(value any, initial, known []string, original json.RawMessage, call fantasy.Call) (json.RawMessage, error) {
	current := wireObject(value)
	if current == nil {
		return json.Marshal(value)
	}
	body := make(map[string]any, len(current))
	for key, field := range current {
		body[key] = field
	}
	order := append([]string(nil), initial...)
	originals := map[string]json.RawMessage{}
	if len(original) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(original))
		if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
			return nil, fmt.Errorf("captured native options object is invalid")
		}
		for decoder.More() {
			name, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			var raw json.RawMessage
			if err := decoder.Decode(&raw); err != nil {
				return nil, err
			}
			key := name.(string)
			originals[key] = raw
			order = append(order, key)
			if !slices.Contains(known, key) {
				if _, exists := body[key]; exists {
					body[key] = raw
				}
			}
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
	}
	order = append(order, known...)
	var remaining []string
	for key := range body {
		if !slices.Contains(order, key) {
			remaining = append(remaining, key)
		}
	}
	sort.Strings(remaining)
	order = append(order, remaining...)
	if thinking, exists := current["thinkingConfig"]; exists {
		raw, err := sourcePolicyBytes(thinking, nil, []string{"thinkingBudget", "thinkingLevel", "includeThoughts"}, originals["thinkingConfig"], call)
		if err != nil {
			return nil, err
		}
		body["thinkingConfig"] = raw
	}
	raw, err := encodeSourceFields("native-options", body, order, call)
	return json.RawMessage(raw), err
}
