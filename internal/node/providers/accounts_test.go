package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return fn(request) }

func TestUncertainRenewalPreservesIssuedAccessUntilExpiry(t *testing.T) {
	t.Parallel()
	for _, pending := range []bool{false, true} {
		grant := AccountGrant{Kind: protocol.AuthenticationClaudeOAuth, Access: "still-valid", RenewalPending: pending, RenewalUncertain: !pending,
			ExpiresAtMs: uint64(time.Now().Add(time.Hour).UnixMilli())}
		decode := func() error {
			body, err := json.Marshal(grant)
			if err != nil {
				return err
			}
			secret := protocol.NewSecret(string(body))
			_, err = DecodeAccount(&secret, grant.Kind)
			return err
		}
		if err := decode(); err != nil {
			t.Fatalf("early renewal invalidated existing access: %v", err)
		}
		grant.ExpiresAtMs = 1
		var failure *protocol.Fault
		if err := decode(); !errors.As(err, &failure) || failure.Code != protocol.ErrorCodeOutcomeUnknown {
			t.Fatalf("unsettled expired renewal was accepted: %v", err)
		}
	}
}

func TestAccountCatalogAndAuthorization(t *testing.T) {
	t.Parallel()
	t.Run("request identities and destination confinement", func(t *testing.T) {
		provider := protocol.DefaultConversationProvider()
		provider.ID, provider.Api = protocol.NewProviderID(), protocol.ConversationModelApiResponses
		provider.Authentication, provider.Endpoint = protocol.AuthenticationChatGptOAuth, "https://chatgpt.com/backend-api/codex"
		version, account := "0.161.0", "workspace"
		provider.Oauth = &protocol.ConversationOauthOptions{Kind: "chat_gpt_oauth", Data: protocol.ConversationOauthOptionsChatGptOAuthPayload{CatalogVersion: &version, UserAgent: "CapturedAgent/1"}}
		grant := AccountGrant{Kind: provider.Authentication, Access: "private-access", Refresh: "private-refresh", IDToken: "private-identity", Subject: "subject", AccountID: &account, ExpiresAtMs: uint64(time.Now().Add(time.Hour).UnixMilli())}
		secret := func() *protocol.Secret {
			body, err := json.Marshal(grant)
			if err != nil {
				t.Fatal(err)
			}
			value := protocol.NewSecret(string(body))
			return &value
		}
		request, err := accountDiscoveryRequest(t.Context(), provider, secret())
		if err != nil {
			t.Fatal(err)
		}
		if request.URL.String() != "https://chatgpt.com/backend-api/codex/models?client_version=0.161.0" ||
			request.Header.Get("Authorization") != "Bearer private-access" || request.Header.Get("chatgpt-account-id") != account ||
			request.Header.Get("originator") != "codex_cli_rs" || request.Header.Get("version") != version || request.Header.Get("User-Agent") != "CapturedAgent/1" {
			t.Fatalf("incorrect Codex discovery identity: %s", request.URL)
		}
		for _, savedVersion := range []*string{nil, new(LegacyCatalogVersion)} {
			provider.Oauth.Data = protocol.ConversationOauthOptionsChatGptOAuthPayload{CatalogVersion: savedVersion, UserAgent: "CapturedAgent/1"}
			request, err = accountDiscoveryRequest(t.Context(), provider, secret())
			if err != nil {
				t.Fatal(err)
			}
			if request.URL.Query().Get("client_version") != DefaultCatalogVersion || request.Header.Get("version") != DefaultCatalogVersion {
				t.Fatalf("missing current catalog version for channel options %+v", provider.Oauth.Data)
			}
		}
		provider.Endpoint = "https://other.example.test"
		if _, err := accountDiscoveryRequest(t.Context(), provider, secret()); err == nil {
			t.Fatal("account credential escaped its authorized endpoint")
		}
		grant.Kind, grant.ClientID, grant.Scopes = protocol.AuthenticationChatGpt, "oaiapp_fixture", []string{"resource.invoke", "chatgpt.tokens.use.direct"}
		provider.Authentication, provider.Endpoint = grant.Kind, "https://api.openai.com/v1"
		provider.Oauth = &protocol.ConversationOauthOptions{Kind: "chat_gpt", Data: protocol.ConversationOauthOptionsChatGptPayload{CatalogVersion: &version, UserAgent: "CapturedAgent/1"}}
		request, err = accountDiscoveryRequest(t.Context(), provider, secret())
		if err != nil || request.URL.String() != "https://api.openai.com/v1/models" {
			t.Fatalf("incorrect ChatGPT discovery identity: %v", err)
		}
		for _, header := range []string{"chatgpt-account-id", "originator", "version"} {
			if request.Header.Get(header) != "" {
				t.Fatalf("ChatGPT discovery inherited %s", header)
			}
		}
		grant.Scopes = nil
		if _, _, err := AccountHeaders(provider, secret()); err == nil {
			t.Fatal("ChatGPT model use ignored its plan scopes")
		}
		if _, _, err := AccountResourceHeaders(provider, secret(), "https://chatgpt.com/backend-api/accounts/check/v4-2023-04-27"); err != nil {
			t.Fatalf("account resource incorrectly required generation scopes: %v", err)
		}
		if _, _, err := AccountResourceHeaders(provider, secret(), "https://other.example.test/status"); err == nil {
			t.Fatal("account resource escaped its declared origin")
		}
		// A cancelled paged discovery reports cancellation; no request leaves the process.
		grant.Kind, grant.Scopes = protocol.AuthenticationClaudeOAuth, []string{"user:inference"}
		provider.Authentication, provider.Api, provider.Endpoint, provider.Oauth = grant.Kind, protocol.ConversationModelApiAnthropic, "https://api.anthropic.com", nil
		var seenClaude *http.Request
		claudeClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			seenClaude = request.Clone(request.Context())
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"data":[{"id":"claude-opus-4-8","display_name":"Claude Opus 4.8"}],"has_more":false}`)),
			}, nil
		})}
		discovered, err := discover(t.Context(), provider, secret(), claudeClient)
		if err != nil || len(discovered.Models) != 1 || discovered.Models[0].ID != "claude-opus-4-8" {
			t.Fatalf("Claude OAuth discovery = %+v, err=%v", discovered, err)
		}
		if seenClaude == nil || seenClaude.URL.String() != "https://api.anthropic.com/v1/models?limit=100" ||
			seenClaude.Header.Get("Authorization") != "Bearer private-access" ||
			seenClaude.Header.Get("User-Agent") != DefaultClaudeAgent ||
			seenClaude.Header.Get("anthropic-version") != "2023-06-01" ||
			seenClaude.Header.Get("anthropic-beta") != "oauth-2025-04-20" {
			t.Fatalf("unexpected Claude OAuth discovery request: url=%v headers=%v", seenClaude.URL, seenClaude.Header)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var fault *protocol.Fault
		if _, err := Discover(ctx, provider, secret()); !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeCancelled {
			t.Fatalf("cancelled account discovery=%v", err)
		}
	})
	t.Run("native catalogs retain reported metadata", func(t *testing.T) {
		value := object([]byte(`{"models":[
			{"slug":"z-first","visibility":"list","display_name":"First","context_window":4096,"max_output_tokens":128,"input_modalities":["text","image"],"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"}],"default_reasoning_level":"high","service_tiers":[{"id":"ultrafast"},{"id":"priority"}]},
			{"slug":"hidden","visibility":"hide","context_window":false},
			{"slug":"a-second","visibility":"list","display_name":"Second","supported_reasoning_levels":[{"effort":"future"}],"default_reasoning_level":"future"},
			{"slug":"a-second","visibility":"list","display_name":"Second","supported_reasoning_levels":[{"effort":"future"}],"default_reasoning_level":"future"}
		]}`))
		models, err := parseAccountDiscovery(protocol.AuthenticationChatGptOAuth, protocol.ConversationModelApiResponses, value)
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 2 || models[0].ID != "z-first" || models[1].ID != "a-second" || *models[0].Context != 4096 || *models[0].Output != 128 ||
			!reflect.DeepEqual(*models[0].Capabilities.Efforts, []protocol.Effort{{Kind: "low"}, {Kind: "high"}}) ||
			models[1].Context != nil || models[1].Capabilities.DefaultEffort != nil || len(*models[1].Capabilities.Efforts) != 0 {
			t.Fatalf("native model metadata changed: %#v", models)
		}
		features := models[0].Capabilities.Features
		if len(features) != 1 || len(features[0].Options) != 2 || features[0].Options[0].ID != "fast" || features[0].Options[1].ID != "ultrafast" {
			t.Fatalf("native service tiers changed: %#v", features)
		}
		models, err = parseAccountDiscovery(protocol.AuthenticationChatGpt, protocol.ConversationModelApiResponses, value)
		if err != nil || len(models[0].Capabilities.Features) != 0 {
			t.Fatal("ChatGPT catalog borrowed Codex service tiers")
		}
		copilot := object([]byte(`{"data":[
			{"id":"responses","capabilities":{"type":"chat","limits":{"max_context_window_tokens":8192,"max_prompt_tokens":4096,"max_output_tokens":1024},"supports":{"vision":false,"tool_calls":true,"reasoning_effort":["none","low","high"]}},"supported_endpoints":["/responses"]},
			{"id":"chat","capabilities":{"type":"chat"}},
			{"id":"embedding","capabilities":{"type":"embeddings"},"supported_endpoints":["/responses"]}
		]}`))
		models, err = parseAccountDiscovery(protocol.AuthenticationCopilot, protocol.ConversationModelApiResponses, copilot)
		if err != nil || len(models) != 1 || models[0].ID != "responses" || *models[0].Context != 8192 || !*models[0].Capabilities.Tools || *models[0].Capabilities.Vision {
			t.Fatalf("Copilot endpoint selection changed: %#v, %v", models, err)
		}
		models, err = parseAccountDiscovery(protocol.AuthenticationCopilot, protocol.ConversationModelApiChatCompletions, copilot)
		if err != nil || len(models) != 1 || models[0].ID != "chat" || models[0].Context != nil {
			t.Fatalf("Copilot chat metadata changed: %#v, %v", models, err)
		}
		for _, document := range []string{
			`{"models":[{"slug":"same","display_name":"First","visibility":"list"},{"slug":"same","display_name":"Second","visibility":"list"}]}`,
			`{"models":[{"slug":"bad","display_name":"Bad","visibility":"list","context_window":2,"max_output_tokens":4}]}`,
			`{"models":[{"slug":"bad","display_name":"Bad","visibility":"list","supported_reasoning_levels":[{"effort":"high"},{"effort":"high"}]}]}`,
			`{"models":[{"slug":"bad","display_name":"Bad","visibility":"list","supported_reasoning_levels":[{"effort":"high"}],"default_reasoning_level":"low"}]}`,
			`{"models":[{"slug":"bad","display_name":"Bad","visibility":"list","input_modalities":[false]}]}`,
			`{"models":[{"slug":"bad","visibility":"list"}]}`,
			`{"models":[{"slug":"bad","display_name":"Bad","visibility":"list","service_tiers":[{"id":"priority"},{"id":"priority"}]}]}`,
		} {
			if _, err := parseAccountDiscovery(protocol.AuthenticationChatGptOAuth, protocol.ConversationModelApiResponses, object([]byte(document))); err == nil {
				t.Fatalf("invalid native metadata was accepted: %s", document)
			}
		}
	})
	t.Run("Copilot grants use the GitHub renewal credential", func(t *testing.T) {
		grant := AccountGrant{Kind: protocol.AuthenticationCopilot, Access: "copilot-access", Github: "github-access", ExpiresAtMs: uint64(time.Now().Add(time.Hour).UnixMilli()), Endpoint: "https://api.githubcopilot.com"}
		body, err := json.Marshal(grant)
		if err != nil || authorization.ValidateGrant(body, grant.Kind, time.Now()) != nil {
			t.Fatalf("valid Copilot grant rejected: %v", err)
		}
		grant.Endpoint = "https://githubcopilot.com.evil.test"
		body, _ = json.Marshal(grant)
		if authorization.ValidateGrant(body, grant.Kind, time.Now()) == nil {
			t.Fatal("Copilot grant escaped its service domain")
		}
	})
	t.Run("plugin grant secrets exclude public target routing domains", func(t *testing.T) {
		refresh := "wb-refresh-secret"
		grant := AccountGrant{
			Kind: protocol.AuthenticationPlugin,
			Record: &AccountRecord{
				Target: AccountTarget{
					Endpoint: "https://copilot.tencent.com",
					Declaration: protocol.PluginModelAuthDeclaration{
						Flow: protocol.PluginModelAuthFlow{
							Kind: "polling",
							Data: &protocol.PluginModelAuthFlowPollingPayload{
								Start: protocol.PluginModelAuthEndpoint{Url: "https://www.codebuddy.cn/v2/plugin/auth/state"},
								Token: protocol.PluginModelAuthEndpoint{Url: "https://www.codebuddy.cn/v2/plugin/auth/token"},
							},
						},
					},
				},
				Issued: authorization.Issued{
					Access:  "wb-access-secret",
					Refresh: &refresh,
					Extra: map[string]string{
						"domain":        "copilot.tencent.com",
						"portal":        "www.codebuddy.cn",
						"root_domain":   "codebuddy.cn",
						"origin_url":    "https://copilot.tencent.com",
						"session_token": "wb-opaque-extra-secret",
					},
				},
			},
		}
		got := map[string]bool{}
		for _, secret := range grant.Secrets() {
			got[secret.Expose()] = true
		}
		for _, public := range []string{"copilot.tencent.com", "www.codebuddy.cn", "codebuddy.cn", "https://copilot.tencent.com"} {
			if got[public] {
				t.Fatalf("public routing host %q must not be treated as a private secret", public)
			}
		}
		for _, private := range []string{"wb-access-secret", "wb-refresh-secret", "wb-opaque-extra-secret"} {
			if !got[private] {
				t.Fatalf("private credential %q missing from grant secrets", private)
			}
		}
	})
}

func TestResponseCredentialsSeparateAccountMetadata(t *testing.T) {
	id := "1"
	grant := AccountGrant{
		AccountID: &id,
		Record: &AccountRecord{
			Target: AccountTarget{Fields: map[string]string{"client_id": "plus", "client_secret": "secret", "user_agent": "text"}},
			Issued: authorization.Issued{Access: "access", Extra: map[string]string{"plan": "free", "session_token": "session", "token_type": "Bearer"}},
		},
		Runtime: &protocol.RuntimeCredential{Headers: map[string]protocol.Secret{"X-Api-Key": protocol.NewSecret("key"), "User-Agent": protocol.NewSecret("agent"), "X-Custom": protocol.NewSecret("opaque")}},
	}
	values := func(secrets []protocol.Secret) map[string]bool {
		got := map[string]bool{}
		for _, secret := range secrets {
			got[secret.Expose()] = true
		}
		return got
	}
	if !reflect.DeepEqual(values(grant.ResponseCredentials()), map[string]bool{"access": true, "secret": true, "session": true, "key": true, "opaque": true}) {
		t.Fatal("expected only credentials in model response redaction")
	}
	all := values(grant.Secrets())
	for _, value := range []string{"1", "plus", "text", "free", "agent", "Bearer", "opaque", "access", "secret", "session", "key"} {
		if !all[value] {
			t.Fatal("diagnostics lost grant redaction")
		}
	}
}
