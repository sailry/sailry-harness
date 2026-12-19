package engine

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A new SDK process must be able to continue a synthetic prompt without
// opening a profile, reading history, running tools or inheriting turn state.
func TestResponsesPrefixAcrossProcesses(t *testing.T) {
	fixture, err := os.ReadFile("../model/testdata/responses-text.sse")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var previous []json.RawMessage
	var key, instructions, tools string
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body struct {
			Key          string            `json:"prompt_cache_key"`
			Input        []json.RawMessage `json:"input"`
			Max          int               `json:"max_output_tokens"`
			Model        string            `json:"model"`
			Instructions string            `json:"instructions"`
			Tools        json.RawMessage   `json:"tools"`
			Reasoning    json.RawMessage   `json:"reasoning"`
			Include      []string          `json:"include"`
			Tier         string            `json:"service_tier"`
		}
		if req.Method != "POST" || req.URL.Path != "/v1/responses" || json.NewDecoder(io.LimitReader(req.Body, 1<<17)).Decode(&body) != nil || body.Max != 64 || body.Key == "" || req.Header.Get("Session-Id") != body.Key || req.Header.Get("X-Codex-Turn-State") != "" {
			t.Error("invalid request after process startup")
			w.WriteHeader(400)
			return
		}
		if body.Model != "gpt-5" || len(body.Input) == 0 || !strings.Contains(string(body.Tools), `"set_session_title"`) {
			t.Error("unexpected model, input or title declaration")
		}
		if len(body.Reasoning) != 0 || len(body.Include) != 0 || body.Tier != "" {
			t.Error("unexpected reasoning or service tier in the default process fixture")
		}
		if count > 0 && (instructions != body.Instructions || tools != string(body.Tools)) {
			t.Error("instructions or tools changed between requests")
		}
		instructions, tools = body.Instructions, string(body.Tools)
		if count > 0 && (key != body.Key || len(body.Input) <= len(previous)) {
			t.Error("process lost its prefix or key")
		} else {
			for i, old := range previous {
				if string(old) != string(body.Input[i]) {
					t.Errorf("changed input item %d", i)
					break
				}
			}
		}
		count++
		previous, key = body.Input, body.Key
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Codex-Turn-State", "fixture-turn-only")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()
	runPrefixProcesses(t, server.URL+"/v1")
	mu.Lock()
	defer mu.Unlock()
	if count != 3 {
		t.Fatalf("requests = %d, want 3", count)
	}
}

func runPrefixProcesses(t *testing.T, endpoint string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	session := protocol.NewSessionID().String()
	for _, phase := range []string{"warm", "fresh"} {
		ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestResponsesPrefixWorker$")
		cmd.Env = []string{"PREFIX_TEST_PHASE=" + phase, "PREFIX_TEST_SESSION=" + session, "PREFIX_TEST_URL=" + endpoint}
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("%s worker: %v: %s", phase, err, out)
		}
	}
}

func TestResponsesPrefixWorker(t *testing.T) {
	phase := os.Getenv("PREFIX_TEST_PHASE")
	if flag.Lookup("test.run").Value.String() != "^TestResponsesPrefixWorker$" || phase != "warm" && phase != "fresh" {
		t.Skip("prefix subprocess only")
	}
	session, err := protocol.ParseSessionID(os.Getenv("PREFIX_TEST_SESSION"))
	if err != nil {
		t.Fatal("invalid test session")
	}
	endpoint := os.Getenv("PREFIX_TEST_URL")
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") && !strings.HasPrefix(endpoint, "http://[::1]:") {
		t.Fatal("expected a local test server")
	}
	secret := protocol.NewSecret("fixture")
	p := protocol.DefaultConversationProvider()
	p.ID, p.Name, p.Enabled = protocol.NewProviderID(), "Test", true
	p.Endpoint, p.Api, p.Authentication = endpoint, protocol.ConversationModelApiResponses, protocol.AuthenticationApiKey
	entry := protocol.DefaultConversationModel()
	entry.ID, entry.Tools, entry.Context, entry.Output = "gpt-5", true, 400000, 64
	p.Models = []protocol.ConversationModel{entry}
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Mode, config.Permission = p.ID, entry.ID, protocol.WorkModeCode, protocol.PermissionAsk
	binding, err := model.Capture(p, config, &secret, session)
	if err != nil {
		t.Fatal("invalid test binding")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	var r Runtime
	title := findTool(r.builtins(&execution{inv: &store.AgentInvocation{}}), "set_session_title")
	if title == nil {
		t.Fatal("missing title tool")
	}
	request := model.Request{System: "Stable instructions", Tools: []model.Tool{title.Definition}, MaxOutputTokens: new(int64(64))}
	for i, text := range []string{"First", "Second", "Third"} {
		if i != 0 {
			request.Records = append(request.Records, canonical.NewRecord(binding.Turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Text(0, "OK")), time.Unix(1, 0)))
		}
		binding.Turn = protocol.NewTurnID()
		request.Records = append(request.Records, canonical.NewRecord(binding.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, text)), time.Unix(1, 0)))
		if phase == "warm" && i < 2 || phase == "fresh" && i == 2 {
			lm, err := model.New(ctx, binding)
			if err != nil {
				t.Fatal("client unavailable")
			}
			call, err := model.BuildCall(binding, request)
			if err != nil {
				t.Fatal("cannot build request")
			}
			stream, err := lm.Stream(ctx, call)
			if err != nil {
				t.Fatal("cannot stream response")
			}
			var usage *model.UsageMetadata
			for part := range stream {
				if part.Type == fantasy.StreamPartTypeError {
					t.Fatal("stream failed")
				}
				if part.Type == fantasy.StreamPartTypeToolCall {
					t.Fatal("unexpected tool call")
				}
				if u, ok := part.ProviderMetadata[model.UsageMetadataKey].(*model.UsageMetadata); ok {
					usage = u
				}
			}
			if usage == nil || usage.Input == nil || usage.Output == nil || usage.CacheRead == nil {
				t.Fatal("incomplete provider usage")
			}
			if *usage.CacheRead != 8 {
				t.Fatalf("fixture cached tokens: %d", *usage.CacheRead)
			}
		}
	}
}
