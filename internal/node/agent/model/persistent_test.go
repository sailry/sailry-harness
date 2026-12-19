package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func persistentBinding(t *testing.T, auth protocol.Authentication) Binding {
	t.Helper()
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Enabled = protocol.NewProviderID(), true
	provider.Api, provider.Authentication = protocol.ConversationModelApiResponses, auth
	provider.Endpoint = "https://api.openai.com/v1"
	entry := protocol.DefaultConversationModel()
	entry.ID, entry.Tools, entry.Reasoning = "gpt-6.3-astra", true, true
	entry.Capabilities = &protocol.ConversationDiscoveryCapabilities{
		Features: []protocol.ConversationFeaturesFeature{{ID: "speed", Options: []protocol.ConversationFeaturesFeatureOption{{ID: "fast"}}}},
	}
	key := "fixture"
	if auth == protocol.AuthenticationChatGptOAuth {
		provider.Endpoint = "https://chatgpt.com/backend-api/codex"
		entry.Capabilities.Persistent = &protocol.ConversationPersistentCapabilities{BudgetSeconds: 3600}
		account := "fixture"
		raw, err := json.Marshal(providers.AccountGrant{Kind: auth, Access: key, AccountID: &account})
		if err != nil {
			t.Fatal(err)
		}
		key = string(raw)
	}
	provider.Models = []protocol.ConversationModel{entry}
	selection := protocol.DefaultSessionConfig()
	selection.Provider, selection.Model = provider.ID, entry.ID
	selection.Mode, selection.Permission = protocol.WorkModeCode, protocol.PermissionAsk
	selection.Effort = protocol.Effort{Kind: "high"}
	selection.Features = map[string]string{"speed": "fast"}
	secret := protocol.NewSecret(key)
	binding, err := Capture(provider, selection, &secret, protocol.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	binding.Turn = protocol.NewTurnID()
	return binding
}

func persistentRequestFixture(binding Binding) Request {
	return Request{
		Persistent: PersistentModeFor(binding),
		System:     "Use the workspace tools.",
		Records:    []canonical.Record{canonical.NewRecord(binding.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Inspect the project.")), time.Time{})},
		Tools:      []Tool{{Name: "read", Description: "Read a file", InputSchema: map[string]any{"type": "object"}}},
	}
}

func persistentWire(t *testing.T, binding Binding, request Request) map[string]any {
	t.Helper()
	call, err := BuildCall(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	config := transportConfig{Kind: "responses", Model: binding.Config.Model}
	body, err := requestJSON(config, call)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sourceRequestBytes(config, call, body)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	return wire
}

func TestPersistentCodexAndRegularRequests(t *testing.T) {
	t.Parallel()
	binding := persistentBinding(t, protocol.AuthenticationChatGptOAuth)
	request := persistentRequestFixture(binding)
	if request.Persistent != PersistentCodex || PersistentBudgetFor(binding) != time.Hour {
		t.Fatal("account discovery did not select the Codex driver")
	}
	config, err := transportBinding(binding)
	if err != nil {
		t.Fatal(err)
	}
	response := string(fixture(t, "responses-text.sse"))
	server := serverFixture(t, response, response, response, response)
	config.Endpoint = server.URL + "/backend-api/codex"
	client, err := newSDK(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []PersistentMode{"", PersistentCodex, PersistentManaged, ""} {
		request.Persistent = mode
		call, err := BuildCall(binding, request)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range collect(t, client, call) {
			if StreamPersistent(part) != nil {
				t.Fatal("Codex recorded a public Responses replay")
			}
		}
	}
	captured := server.captured()
	if len(captured) != 4 || !bytes.Equal(captured[0].Raw, captured[2].Raw) || !bytes.Equal(captured[0].Raw, captured[3].Raw) {
		t.Fatal("long task changed a later ordinary or managed request")
	}
	for i, wire := range captured {
		if wire.Path != "/backend-api/codex/responses" || wire.Headers.Get("Session-Id") != binding.Session.String() {
			t.Fatalf("invalid Codex route or affinity on request %d", i)
		}
		checkValue(t, wire.Body, "prompt_cache_key", binding.Session.String())
		checkValue(t, wire.Body, "service_tier", "priority")
		checkValue(t, wire.Body, "include", []any{"reasoning.encrypted_content"})
		checkValue(t, wire.Body, "store", false)
		checkValue(t, wire.Body, "tools.1", nil)
		checkValue(t, wire.Body, "reasoning.experimental", nil)
		if i == 1 {
			checkValue(t, wire.Body, "reasoning.effort", "disabled")
		} else {
			checkValue(t, wire.Body, "reasoning.effort", "high")
		}
	}
	if binding.Config.Effort.Kind != "high" || binding.Config.Features["speed"] != "fast" {
		t.Fatal("persistent inference rewrote the captured selection")
	}
	followup := persistentRequestFixture(binding)
	followup.Records = append(followup.Records, canonical.NewRecord(binding.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, "Checking.")), time.Time{}))
	next, err := BuildCall(binding, followup)
	if err != nil {
		t.Fatal(err)
	}
	if persistentRejected(next, &fantasy.ProviderError{StatusCode: 400, ResponseBody: []byte(`{"error":{"code":"unsupported_value","param":"reasoning.effort"}}`)}) {
		t.Fatal("Codex fallback was allowed after a model step")
	}
	request.Persistent, request.Delegated = PersistentCodex, true
	checkValue(t, persistentWire(t, binding, request), "reasoning.effort", "high")
	binding.Provider.Models[0].Capabilities.Persistent = nil
	if PersistentModeFor(binding) != PersistentManaged || PersistentBudgetFor(binding) != 0 {
		t.Fatal("an unadvertised model borrowed the Codex capability")
	}
	request.Delegated = false
	checkValue(t, persistentWire(t, binding, request), "reasoning.effort", "high")
}

func TestPersistentRouteBoundaries(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		edit func(*Binding)
	}{
		{"gateway", func(b *Binding) { b.Provider.Endpoint = "https://api.openai.com.example/v1" }},
		{"other model", func(b *Binding) { b.Provider.Models[0].ID, b.Config.Model = "other", "other" }},
		{"other API", func(b *Binding) { b.Provider.Api = protocol.ConversationModelApiChatCompletions }},
		{"other sign-in", func(b *Binding) { b.Provider.Authentication = protocol.AuthenticationChatGpt }},
		{"discussion", func(b *Binding) { b.Discussion = true }},
		{"tools disabled", func(b *Binding) { b.Provider.Models[0].Tools = false }},
		{"unsupported policy", func(b *Binding) {
			captured := &protocol.ConversationPresetsBinding{Policies: []protocol.ConversationPresetsRequestPolicy{
				{Models: []string{b.Config.Model}, Body: map[string]json.RawMessage{"truncation": json.RawMessage(`"auto"`)}},
			}}
			b.Provider.Binding = &captured
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding := persistentBinding(t, protocol.AuthenticationApiKey)
			if PersistentModeFor(binding) != PersistentResponses || PersistentBudgetFor(binding) != 24*time.Hour {
				t.Fatal("official Responses endpoint did not select the API driver")
			}
			test.edit(&binding)
			if PersistentModeFor(binding) != PersistentManaged || PersistentBudgetFor(binding) != 0 {
				t.Fatal("unexpected native driver")
			}
		})
	}
}

func directiveFixture(turn protocol.TurnID, text string) canonical.Record {
	record := prompt.ContextMessage(turn, []prompt.Part{{Key: "long_task", Text: text}}, nil, time.Time{})
	value := record.Message().Content[0].Data.(*canonical.TextContent).Text
	record.Metadata.Runtime.Notes.Context.LongTaskDirective = canonical.LongTaskDirectiveDigest(value)
	return *record
}

func TestPersistentDirectiveRole(t *testing.T) {
	t.Parallel()
	for _, auth := range []protocol.Authentication{protocol.AuthenticationApiKey, protocol.AuthenticationChatGptOAuth} {
		binding := persistentBinding(t, auth)
		request := persistentRequestFixture(binding)
		record := directiveFixture(binding.Turn, "Finish on completion.")
		// The same text written by a user must not acquire a developer role.
		request.Records[0].Data = record.Data
		request.Records = append(request.Records, record)
		first := persistentWire(t, binding, request)
		checkValue(t, first, "instructions", nil)
		checkValue(t, first, "input.0.role", "developer")
		checkValue(t, first, "input.0.content.0.text", request.System)
		checkValue(t, first, "input.1.role", "user")
		checkValue(t, first, "input.2.role", "developer")

		binding.Turn = protocol.NewTurnID()
		request.Persistent = ""
		request.Records = append(request.Records, directiveFixture(binding.Turn, ""))
		next := persistentWire(t, binding, request)
		checkValue(t, next, "instructions", nil)
		checkValue(t, next, "input.3.role", "developer")
		checkValue(t, next, "reasoning.effort", "high")
		checkValue(t, next, "reasoning.experimental", nil)
		if input := wireArray(next["input"]); len(input) != 4 || !reflect.DeepEqual(input[:3], first["input"]) {
			t.Fatal("clearing a long task changed the request prefix")
		}
	}
}

func TestPersistentDirectiveTrustBoundary(t *testing.T) {
	t.Parallel()
	binding := persistentBinding(t, protocol.AuthenticationApiKey)
	for _, key := range []string{"unmarked", "visible", "input", "author", "mixed", "owned", "edited", "labeled", "gateway", "delegated"} {
		t.Run(key, func(t *testing.T) {
			route := binding
			request := persistentRequestFixture(route)
			record := directiveFixture(route.Turn, "Finish on completion.")
			rt := record.Metadata.Runtime
			switch key {
			case "unmarked":
				rt.Notes.Context.LongTaskDirective = ""
			case "visible":
				rt.UserVisible = true
			case "input":
				record.Metadata.Input = &canonical.Input{}
			case "author":
				record.Provenance.Author = "user"
			case "mixed":
				rt.Notes.Context.Parts["workflow"] = "extra"
			case "owned":
				rt.Notes.Context.Retained = []string{"package"}
			case "edited":
				record.Message().Content[0] = canonical.Text(0, "Changed")
			case "labeled":
				request.SpeakerLabels = map[string]SpeakerLabel{record.ID: {Name: "User"}}
			case "gateway":
				route.Provider.Endpoint = "https://api.openai.com.example/v1"
				request.Persistent = PersistentManaged
			case "delegated":
				request.Delegated = true
			}
			request.Records = append(request.Records, record)
			checkValue(t, persistentWire(t, route, request), "input.2.role", "user")
		})
	}
}

func TestPersistentStatelessResponses(t *testing.T) {
	t.Parallel()
	binding := persistentBinding(t, protocol.AuthenticationApiKey)
	deadline := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	const terminal = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"object\":\"response\",\"id\":\"resp\",\"output\":%s}}\n\n"
	first := fmt.Sprintf(`[{"type":"reasoning_deadline","id":"rd_1","deadline":"%s","reason":"activated"},{"type":"current_time_reminder","id":"ctr_1","current_time":"2026-01-01T12:00:00Z"},{"type":"clock_call","id":"clock_1","call_id":"clock"},{"type":"clock_call_output","id":"clock_2","call_id":"clock","output":"2026-01-01T12:05:00Z"},{"type":"reasoning","id":"rs_1","encrypted_content":"opaque","summary":[]},{"type":"message","id":"msg_1","phase":"commentary","role":"assistant","content":[{"type":"output_text","text":"Checking.","annotations":[]}]},{"type":"function_call","id":"fc_1","name":"read","call_id":"tool_1","arguments":"{\"path\":\"private-input\"}"}]`, deadline)
	second := `[{"type":"function_call","id":"fc_2","name":"read","call_id":"tool_2","arguments":"{}"}]`
	server := serverFixture(t, fmt.Sprintf(terminal, first), fmt.Sprintf(terminal, second), string(fixture(t, "responses-text.sse")))
	client, err := newSDK(t.Context(), transportConfig{Kind: "responses", Endpoint: server.URL + "/v1", Model: binding.Config.Model, Key: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	request := persistentRequestFixture(binding)
	request.Records = append(request.Records, directiveFixture(binding.Turn, "Finish on completion."))
	for step := 0; step < 3; step++ {
		call, err := BuildVisibleProjectedCall(binding, request)
		if err != nil {
			t.Fatal(err)
		}
		if step > 0 && persistentRejected(call, &fantasy.ProviderError{StatusCode: 400, ResponseBody: []byte(`{"error":{"code":"unsupported_parameter","param":"reasoning.experimental.persistent"}}`)}) {
			t.Fatal("an API continuation was allowed to change its reasoning mode after rejection")
		}
		var replay *canonical.PersistentReplay
		var result canonical.Record
		assistant := canonical.NewMessage(canonical.Assistant)
		for _, part := range collect(t, client, call) {
			block := canonical.Block{Index: uint64(len(assistant.Content))}
			switch part.Type {
			case fantasy.StreamPartTypeReasoningEnd:
				block.Kind, block.Data = "thinking", &canonical.Thinking{}
				if err := ApplyStreamMetadata(&block, part); err != nil {
					t.Fatal(err)
				}
			case fantasy.StreamPartTypeTextDelta:
				block = canonical.Text(block.Index, part.Delta)
			case fantasy.StreamPartTypeToolCall:
				block.Kind, block.Data = "tool_request", &canonical.ToolRequest{ID: part.ID, Name: part.ToolCallName, Arguments: json.RawMessage(part.ToolCallInput)}
				reply := canonical.NewMessage(canonical.User, canonical.Block{Kind: "tool_response", Data: &canonical.ToolResponse{ID: part.ID, Name: part.ToolCallName, Status: canonical.ToolSuccess, Result: canonical.Payload{Value: json.RawMessage(`"ok"`)}}})
				result = canonical.NewRecord(binding.Turn, "message", reply, time.Time{})
			case fantasy.StreamPartTypeFinish:
				replay = StreamPersistent(part)
				continue
			default:
				continue
			}
			assistant.Content = append(assistant.Content, block)
		}
		if replay == nil || replay.Deadline != deadline || bytes.Contains(replay.Output, []byte("private-input")) ||
			bytes.Contains(replay.Output, []byte("opaque")) || bytes.Contains(replay.Output, []byte("Checking.")) {
			t.Fatalf("step %d did not retain a scoped, safe response: %+v", step, replay)
		}
		if step == 2 {
			break
		}
		assistant.PartCount = uint64(len(assistant.Content))
		record := canonical.NewRecord(binding.Turn, "message", assistant, time.Time{})
		record.Metadata.Runtime = &canonical.Runtime{AgentVisible: true, Inference: &canonical.Inference{Provider: "sailry:" + binding.Provider.ID.String(), RequestedModel: binding.Config.Model, Persistent: replay}}
		request.Records = append(request.Records, record, result)
		raw, err := json.Marshal(request.Records)
		if err != nil {
			t.Fatal(err)
		}
		request.Records = nil
		if err := json.Unmarshal(raw, &request.Records); err != nil {
			t.Fatal(err)
		}
	}
	captured := server.captured()
	if len(captured) != 3 {
		t.Fatalf("got %d requests", len(captured))
	}
	for i, wire := range captured {
		checkValue(t, wire.Body, "prompt_cache_key", binding.Session.String())
		checkValue(t, wire.Body, "reasoning.effort", nil)
		checkValue(t, wire.Body, "reasoning.experimental.persistent.deadline", "24h")
		checkValue(t, wire.Body, "instructions", nil)
		checkValue(t, wire.Body, "input.0.role", "developer")
		checkValue(t, wire.Body, "input.0.content.0.text", request.System)
		checkValue(t, wire.Body, "input.1.role", "user")
		checkValue(t, wire.Body, "input.2.role", "developer")
		checkValue(t, wire.Body, "tools.1", map[string]any{"type": "clock"})
		checkValue(t, wire.Body, "store", false)
		checkValue(t, wire.Body, "include", []any{"reasoning.encrypted_content"})
		checkValue(t, wire.Body, "service_tier", "priority")
		if i == 0 {
			continue
		}
		var output []any
		if err := json.Unmarshal([]byte([]string{first, second}[i-1]), &output); err != nil {
			t.Fatal(err)
		}
		want := append(slices.Clone(wireArray(captured[i-1].Body["input"])), output...)
		input := wireArray(wire.Body["input"])
		if len(input) != len(want)+1 || !reflect.DeepEqual(input[:len(want)], want) {
			t.Fatalf("step %d did not replay the preceding input and all output items: %v", i, input)
		}
		checkValue(t, input[len(want)], "type", "function_call_output")
		checkValue(t, input[len(want)], "call_id", fmt.Sprintf("tool_%d", i))
	}
	for _, change := range []string{"normal", "delegated", "fork", "rotated credential", "edited", "system guidance", "tool schema", "private argument omitted", "assistant edited", "encrypted content edited", "compaction"} {
		t.Run(change, func(t *testing.T) {
			copy := request
			copy.Records = slices.Clone(request.Records)
			route := binding
			switch change {
			case "normal":
				copy.Persistent = ""
			case "delegated":
				copy.Delegated = true
			case "fork":
				route.Session = protocol.NewSessionID()
			case "rotated credential":
				key := protocol.NewSecret("different-fixture-key")
				route.Secret = &key
			case "edited":
				copy.Records[0] = canonical.NewRecord(binding.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Changed")), time.Time{})
			case "system guidance":
				copy.System += " Use the updated policy."
			case "tool schema":
				copy.Tools = slices.Clone(request.Tools)
				copy.Tools[0].Description = "Different"
			case "private argument omitted", "assistant edited", "encrypted content edited":
				raw, _ := json.Marshal(copy.Records)
				copy.Records = nil
				remove := map[string]string{"private argument omitted": "private-input", "assistant edited": "Checking.", "encrypted content edited": "opaque"}
				if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), remove[change], "redacted")), &copy.Records); err != nil {
					t.Fatal(err)
				}
			case "compaction":
				copy.Records = []canonical.Record{canonical.NewRecord(binding.Turn, "compaction", canonical.Compaction{}, time.Time{})}
			}
			wire := persistentWire(t, route, copy)
			checkValue(t, wire, "reasoning.effort", "high")
			checkValue(t, wire, "reasoning.experimental", nil)
			checkValue(t, wire, "tools.1", nil)
			raw, _ := json.Marshal(wire)
			if bytes.Contains(raw, []byte("reasoning_deadline")) || bytes.Contains(raw, []byte("opaque")) {
				t.Fatal("replay escaped its original request")
			}
		})
	}
}

func TestPersistentExplicitCacheReplay(t *testing.T) {
	t.Parallel()
	binding := persistentBinding(t, protocol.AuthenticationApiKey)
	request := persistentRequestFixture(binding)
	call, err := BuildCall(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	config := transportConfig{Kind: "responses", Model: binding.Config.Model, JSON: map[string]any{"prompt_cache_options": json.RawMessage(`{"mode":"explicit"}`)}}
	first, err := requestJSON(config, call)
	if err != nil {
		t.Fatal(err)
	}
	checkValue(t, first, "input.0.content.0.prompt_cache_breakpoint.mode", "explicit")
	checkValue(t, first, "input.1.content.0.prompt_cache_breakpoint.mode", "explicit")
	p := persistentOptions(call)
	receipt := p.capture(first)
	if receipt == nil || receipt.Count != 2 {
		t.Fatal("missing persistent input")
	}
	p.Count, p.Prefix = receipt.Count, receipt.Prefix
	next, err := requestJSON(config, call)
	if err != nil {
		t.Fatal(err)
	}
	if !hasPersistentClock(next) || !reflect.DeepEqual(first["input"], next["input"]) {
		t.Fatal("cache markers changed the validated prefix")
	}
}

func TestPersistentDeadline(t *testing.T) {
	t.Parallel()
	binding := persistentBinding(t, protocol.AuthenticationApiKey)
	call, err := BuildCall(binding, persistentRequestFixture(binding))
	if err != nil {
		t.Fatal(err)
	}
	server := serverFixture(t, "data: "+`{"type":"response.incomplete","response":{"status":"incomplete","id":"resp","output":[],"incomplete_details":{"reason":"reasoning_deadline_exceeded"}}}`+"\n\n")
	client, err := newSDK(t.Context(), transportConfig{Kind: "responses", Endpoint: server.URL + "/v1", Model: binding.Config.Model, Key: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := client.Stream(t.Context(), call)
	if err != nil {
		t.Fatal(err)
	}
	var terminal error
	for part := range stream {
		if part.Type == fantasy.StreamPartTypeError {
			terminal = part.Error
		}
		if part.Type == fantasy.StreamPartTypeFinish {
			t.Fatal("an expired response was marked successful")
		}
	}
	if terminal == nil || Classify(terminal).Kind != InvalidRequest || Classify(terminal).Retryable() {
		t.Fatalf("an expired turn can be retried: %v", terminal)
	}
	persistentOptions(call).Deadline = "2025-12-01T00:00:00Z"
	if _, err := client.Stream(t.Context(), call); err == nil || Classify(err).Kind != InvalidRequest || Classify(err).Retryable() {
		t.Fatalf("an expired continuation was allowed: %v", err)
	}
	if len(server.captured()) != 1 {
		t.Fatal("contacted the provider after the existing deadline")
	}
}

func TestPersistentMissingTimingDiscardsEncryption(t *testing.T) {
	t.Parallel()
	binding := persistentBinding(t, protocol.AuthenticationApiKey)
	call, err := BuildCall(binding, persistentRequestFixture(binding))
	if err != nil {
		t.Fatal(err)
	}
	const opaque = `{"type":"reasoning","id":"rs_1","encrypted_content":"opaque","summary":[]}`
	response := fmt.Sprintf("data: "+`{"type":"response.output_item.done","output_index":0,"item":%s}`+"\n\ndata: "+`{"type":"response.completed","response":{"status":"completed","id":"resp","output":[%s,{"type":"message","role":"assistant","id":"m_1","content":[{"type":"output_text","text":"Done"}]}]}}`+"\n\n", opaque, opaque)
	server := serverFixture(t, response)
	client, err := newSDK(t.Context(), transportConfig{Kind: "responses", Endpoint: server.URL + "/v1", Model: binding.Config.Model, Key: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	var answer string
	for _, part := range collect(t, client, call) {
		if part.Type == fantasy.StreamPartTypeReasoningEnd || StreamPersistent(part) != nil {
			t.Fatal("an unbound encrypted response survived the downgrade")
		}
		if part.Type == fantasy.StreamPartTypeTextDelta {
			answer += part.Delta
		}
	}
	if answer != "Done" {
		t.Fatal("lost the ordinary answer when the deadline was missing")
	}
}

func TestPersistentIncompleteReplay(t *testing.T) {
	t.Parallel()
	const cutoff = "2026-12-08T14:00:00Z"
	for _, test := range []struct {
		name     string
		deadline string
		item     map[string]any
	}{
		{"no timing item", "", map[string]any{"type": "function_call", "arguments": "{}"}},
		{"missing encrypted content", cutoff, map[string]any{"type": "reasoning"}},
		{"invalid cutoff", cutoff, map[string]any{"type": "reasoning_deadline", "deadline": "invalid"}},
		{"non-assistant output", cutoff, map[string]any{"type": "message", "role": "user"}},
		{"unsupported item", cutoff, map[string]any{"type": "unknown"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			replay := &canonical.PersistentReplay{Deadline: test.deadline, Prefix: "fixture"}
			if capturePersistentOutput(replay, []any{test.item}) || len(replay.Output) != 0 {
				t.Fatal("incomplete history can be replayed")
			}
		})
	}
}

func TestPersistentEnvelopeCannotAddContent(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`[{"type":"configuration_update"}]`,
		`[{"type":"message","role":"user","content":[]}]`,
		`[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"stale"}]}]`,
		`[{"type":"reasoning","encrypted_content":"stale"}]`,
		`[{"type":"function_call","call_id":"stale","arguments":"{}"}]`,
	} {
		request := persistentRequest{Outputs: map[int]persistentOutput{0: {items: json.RawMessage(raw)}}}
		if got := request.appendMessage([]any{}, 0, nil); got != nil {
			t.Errorf("reconstructed content missing from the authorized projection: %s", raw)
		}
	}
}

func TestPersistentFirstRequestRejection(t *testing.T) {
	t.Parallel()
	const apiKey = protocol.AuthenticationApiKey
	const oauth = protocol.AuthenticationChatGptOAuth
	const param = "reasoning.experimental.persistent"
	for _, test := range []struct {
		name     string
		auth     protocol.Authentication
		status   int
		code     string
		field    string
		fallback bool
	}{
		{"public setting", apiKey, 400, "unsupported_parameter", param, true},
		{"public clock", apiKey, 422, "unsupported_value", "tools[1].type", true},
		{"OAuth effort", oauth, 400, "unsupported_value", "reasoning.effort", true},
		{"ordinary tool", apiKey, 400, "unsupported_value", "tools[0].type", false},
		{"ambiguous", apiKey, 400, "", param, false},
		{"unrelated", apiKey, 400, "unknown_parameter", "temperature", false},
		{"other protocol", oauth, 400, "unsupported_parameter", param, false},
		{"authentication", apiKey, 401, "unsupported_parameter", param, false},
		{"quota", apiKey, 400, "insufficient_quota", param, false},
		{"timeout", apiKey, 504, "unsupported_parameter", param, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding := persistentBinding(t, test.auth)
			request := persistentRequestFixture(binding)
			call, err := BuildCall(binding, request)
			if err != nil {
				t.Fatal(err)
			}
			request.Persistent = ""
			ordinary, err := BuildCall(binding, request)
			if err != nil {
				t.Fatal(err)
			}
			var bodies [][]byte
			transport := pluginRoundTripper(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				bodies = append(bodies, raw)
				status, mediaType, body := http.StatusOK, "text/event-stream", string(fixture(t, "responses-text.sse"))
				if len(bodies) == 1 {
					status, mediaType = test.status, "application/json"
					body = fmt.Sprintf(`{"error":{"type":"invalid_request_error","code":%q,"param":%q,"message":"Unsupported persistent reasoning"}}`, test.code, test.field)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {mediaType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			language, _ := requestObservationModel(t, "responses", transport)
			sdk := language.(*sdkModel)
			sdk.config.Model = binding.Config.Model
			var attempts []Attempt
			err = Run(t.Context(), language, call, Main, &policyClock{}, func(a Attempt) error {
				attempts = append(attempts, a)
				return nil
			}, nil, nil)
			if err != nil || len(bodies) != 2 || len(attempts) != 2 || attempts[0].PersistentFallback != test.fallback || attempts[1].PersistentFallback {
				t.Fatalf("unexpected retry count or route: %d, %+v, %v", len(bodies), attempts, err)
			}
			encode := func(c fantasy.Call) []byte {
				body, err := requestJSON(sdk.config, c)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := sourceRequestBytes(sdk.config, c, body)
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			if !bytes.Equal(bodies[0], encode(call)) || bytes.Equal(bodies[0], encode(ordinary)) {
				t.Fatal("the rejection mutated the original call")
			}
			want := bodies[0]
			if test.fallback {
				want = encode(ordinary)
			}
			if !bytes.Equal(bodies[1], want) {
				t.Fatal("retry did not restore the correct model settings")
			}
		})
	}
}
