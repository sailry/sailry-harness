package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestClaude56ReplayOnMessagesWire(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		model string
		oauth bool
	}{
		{"claude-opus-5-6", false},
		{"claude-opus-5.6", true},
		{"claude-sonnet-5-6-20261201", false},
		{"claude-sonnet-5.6", true},
	} {
		t.Run(tc.model, func(t *testing.T) {
			response := string(fixture(t, "anthropic-text.sse"))
			server := serverFixture(t, response, response, response)
			binding := replayFixtureBinding()
			binding.Config.Model, binding.Config.Effort = tc.model, protocol.Effort{Kind: "high"}
			binding.Provider.Authentication = protocol.AuthenticationApiKey
			if tc.oauth {
				binding.Provider.Authentication = protocol.AuthenticationClaudeOAuth
			}
			config := transportConfig{Kind: "anthropic", Model: tc.model, Endpoint: server.URL, Key: "fixture", OAuth: tc.oauth, AnthropicAPIKey: !tc.oauth}
			language, err := newSDK(t.Context(), config)
			if err != nil {
				t.Fatal(err)
			}
			binding.Turn = protocol.NewTurnID()
			message := func(role canonical.Role, blocks ...canonical.Block) canonical.Record {
				return canonical.NewRecord(binding.Turn, "message", canonical.NewMessage(role, blocks...), time.Time{})
			}
			request := Request{
				System:  "Instructions",
				Records: []canonical.Record{message(canonical.User, canonical.Text(0, "Inspect"))},
				Tools:   []Tool{{Name: "read", InputSchema: objectFixture(t, "schema.json")}},
			}
			send := func() string {
				t.Helper()
				before, _ := json.Marshal(request.Records)
				call, err := BuildCall(binding, request)
				if err != nil {
					t.Fatal(err)
				}
				collect(t, language, call)
				after, _ := json.Marshal(request.Records)
				if string(before) != string(after) {
					t.Fatal("projection modified stored history")
				}
				return ReplayPrefix(call)
			}
			origin := send()
			signature := "original-signature"
			reply := message(canonical.Assistant,
				canonical.Block{Kind: "thinking", Data: &canonical.Thinking{Text: "Reasoning", Signature: &signature}},
				canonical.Text(1, "Reading now"),
				canonical.Block{Index: 2, Kind: "tool_request", Data: &canonical.ToolRequest{ID: "toolu_a", Name: "read", Arguments: json.RawMessage(`{"path":"file"}`)}})
			reply.Metadata.Runtime = &canonical.Runtime{AgentVisible: true, Inference: &canonical.Inference{
				Provider: "sailry:" + binding.Provider.ID.String(), RequestedModel: tc.model, ReplayPrefix: origin,
			}}
			result := message(canonical.User, canonical.Block{Kind: "tool_response", Data: &canonical.ToolResponse{
				ID: "toolu_a", Name: "read", Status: canonical.ToolSuccess, Result: canonical.Payload{Value: json.RawMessage(`"contents"`)},
			}})
			request.Records = append(request.Records, reply, result)
			send()
			request.Records = append(request.Records, message(canonical.Assistant, canonical.Text(0, "Done")))
			request.System = "Updated instructions"
			request.Records[0] = message(canonical.User, canonical.Text(0, "Revised history"))
			binding.Turn = protocol.NewTurnID()
			request.Records = append(request.Records, message(canonical.User, canonical.Text(0, "Continue")))
			send()
			requests := server.captured()
			if len(requests) != 3 {
				t.Fatalf("got %d requests, want 3", len(requests))
			}
			checkValue(t, requests[1].Body, "messages.1.content.0.signature", signature)
			checkValue(t, requests[1].Body, "messages.1.content.2.id", "toolu_a")
			for _, r := range requests[1:] {
				checkValue(t, r.Body, "messages.2.content.0.tool_use_id", "toolu_a")
			}
			if strings.Contains(string(requests[2].Raw), signature) {
				t.Fatal("replayed signed thinking after system and earlier messages changed")
			}
			checkValue(t, requests[2].Body, "messages.1.content.0.text", "Reading now")
			checkValue(t, requests[2].Body, "messages.1.content.1.id", "toolu_a")
			for _, r := range requests {
				checkValue(t, r.Body, "model", tc.model)
				checkValue(t, r.Body, "thinking.type", "adaptive")
				checkValue(t, r.Body, "thinking.block_binding.prefix_mismatch_behavior", "drop_block")
				checkValue(t, r.Body, "output_config.effort", "high")
				if strings.Count(r.Headers.Get("anthropic-beta"), "thinking-binding-controls-2026-08-01") != 1 {
					t.Fatalf("missing or repeated thinking beta: %v", r.Headers.Get("anthropic-beta"))
				}
			}
		})
	}
}

func TestClaude56LegacyThinkingReplay(t *testing.T) {
	t.Parallel()
	binding := replayFixtureBinding()
	binding.Config.Model = "claude-opus-5-6"
	call := replayFixtureCall()
	call.Prompt = append(call.Prompt, replayFixtureAssistant(), replayFixtureResult())
	if _, err := scopeReplay(binding, &call, nil); err != nil {
		t.Fatal(err)
	}
	if len(call.Prompt) != 4 || len(call.Prompt[2].Content) != 2 ||
		call.Prompt[2].Content[0].GetType() != fantasy.ContentTypeText ||
		call.Prompt[2].Content[1].GetType() != fantasy.ContentTypeToolCall ||
		call.Prompt[3].Content[0].GetType() != fantasy.ContentTypeToolResult {
		t.Fatal("legacy replay must drop unbound native and redacted thinking but retain the tool exchange")
	}
}

func TestClaude56BindingRespectsProviderPolicy(t *testing.T) {
	t.Parallel()
	binding := replayFixtureBinding()
	binding.Config.Model = "claude-opus-5-6"
	for _, option := range []string{
		`{"type":"disabled"}`,
		`{"type":"between_tools"}`,
		`{"type":"adaptive","display":"omitted","block_binding":{"prefix_mismatch_behavior":"error"}}`,
	} {
		policy := protocol.ConversationPresetsRequestPolicy{Models: []string{binding.Config.Model}, Body: map[string]json.RawMessage{"thinking": json.RawMessage(option)}}
		provider := &protocol.ConversationPresetsBinding{Policies: []protocol.ConversationPresetsRequestPolicy{policy}}
		binding.Provider.Binding = &provider
		params := requestParameters(binding, &fantasy.Call{})
		var expected any
		if err := json.Unmarshal([]byte(option), &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(params.Body["thinking"], expected) {
			t.Fatalf("changed explicit option %s to %v", option, params.Body["thinking"])
		}
	}
}
