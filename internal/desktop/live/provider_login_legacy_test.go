package live

import (
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLegacyProviderLoginCallback(t *testing.T) {
	reserved, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(reserved.Addr().(*net.TCPAddr).Port)
	if err := reserved.Close(); err != nil {
		t.Fatal(err)
	}
	hosts := []string{"127.0.0.1"}
	if v6, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port)); err == nil {
		v6.Close()
		hosts = append(hosts, "[::1]")
	}
	target := fmt.Sprintf("localhost:%d", port)
	redirect := "http://" + target + "/auth/callback"
	callback := &protocol.PluginModelAuthCallback{Path: "/auth/callback", Port: &port, RedirectUri: &redirect, Manual: true, AllowLocalhost: true}
	entry := protocol.DefaultConversationPresetsEntry()
	entry.Source.Kind = "builtin"
	entry.Preset.ID = "current-login"
	entry.Preset.Auth = protocol.ConversationPresetsAuth{Kind: "builtin", Data: protocol.ConversationPresetsAuthBuiltinPayload{Authentication: protocol.AuthenticationChatGptOAuth}}
	entry.Preset.Routes = []protocol.ConversationPresetsRoute{{Protocol: protocol.ConversationPresetsProtocolOpenAiResponses}}
	entry.Login = &protocol.PluginModelAuthPresentation{Kind: "script", Data: protocol.PluginModelAuthPresentationScriptPayload{Callback: callback}}
	listing := protocol.DefaultConversationPresetsListing()
	listing.Entries = []protocol.ConversationPresetsEntry{entry}
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Authentication, provider.Preset = protocol.ProviderID{1}, protocol.AuthenticationChatGptOAuth, nil
	provider.Name, provider.Revision, provider.Enabled = "Saved account", 1, true
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Providers = protocol.NodeID{1}, []protocol.ConversationProvider{provider}
	transport := &conversationTestTransport{snapshot: snapshot}
	started := make(chan *string, 8)
	transport.handle = func(request protocol.Request) (link.Response, bool) {
		switch request.Command.Kind {
		case "list_channel_presets":
			return link.Response{Output: protocol.Output{Kind: "channel_presets", Data: listing}}, true
		case "begin_provider_login":
			input, _ := detail[protocol.CommandBeginProviderLoginPayload](request.Command.Data)
			started <- input.Redirect
			return link.Response{Output: protocol.Output{Kind: "provider_login", Data: protocol.ConversationLoginAttempt{ID: request.ID, Provider: provider.ID}}}, true
		}
		return link.Response{}, false
	}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, settle := mountSettingsPageFixture(t, controller, desktop.Harness())
	settle()
	// Starting from a waiting conversation must work before settings is opened.
	r.initProviders()
	for i := range 4 {
		r.beginProviderLogin(provider.ID.String())
		settle()
		select {
		case got := <-started:
			if got == nil || *got != redirect {
				t.Fatalf("attempt %d did not start with the declared callback: %v", i, got)
			}
		default:
			t.Fatalf("attempt %d did not start", i)
		}
		browser := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
		for j, host := range hosts {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("http://%s:%d/auth/callback?state=fixture&code=example", host, port), nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = target
			want := http.StatusOK
			if j != i%len(hosts) {
				req.Host = "wrong.example"
				want = http.StatusBadRequest
			}
			resp, err := browser.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != want {
				t.Fatalf("%s returned %d, want %d", host, resp.StatusCode, want)
			}
		}
	}
	provider.Preset = &protocol.ConversationPresetsPresetRef{Source: entry.Source, ID: "obsolete"}
	if got, ok := r.loginEntry(provider); !ok || got.Preset.ID != entry.Preset.ID {
		t.Fatal("stale preset did not resolve by authentication")
	}
	provider.Authentication = protocol.AuthenticationChatGpt
	if _, ok := r.loginEntry(provider); ok {
		t.Fatal("different sign-in flow inherited the callback")
	}
	provider.Authentication = protocol.AuthenticationChatGptOAuth
	other := entry
	other.LoginWarning = &protocol.PluginModelAuthWarning{Text: "Different warning"}
	r.providerPresets["other"] = other
	if _, ok := r.loginEntry(provider); ok {
		t.Fatal("ambiguous sign-in warning was ignored")
	}
}
