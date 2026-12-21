package node

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The grant is still valid but past the first quarter of its lifetime. The
// usage read must renew it, not merely check that it has not expired.
func usageRenewalFixture(t *testing.T, owner *Node) protocol.ConversationProvider {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"plugin.json": `{"$schema":"` + plugins.ManifestSchema + `","name":"usage-auth-fixture","version":"0.1.0","extensions":{"dev.sailry.platform":{"api_version":"v1","actions":["models.authenticate","credentials.inspect"],"model_auth":[{"id":"claude","authentication":"claude_oauth","display":{"label":"Claude OAuth"},"client":{"client_id":"claude_fixture"},"scopes":["user:inference"],"flow":{"kind":"script","script":{"entry":"dev.sailry.platform/auth.js","resources":[]},"handler":"step","refresh":true,"requests":{"token":{"url":"https://auth.example.test/token","method":"GET"}}}}]}}}`,
		"dev.sailry.platform/auth.js": `export function step(input) {
  if (input.event.kind === "refresh") return {kind:"request",name:"token",fields:{},state:null};
  if (input.event.kind === "response") return {kind:"finish",grant:{kind:"claude_oauth",access:input.event.body.access_token,refresh:"fixture-refresh",expires_at_ms:input.now_ms+3600000,client_id:"claude_fixture",subject:"fixture-subject",scopes:input.context.scopes,renewal_pending:false}};
  return {kind:"reject",code:"invalid_request"};
}`,
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	info, err := owner.plugins.manager.Install(owner.pluginContext(ctx), dir, "", "usage-auth-fixture")
	if err != nil || len(info.Issues) != 0 {
		t.Fatalf("usage auth fixture: %v, %+v", err, info.Issues)
	}
	if err := owner.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		_, err := store.InstallPlugin(ctx, db, info, 0, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Name, provider.Enabled = protocol.NewProviderID(), "Usage fixture", true
	provider.Api, provider.Authentication = protocol.ConversationModelApiAnthropic, protocol.AuthenticationClaudeOAuth
	provider.Endpoint, provider.DefaultModel = "https://api.anthropic.com", "claude-sonnet"
	model := protocol.DefaultConversationModel()
	model.ID, model.Context, model.Output, model.Tools = provider.DefaultModel, 200000, 8000, true
	provider.Models = []protocol.ConversationModel{model}
	provider = commandFixture(t, owner, protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{Provider: provider}}).Data.(protocol.ConversationProvider)
	issued := uint64(time.Now().Add(-2 * time.Hour).UnixMilli())
	if err := owner.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		capture, err := store.CaptureProviderLogin(ctx, db, provider.ID, provider.Revision, protocol.NewRequestID())
		if err != nil {
			return err
		}
		_, err = store.CompleteProviderLogin(ctx, db, owner.ID(), capture, providers.AccountGrant{
			Kind: provider.Authentication, Access: "fixture-original", Refresh: "fixture-refresh", ClientID: "claude_fixture",
			Subject: "fixture-subject", Scopes: []string{"user:inference"}, IssuedAtMs: &issued, ExpiresAtMs: uint64(time.Now().Add(2 * time.Hour).UnixMilli()),
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, current := range commandFixture(t, owner, protocol.Command{Kind: "list_providers"}).Data.([]protocol.ConversationProvider) {
		if current.ID == provider.ID && current.Credential != nil {
			return current
		}
	}
	t.Fatal("usage provider not authorized")
	return protocol.ConversationProvider{}
}

func TestProviderUsageDoesNotBlockSessionWrites(t *testing.T) {
	t.Parallel()
	// Keep the background scheduler behind the grant's due time so this
	// command, not a timer, drives the renewal.
	owner := startHarnessModuleNode(t, clockwork.NewFakeClockAt(time.Now().Add(-24*time.Hour)), nil)
	session := sessionFixture(t, owner)
	provider := usageRenewalFixture(t, owner)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	clock := clockwork.NewFakeClock()
	started := make(chan string, 1)
	owner.auth.client = &http.Client{Transport: accountHTTP(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.String() {
		case "https://auth.example.test/token":
			body = `{"access_token":"fixture-renewed"}`
		case "https://api.anthropic.com/api/oauth/usage":
			if req.Header.Get("Authorization") != "Bearer fixture-renewed" {
				return nil, errors.New("usage request did not use the renewed credential")
			}
			body = `{"five_hour":{"utilization":35}}`
		default:
			return nil, errors.New("unexpected usage fixture request")
		}
		// Only the test can finish the simulated minute of external I/O.
		ready := clock.After(time.Minute)
		select {
		case started <- req.URL.Path:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	usage, err := owner.Dispatch(ctx, owner.ID(), protocol.NewRequest(owner.ID(), protocol.Command{
		Kind: "read_provider_account_usage", Data: &protocol.CommandReadProviderAccountUsagePayload{Provider: provider.ID, ExpectedRevision: provider.Revision},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/token", "/api/oauth/usage"} {
		select {
		case got := <-started:
			if got != path {
				t.Fatalf("request = %s, want %s", got, path)
			}
		case result := <-usage.Completion:
			t.Fatalf("usage finished before %s: %v", path, result.Fault)
		case <-time.After(5 * time.Second):
			t.Fatalf("usage did not reach %s", path)
		}
		local := make(chan error, 1)
		attention := session.Activity.Attention
		go func() {
			// Also check the publication gate directly: completion of a local
			// command need not imply that an observer can see its events yet.
			release := owner.agent.LockPublication()
			release()
			accepted, err := owner.Dispatch(ctx, owner.ID(), protocol.NewRequest(owner.ID(), protocol.Command{
				Kind: "set_session_read", Data: &protocol.CommandSetSessionReadPayload{Session: session.ID, ExpectedRevision: attention.Revision, Read: attention.Unread},
			}))
			if err != nil {
				local <- err
				return
			}
			result := <-accepted.Completion
			if result.Fault != nil {
				local <- result.Fault
				return
			}
			updated, ok := dispatchPayload[protocol.Session](result.Output.Data)
			if !ok || updated.Activity.Attention.Revision != attention.Revision+1 || updated.Activity.Attention.Unread == attention.Unread {
				local <- errors.New("session attention was not committed")
				return
			}
			session = updated
			local <- nil
		}()
		select {
		case err := <-local:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s blocked session publication or writes", path)
		}
		clock.Advance(time.Minute)
	}
	select {
	case result := <-usage.Completion:
		if result.Fault != nil || result.Output.Kind != "provider_account_usage" {
			t.Fatalf("usage result = %s, %v", result.Output.Kind, result.Fault)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("usage did not complete after transport release")
	}

	// A second check of the fresh grant must be a pure read, even when
	// another operation owns the writer. Bound the caller, not the writer.
	if err := owner.profile.Store.Node.Write(ctx, func(*sql.Conn) error {
		check, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		return owner.renewProvider(check, provider.ID)
	}); err != nil {
		t.Fatalf("fresh grant waited for a writer: %v", err)
	}
}
