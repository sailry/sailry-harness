package node

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Over 1 s: the Node fixture installs its bundled packages.
func TestProviderSignOutAfterRotatingRefresh(t *testing.T) {
	t.Parallel()
	n := nodeFixture(t)
	defer store.UseEphemeralProviderGrantKey(n.ID())()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	source := t.TempDir()
	manifest := `{"$schema":"` + plugins.ManifestSchema + `","name":"sign-out-fixture","version":"0.1.0","extensions":{"dev.sailry.platform":{
        "api_version":"v1","actions":["models.provide","models.authenticate","http.request"],
        "model_providers":[{"id":"sample","name":"Sample","routes":[{"protocol":"openai-responses","endpoint":"https://auth.example.test/v1"}],"auth":{"kind":"plugin","data":{"flow":"member"}}}],
        "model_auth":[{"id":"member","display":{"label":"Member"},"client":{"client_id":"sample-client"},
        "flow":{"kind":"pkce","authorize":"https://auth.example.test/authorize","redirect":"loopback","token":{"url":"https://auth.example.test/token"}},
        "token":{"access":"/access_token","refresh":"/refresh_token","expires_in":"/expires_in"},
        "refresh":{"request":{"url":"https://auth.example.test/token","body":{"kind":"form","fields":{"client_id":"{client_id}","grant_type":"refresh_token","refresh_token":"{refresh}"}}},"token":{"access":"/access_token","refresh":"/refresh_token","expires_in":"/expires_in"}},
        "revocation_endpoint":"https://auth.example.test/revoke"}]}}}`
	if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := n.plugins.manager.Install(ctx, source, "", "sign-out-fixture")
	if err != nil || len(info.Issues) != 0 {
		t.Fatalf("fixture install %v, %+v", err, info.Issues)
	}
	if err = n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		_, err := store.InstallPlugin(ctx, db, info, 0, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p := protocol.DefaultConversationProvider()
	p.Name, p.ID, p.Enabled = "Sample", protocol.NewProviderID(), true
	p.Api, p.Authentication, p.Endpoint = protocol.ConversationModelApiResponses, protocol.AuthenticationPlugin, "https://auth.example.test/v1"
	p.Preset = &protocol.ConversationPresetsPresetRef{ID: "sample", Source: protocol.ConversationPresetsSource{Kind: "package", Data: protocol.ConversationPresetsSourcePackagePayload{Name: info.Summary.Name}}}
	p = commandFixture(t, n, protocol.Command{Kind: "put_provider", Data: protocol.CommandPutProviderPayload{Provider: p}}).Data.(protocol.ConversationProvider)
	current := func() protocol.ConversationProvider {
		t.Helper()
		for _, provider := range snapshotFixture(t, n).Providers {
			if provider.ID == p.ID {
				return provider
			}
		}
		t.Fatal("sign-out removed the provider")
		return protocol.ConversationProvider{}
	}
	login := func() {
		t.Helper()
		if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			capture, err := store.CaptureProviderLogin(ctx, db, p.ID, p.Revision, protocol.NewRequestID())
			if err != nil {
				return err
			}
			grant := providers.AccountGrant{Kind: protocol.AuthenticationPlugin, Record: &providers.AccountRecord{Target: capture.Target,
				Issued: authorization.Issued{Access: "access-a", Refresh: new("refresh-a"), IssuedAtMs: new(uint64(time.Now().Add(-time.Hour).UnixMilli())), ExpiresAtMs: new(uint64(time.Now().UnixMilli()))}}}
			_, err = store.CompleteProviderLogin(ctx, db, n.ID(), capture, grant)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		p = current()
	}
	var requests, revocations atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	n.modules.ProviderTransport = func(name, digest, turn string, base http.RoundTripper) http.RoundTripper {
		if name != info.Summary.Name || digest != info.Summary.Digest || turn != "" {
			t.Error("incorrect package capture")
		}
		return accountHTTP(func(req *http.Request) (*http.Response, error) {
			if req.URL.Scheme != "https" || req.URL.Host != "auth.example.test" || req.Method != "POST" || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || req.ParseForm() != nil || req.PostForm.Get("client_id") != "sample-client" || req.Header.Get("Authorization") != "" || req.URL.RawQuery != "" {
				t.Error("invalid OAuth form or endpoint")
			}
			status, body, headers := 200, "", http.Header{}
			switch req.URL.Path {
			case "/token":
				if req.PostForm.Get("refresh_token") != "refresh-a" {
					t.Error("missing initial refresh token")
				}
				if requests.Add(1) == 1 {
					close(started)
					select {
					case <-release:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
					body = `{"access_token":"access-b","refresh_token":"rotated+/=","expires_in":3600}`
				} else {
					status, body = 400, `{"error":"invalid_grant"}`
				}
			case "/revoke":
				if len(req.PostForm) != 2 || req.PostForm.Get("token") != "rotated+/=" {
					t.Error("did not send the rotated refresh token")
				}
				if revocations.Add(1) == 1 {
					status, body = 307, "private endpoint response"
					headers.Set("Location", "https://other.example.test/not-allowed")
				}
			default:
				t.Error("unexpected OAuth request")
			}
			return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
	}
	login()
	done := make(chan error, 1)
	go func() { done <- n.renewProviderCredential(ctx, p, *p.Credential, false) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("refresh did not start: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	update := p
	update.Credential = nil
	command := protocol.Command{Kind: "put_provider", Data: protocol.CommandPutProviderPayload{Provider: update, ExpectedRevision: p.Revision, DisconnectCredential: &p.Credential.ID}}
	admission, err := n.Dispatch(ctx, n.ID(), protocol.NewRequest(n.ID(), command))
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	first := <-admission.Completion
	if first.Fault == nil || strings.Contains(first.Fault.Message, "private") || revocations.Load() != 1 || current().Credential == nil {
		t.Fatalf("redirect was not refused safely: %v", first.Fault)
	}
	commandFixture(t, n, command)
	p = current()
	if p.Credential != nil || revocations.Load() != 2 {
		t.Fatal("account remained connected after successful revocation")
	}
	if stale := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), command)); stale.Fault == nil || revocations.Load() != 2 {
		t.Fatal("stale request replayed revocation")
	}
	login()
	if err := n.renewProviderCredential(ctx, p, *p.Credential, false); err == nil || current().Credential != nil || revocations.Load() != 2 {
		t.Fatal("invalid_grant should require a fresh sign-in")
	}
}
