package model

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestResponsesTurnRouteOnWire(t *testing.T) {
	response := string(fixture(t, "responses-text.sse"))
	requests := make(chan http.Header, 12)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		var body struct {
			Key string `json:"prompt_cache_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/v1/responses" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		headers := r.Header.Clone()
		headers.Set("Fixture-Cache-Key", body.Key)
		requests <- headers
		w.Header().Set("Content-Type", "text/event-stream")
		value := "first-route"
		if r.Header.Get("X-Codex-Turn-State") != "" {
			value = "later-route"
		}
		w.Header().Set("X-Codex-Turn-State", value)
		fmt.Fprint(w, response)
	}))
	defer server.Close()
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Api, provider.Enabled = protocol.NewProviderID(), protocol.ConversationModelApiResponses, true
	provider.Authentication, provider.Endpoint = protocol.AuthenticationApiKey, server.URL+"/v1"
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model = provider.ID, "gpt-6.3-astra"
	key := protocol.NewSecret("fixture-key")
	b := Binding{Provider: provider, Config: config, Secret: &key, Session: protocol.NewSessionID(), Turn: protocol.NewTurnID()}
	check := func(binding Binding, want ...string) {
		t.Helper()
		language, err := New(t.Context(), binding)
		if err != nil {
			t.Fatal(err)
		}
		for i, expected := range want {
			call, err := BuildCall(binding, Request{System: systemText})
			if err != nil {
				t.Fatal(err)
			}
			collect(t, language, call)
			header := <-requests
			var key, id string
			if binding.Session != (protocol.SessionID{}) {
				key = binding.Session.String()
				if binding.Turn != (protocol.TurnID{}) {
					id = key
				}
			}
			if header.Get("Fixture-Cache-Key") != key || header.Get("Session-Id") != id || header.Get("Thread-Id") != id {
				t.Error("unexpected Responses identity")
			}
			if header.Get("X-Codex-Turn-State") != expected {
				t.Errorf("wrong route at step %d", i)
			}
			if binding.Session != (protocol.SessionID{}) && (header.Get("X-Session-Affinity") != binding.Session.String() || header.Get("X-Session-Id") != binding.Session.String()) {
				t.Fatal("lost compatible gateway headers")
			}
		}
	}
	check(b, "", "first-route", "first-route")
	renewed := protocol.NewSecret("renewed-fixture-key")
	b.Secret = &renewed
	check(b, "")
	b.Turn = protocol.NewTurnID()
	check(b, "", "first-route")
	b.Session = protocol.NewSessionID()
	check(b, "", "first-route")
	b.Turn = protocol.TurnID{}
	check(b, "", "")
	b.Session = protocol.SessionID{}
	check(b, "", "")
}

func TestResponsesRouteIsolation(t *testing.T) {
	b := Binding{Provider: protocol.DefaultConversationProvider(), Config: protocol.DefaultSessionConfig(), Session: protocol.NewSessionID(), Turn: protocol.NewTurnID()}
	b.Provider.Api, b.Provider.Authentication = protocol.ConversationModelApiResponses, protocol.AuthenticationApiKey
	b.Config.Model = "gpt-6.3-astra"
	m := &sdkModel{config: transportConfig{responsesScope: responsesScope(b)}}
	for _, invalid := range [][]string{{""}, {"bad\nvalue"}, {"one", "two"}, {strings.Repeat("x", 4097)}} {
		m.rememberResponsesRoute(http.Header{responsesTurnHeader: invalid})
	}
	if m.turnRoute.Load() != nil {
		t.Fatal("invalid header retained")
	}
	m.rememberResponsesRoute(http.Header{responsesTurnHeader: {"route"}})
	for _, mutate := range []func(*Binding){
		func(b *Binding) { b.Turn = protocol.NewTurnID() },
		func(b *Binding) { b.Provider.ID = protocol.NewProviderID() },
		func(b *Binding) { b.Session = protocol.NewSessionID() },
	} {
		other := b
		mutate(&other)
		call, err := BuildCall(other, Request{System: systemText})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/responses", nil)
		if m.prepareResponsesRoute(r, call) || r.Header.Get(responsesTurnHeader) != "" {
			t.Fatal("mixed request scopes")
		}
	}
	call, err := BuildCall(b, Request{System: systemText})
	if err != nil {
		t.Fatal(err)
	}
	for _, override := range []string{"Session-Id", "Thread-Id", "X-Session-Affinity", responsesTurnHeader} {
		r := httptest.NewRequest(http.MethodPost, "/responses", nil)
		r.Header.Set(override, "custom")
		if m.prepareResponsesRoute(r, call) || r.Header.Get(override) != "custom" || r.Header.Get(responsesTurnHeader) == "route" {
			t.Fatal("overrode configured route", override)
		}
	}
}
