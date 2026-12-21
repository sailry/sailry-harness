package model

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func fixturePNG(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&b, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDamagedHistoricalImages(t *testing.T) {
	pixels := fixturePNG(t, 4)
	bad := pixels[:bytes.Index(pixels, []byte("IDAT"))+5]
	encoded := base64.StdEncoding.EncodeToString(bad)
	good := base64.StdEncoding.EncodeToString(pixels)
	mime := "image/png"
	turn := protocol.NewTurnID()
	message := func(role canonical.Role, blocks ...canonical.Block) canonical.Record {
		return canonical.NewRecord(turn, "message", canonical.NewMessage(role, blocks...), time.Unix(100, 0))
	}
	asset := canonical.AssetRef{Digest: "bad", Mime: mime, Size: uint64(len(bad))}
	result := &canonical.ToolResponse{ID: "shot", Name: "capture", Format: canonical.MCP, Status: canonical.ToolSuccess,
		Result:      canonical.Payload{Value: json.RawMessage(`{"content":[{"type":"text","text":"keep-result"},{"type":"image","mimeType":"image/png","data":"` + encoded + `"},{"type":"resource","resource":{"mimeType":"image/png","blob":"` + encoded + `"}},{"type":"image","mimeType":"image/png","data":"` + good + `"}]}`)},
		Attachments: []canonical.Attachment{{Asset: asset}},
	}
	request := Request{Assets: map[string][]byte{"bad": bad}, Records: []canonical.Record{
		message(canonical.User, canonical.Text(0, "Keep text"),
			canonical.Block{Kind: "image", Index: 1, Data: &canonical.AssetContent{Asset: asset}},
			canonical.Block{Kind: "file", Index: 2, Data: &canonical.FileContent{File: canonical.FileRef{URI: encoded, Mime: &mime}}},
			canonical.Block{Kind: "file", Index: 3, Data: &canonical.FileContent{File: canonical.FileRef{URI: "malformed!", Mime: &mime}}}),
		message(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &canonical.ToolRequest{ID: "shot", Name: "capture", Arguments: json.RawMessage(`{}`)}}),
		message(canonical.User, canonical.Block{Kind: "tool_response", Data: result}),
		message(canonical.User, canonical.Text(0, "Continue now")),
	}}
	before, err := json.Marshal(request.Records)
	if err != nil {
		t.Fatal(err)
	}
	check := func(body []byte) {
		t.Helper()
		text := string(body)
		if strings.Contains(text, `"`+encoded+`"`) || strings.Contains(text, `,`+encoded+`"`) || strings.Contains(text, "malformed!") || strings.Count(text, good) != 1 {
			t.Fatalf("image mismatch: %s", text)
		}
		if !strings.Contains(text, invalidImageNote) || !strings.Contains(text, "Continue now") || !strings.Contains(text, "keep-result") || !strings.Contains(text, "shot") {
			t.Fatalf("unexpected replay: %s", text)
		}
	}
	provider := protocol.DefaultConversationProvider()
	provider.Api, provider.Authentication = protocol.ConversationModelApiResponses, protocol.AuthenticationApiKey
	provider.Models = []protocol.ConversationModel{{ID: "vision", Vision: true}}
	binding := Binding{Provider: provider, Config: protocol.SessionConfig{Model: "vision", Effort: protocol.Effort{Kind: "default"}}}
	call, err := BuildCall(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := requestJSON(transportConfig{Kind: "responses", Model: "vision"}, call)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	check(body)
	plugin, binding, _ := pluginFixture(t, "", nil)
	entry := protocol.DefaultConversationModel()
	entry.ID, entry.Vision = binding.Config.Model, true
	binding.Provider.Models = []protocol.ConversationModel{entry}
	call, err = BuildCall(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	pluginWire, err := plugin.request(call)
	if err != nil {
		t.Fatal(err)
	}
	body, err = json.Marshal(pluginWire.Messages)
	if err != nil {
		t.Fatal(err)
	}
	check(body)
	parts := []any{map[string]any{"type": "input_image", "image_url": "data:image/png;base64," + encoded}, map[string]any{"type": "input_image", "image_url": "data:image/png;base64," + good}}
	items := []any{map[string]any{"type": "function_call_output", "output": parts, "call_id": "shot"}, map[string]any{"type": "compaction", "encrypted_content": "opaque"}}
	checkReplayImages(items)
	if parts[0].(map[string]any)["text"] != invalidImageNote || parts[1].(map[string]any)["image_url"] != "data:image/png;base64,"+good || items[1].(map[string]any)["encrypted_content"] != "opaque" {
		t.Fatal("bad native replay projection")
	}
	after, err := json.Marshal(request.Records)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("projection modified stored history")
	}
}
