package model

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMediaDataURL(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3, 4, 65537} {
		file := fantasy.FilePart{MediaType: "image/png", Data: make([]byte, n)}
		for i := range file.Data {
			file.Data[i] = byte(i)
		}
		want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(file.Data)
		if dataURL(file) != want {
			t.Fatalf("data URL changed for %d bytes", n)
		}
	}
}

func TestResponseInputWire(t *testing.T) {
	output := func(id string, parts ...any) map[string]any {
		return map[string]any{"type": "function_call_output", "call_id": id, "output": parts}
	}
	image := map[string]any{"type": "input_image", "detail": "auto", "image_url": "data:image/png;base64,+/8="}
	input := []any{
		map[string]any{"type": "message", "role": "user", "content": "a < b && c"},
		map[string]any{"type": "function_call", "name": "read", "call_id": "a", "arguments": `{"path":"a<&b"}`},
		map[string]any{"type": "function_call_output", "call_id": "a", "output": "<data>\n&\t"},
		map[string]any{"type": "function_call_output", "call_id": "b", "output": ""},
		map[string]any{"type": "function_call_output", "call_id": "c", "output": "\xff"},
		map[string]any{"type": "reasoning", "id": "r", "encrypted_content": "<data>", "summary": []any{map[string]any{"type": "summary_text", "text": "<&>"}}},
		map[string]any{"type": "reasoning", "id": "r2", "encrypted_content": "", "summary": []any{}},
		map[string]any{"type": "reasoning", "id": "r3", "encrypted_content": "abc", "summary": []any{}, "status": "completed"},
		output("one", map[string]any{"type": "input_text", "text": "<captured>"}, image),
		output("native", map[string]any{"value": json.RawMessage(`1.000`)}),
		map[string]any{"type": "function_call_output", "status": "completed", "call_id": "two", "output": []any{image}},
		output("three", image, image),
	}
	before := claudeJSON(input)
	var original []sourceResponseItem
	if err := decodeSource(input, &original); err != nil {
		t.Fatal(err)
	}
	want := append([]byte(`{"input":`), claudeJSON(original)...)
	want = append(want, `,"stream":true}`...)
	body := map[string]any{"input": input, "stream": true}
	got, err := encodeSourceFields("responses", body, []string{"input", "stream"}, fantasy.Call{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("encoded input = %s, want %s", got, want)
	}
	if !bytes.Equal(claudeJSON(input), before) {
		t.Fatal("encoding changed the original input")
	}
}

func BenchmarkResponsesToolImage(b *testing.B) {
	file := fantasy.FilePart{MediaType: "image/png", Data: make([]byte, 1<<20)}
	call := fantasy.Call{Prompt: []fantasy.Message{
		{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: "Look at the page"}}},
		{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{
			fantasy.ToolResultPart{ToolCallID: "call", Output: fantasy.ToolResultOutputContentText{Text: "captured"}},
			file,
		}},
	}}
	config := transportConfig{Kind: "responses", Model: "test"}
	b.ReportAllocs()
	b.SetBytes(int64(len(file.Data)))
	for b.Loop() {
		body, err := streamRequest(config, call)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := sourceRequestBytes(config, call, body); err != nil {
			b.Fatal(err)
		}
	}
}

// TestToolResultMedia holds every wire to the same rule: an image a tool
// returned reaches a vision model as an image and never as base64 text.
func TestToolResultMedia(t *testing.T) {
	t.Parallel()
	pixels := fixturePNG(t, 2)
	encoded := base64.StdEncoding.EncodeToString(pixels)
	request := func(response canonical.ToolResponse) Request {
		turn, created := protocol.NewTurnID(), time.Unix(100, 0)
		call := canonical.Block{Kind: "tool_request", Data: &canonical.ToolRequest{ID: "call", Name: "browser", Arguments: json.RawMessage(`{}`)}}
		return Request{Assets: map[string][]byte{"digest": pixels}, Records: []canonical.Record{
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Look at the page")), created),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, call), created),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Block{Kind: "tool_response", Data: &response}), created),
			canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Continue")), created),
		}}
	}
	lifted := canonical.ToolResponse{ID: "call", Name: "browser", Status: canonical.ToolSuccess, Result: canonical.Payload{Value: json.RawMessage(`{"kind":"browser","data":{"tab":1}}`)},
		Attachments: []canonical.Attachment{{Asset: canonical.AssetRef{Digest: "digest", Mime: "image/png", Size: uint64(len(pixels))}}}}
	mcp := canonical.ToolResponse{ID: "call", Name: "browser", Status: canonical.ToolSuccess, Format: canonical.MCP,
		Result: canonical.Payload{Value: json.RawMessage(`{"content":[{"type":"text","text":"captured"},{"type":"image","data":"` + encoded + `","mimeType":"image/png"}]}`)}}
	body := func(t *testing.T, api protocol.ConversationModelApi, kind, name string, vision bool, response canonical.ToolResponse) (map[string]any, string) {
		t.Helper()
		provider := protocol.DefaultConversationProvider()
		provider.ID, provider.Api, provider.Authentication, provider.Enabled = protocol.NewProviderID(), api, protocol.AuthenticationApiKey, true
		entry := protocol.DefaultConversationModel()
		entry.ID, entry.Vision = name, vision
		provider.Models = []protocol.ConversationModel{entry}
		binding := Binding{Provider: provider, Config: protocol.SessionConfig{Provider: provider.ID, Model: name, Effort: protocol.Effort{Kind: "default"}}}
		call, err := BuildCall(binding, request(response))
		if err != nil {
			t.Fatal(err)
		}
		config := transportConfig{Kind: kind, Model: name}
		value, err := requestJSON(config, call)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := sourceRequestBytes(config, call, value)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded, string(raw)
	}
	for name, response := range map[string]canonical.ToolResponse{"lifted": lifted, "mcp": mcp} {
		t.Run(name, func(t *testing.T) {
			t.Run("anthropic", func(t *testing.T) {
				decoded, _ := body(t, protocol.ConversationModelApiAnthropic, "anthropic", "claude", true, response)
				content := wireArray(valueAt(decoded, "messages.2.content.0.content"))
				image := wireObject(content[len(content)-1])
				if valueAt(decoded, "messages.2.content.0.type") != "tool_result" || image["type"] != "image" || valueAt(image, "source.data") != encoded || valueAt(image, "source.media_type") != "image/png" {
					t.Errorf("tool result = %#v", valueAt(decoded, "messages.2.content.0"))
				}
				if wireObject(content[0])["type"] != "text" {
					t.Errorf("tool result text = %#v", content[0])
				}
			})
			t.Run("responses", func(t *testing.T) {
				decoded, _ := body(t, protocol.ConversationModelApiResponses, "responses", "gpt", true, response)
				var output []any
				for _, item := range wireArray(decoded["input"]) {
					if wireObject(item)["type"] == "function_call_output" {
						output = wireArray(wireObject(item)["output"])
					}
				}
				if len(output) != 2 || valueAt(output, "0.type") != "input_text" || valueAt(output, "1.type") != "input_image" || valueAt(output, "1.image_url") != "data:image/png;base64,"+encoded {
					t.Errorf("function output = %#v", output)
				}
			})
			t.Run("chat", func(t *testing.T) {
				decoded, _ := body(t, protocol.ConversationModelApiChatCompletions, "chat", "vision", true, response)
				messages := wireArray(decoded["messages"])
				roles := []string{}
				for _, message := range messages {
					roles = append(roles, wireString(wireObject(message)["role"]))
				}
				if strings.Join(roles, ",") != "user,assistant,tool,user,user" {
					t.Fatalf("message roles = %v", roles)
				}
				if text := wireString(valueAt(decoded, "messages.2.content")); !strings.HasSuffix(text, toolImageNext) {
					t.Errorf("tool message = %q", text)
				}
				if valueAt(decoded, "messages.3.content.0.image_url.url") != "data:image/png;base64,"+encoded {
					t.Errorf("image message = %#v", messages[3])
				}
			})
			t.Run("gemini", func(t *testing.T) {
				decoded, _ := body(t, protocol.ConversationModelApiGemini, "google", "gemini-3-pro", true, response)
				if valueAt(decoded, "contents.2.parts.0.functionResponse.parts.0.inlineData.data") != encoded {
					t.Errorf("function response = %#v", valueAt(decoded, "contents.2.parts"))
				}
				decoded, _ = body(t, protocol.ConversationModelApiGemini, "google", "gemini-2.5-pro", true, response)
				if valueAt(decoded, "contents.2.parts.0.inlineData.data") != encoded || valueAt(decoded, "contents.2.parts.1.functionResponse.name") != "browser" {
					t.Errorf("function response parts = %#v", valueAt(decoded, "contents.2.parts"))
				}
			})
			t.Run("without vision", func(t *testing.T) {
				for kind, api := range map[string]protocol.ConversationModelApi{"anthropic": protocol.ConversationModelApiAnthropic, "responses": protocol.ConversationModelApiResponses, "chat": protocol.ConversationModelApiChatCompletions, "google": protocol.ConversationModelApiGemini} {
					_, raw := body(t, api, kind, "text-only", false, response)
					if strings.Contains(raw, encoded) || !strings.Contains(raw, toolImageOmitted) {
						t.Errorf("%s request carries the image or no note", kind)
					}
				}
			})
		})
	}
	t.Run("large image is refused", func(t *testing.T) {
		response := lifted
		response.Attachments = []canonical.Attachment{{Asset: canonical.AssetRef{Digest: "digest", Mime: "image/png", Size: MaxToolMediaBytes + 1}}}
		_, raw := body(t, protocol.ConversationModelApiAnthropic, "anthropic", "claude", true, response)
		if strings.Contains(raw, encoded) || !strings.Contains(raw, toolImageLarge) {
			t.Error("oversized image was sent or left no note")
		}
	})
	t.Run("model adapter", func(t *testing.T) {
		for _, vision := range []bool{true, false} {
			model, binding, _ := pluginFixture(t, "", nil)
			entry := protocol.DefaultConversationModel()
			entry.ID, entry.Vision = "captured", true
			binding.Provider.Models = []protocol.ConversationModel{entry}
			(**binding.Provider.Binding).Adapter.Capabilities.Vision = vision
			call, err := BuildCall(binding, request(lifted))
			if err != nil {
				t.Fatal(err)
			}
			wire, err := model.request(call)
			if err != nil {
				t.Fatal(err)
			}
			var result map[string]any
			for _, message := range wire.Messages {
				if tool, ok := message.Data.(*protocol.PluginModelAdapterWireMessageToolPayload); ok {
					if err := json.Unmarshal(tool.Parts[0].Data.(*protocol.PluginModelAdapterWirePartJsonPayload).Value, &result); err != nil {
						t.Fatal(err)
					}
				}
			}
			content := wireArray(result["content"])
			if sent := len(content) == 2 && valueAt(content, "1.type") == "image" && valueAt(content, "1.data") == encoded; sent != vision || valueAt(content, "0.type") != "text" {
				t.Errorf("adapter vision %v received %#v", vision, content)
			}
		}
	})
	t.Run("grouped chat results precede their images", func(t *testing.T) {
		provider := protocol.DefaultConversationProvider()
		provider.ID, provider.Api, provider.Authentication, provider.Enabled = protocol.NewProviderID(), protocol.ConversationModelApiChatCompletions, protocol.AuthenticationApiKey, true
		entry := protocol.DefaultConversationModel()
		entry.ID, entry.Vision = "vision", true
		provider.Models = []protocol.ConversationModel{entry}
		binding := Binding{Provider: provider, Config: protocol.SessionConfig{Provider: provider.ID, Model: "vision", Effort: protocol.Effort{Kind: "default"}}}
		value := request(lifted)
		second := lifted
		second.ID = "other"
		value.Records[1] = canonical.NewRecord(value.Records[1].Turn, "message", canonical.NewMessage(canonical.Assistant,
			canonical.Block{Kind: "tool_request", Data: &canonical.ToolRequest{ID: "call", Name: "browser", Arguments: json.RawMessage(`{}`)}},
			canonical.Block{Index: 1, Kind: "tool_request", Data: &canonical.ToolRequest{ID: "other", Name: "browser", Arguments: json.RawMessage(`{}`)}}), time.Unix(100, 0))
		value.Records[2] = canonical.NewRecord(value.Records[2].Turn, "message", canonical.NewMessage(canonical.User,
			canonical.Block{Kind: "tool_response", Data: &lifted}, canonical.Block{Index: 1, Kind: "tool_response", Data: &second}), time.Unix(100, 0))
		call, err := BuildCall(binding, value)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := requestJSON(transportConfig{Kind: "chat", Model: "vision"}, call)
		if err != nil {
			t.Fatal(err)
		}
		roles := []string{}
		for _, message := range wireArray(decoded["messages"]) {
			roles = append(roles, wireString(wireObject(message)["role"]))
		}
		if strings.Join(roles, ",") != "user,assistant,tool,tool,user,user" || len(wireArray(valueAt(decoded, "messages.4.content"))) != 2 {
			t.Errorf("message roles = %v", roles)
		}
	})
}

func BenchmarkResponseHistoryWire(b *testing.B) {
	var input []any
	signature := strings.Repeat("x", 8192)
	result := strings.Repeat("line with \"escaped\" text <a>&\n", 256)
	for range 96 {
		input = append(input,
			map[string]any{"type": "reasoning", "id": "r", "encrypted_content": signature, "summary": []any{map[string]any{"type": "summary_text", "text": "details"}}},
			map[string]any{"type": "function_call", "call_id": "id", "name": "read", "arguments": `{"path":"fixture"}`},
			map[string]any{"type": "function_call_output", "call_id": "id", "output": result})
	}
	body := map[string]any{"input": input, "stream": true}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := encodeSourceFields("responses", body, []string{"input", "stream"}, fantasy.Call{}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestResponsesDeferredImageWire(t *testing.T) {
	t.Parallel()
	file := func(mime string, n int) fantasy.FilePart {
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(i * 31)
		}
		return fantasy.FilePart{MediaType: mime, Data: data}
	}
	large := file("image/png", 1<<20)
	other := file("image/jpeg", 65537)
	quoted := file("image/test\"mime", 65538)
	small := file("image/gif", 8)
	text := fantasy.TextPart{Text: "data:image/png;base64, <&> \"image_url\"\n\u2028\u2029"}
	capture := fantasy.ToolResultPart{ToolCallID: "id", Output: fantasy.ToolResultOutputContentText{Text: "Image \"description\" <&>\n\u2028"}}
	for name, input := range map[string]fantasy.Prompt{
		"user":  {{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{text, large}}},
		"tool":  {{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{capture, large, other}}},
		"mixed": {{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{text, other, small, quoted}}, {Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{capture, small, large, other}}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, options := range []map[string]any{nil, {"prompt_cache_options": map[string]any{"mode": "explicit"}}, {"input": []any{map[string]any{"role": "user", "type": "message", "content": "override"}}}} {
				call := fantasy.Call{Prompt: input}
				config := transportConfig{Kind: "responses", Model: "fixture", JSON: options}
				full, err := requestJSON(config, call)
				if err != nil {
					t.Fatal(err)
				}
				want, err := sourceRequestBytes(config, call, full)
				if err != nil {
					t.Fatal(err)
				}
				body, err := streamRequest(config, call)
				if err != nil {
					t.Fatal(err)
				}
				for range 2 {
					got, err := sourceRequestBytes(config, call, body)
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(got, want) {
						t.Fatalf("image wire changed: got %d bytes, want %d", len(got), len(want))
					}
				}
			}
		})
	}
}

func BenchmarkResponsesImageHistory(b *testing.B) {
	file := fantasy.FilePart{MediaType: "image/png", Data: make([]byte, 1<<20)}
	text := fantasy.TextPart{Text: strings.Repeat("tool result and history\n", 32768)}
	call := fantasy.Call{Prompt: []fantasy.Message{
		{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{text, file, text, file, text}},
	}}
	config := transportConfig{Kind: "responses", Model: "test"}
	body, err := streamRequest(config, call)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := sourceRequestBytes(config, call, body); err != nil {
			b.Fatal(err)
		}
	}
}

func TestResponseImagesExpandInPlace(t *testing.T) {
	const prefix, middle, suffix = `["prefix`, `","next`, `","tail"]`
	images := responseImages{
		{offset: len(prefix), data: []byte("abcd")},
		{offset: len(prefix) + len(middle), data: []byte("12345")},
	}
	plain := prefix + middle + suffix
	want := prefix + "YWJjZA==" + middle + "MTIzNDU=" + suffix
	for _, capacity := range []int{len(plain), len(want)} {
		buf := make([]byte, len(plain), capacity)
		copy(buf, plain)
		got, err := images.finish(buf)
		if err != nil || string(got) != want {
			t.Fatalf("capacity %d: %q, %v", capacity, got, err)
		}
		if capacity == len(want) && &got[0] != &buf[0] {
			t.Fatal("discarded reserved image space")
		}
	}
}
