//go:build !sailry_no_connectors

package node

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/oauth2"
)

func installRenewalFixture(t *testing.T, node *Node) protocol.PluginInfo {
	t.Helper()
	ctx := t.Context()
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(`{"$schema":"`+plugins.ManifestSchema+`","name":"renewal-fixture","version":"0.1.0","extensions":{"dev.sailry.platform":{"api_version":"v1","actions":[],"connectors":[{"id":"account","display":{"label":"Fixture account"},"accounts":"single","origins":["https://fixture.test"],"auth":[{"kind":"oauth2","flow":"pkce","authorize":"https://fixture.test/authorize","token":"https://fixture.test/token","client":{"fields":{"client_id":"client_id"}},"scopes":["read"],"refresh":true}],"fields":[{"name":"client_id","title":"Client ID","secret":false}],"inject":[{"origin":"https://fixture.test","header":"Authorization","prefix":"Bearer "}]}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := node.plugins.manager.Install(ctx, source, "", "renewal-fixture")
	if err != nil || len(info.Issues) != 0 {
		t.Fatalf("renewal fixture package: %v, %+v", err, info.Issues)
	}
	return info
}

// TestConnectorRenewal renews an expired OAuth grant against a token
// endpoint that cannot be reached, refuses, answers nothing definite, and
// finally issues a new grant.
func TestConnectorRenewal(t *testing.T) {
	t.Parallel()
	node := systemNodeFixture(t, Options{DispatchClock: clockwork.NewFakeClockAt(time.Unix(0, 0)), MCP: fixtureMCPOptions()})
	ctx := t.Context()
	info := installRenewalFixture(t, node)
	var err error
	var record store.ConnectorRecord
	var declaration protocol.PluginConnectorDeclaration
	refresh, expired := "refresh-one", uint64(time.Now().Add(-time.Hour).UnixMilli())
	err = node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		if info, err = store.InstallPlugin(ctx, db, info, 0, true); err != nil {
			return err
		}
		capture, err := store.PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: plugins.PackageReference(info), Connector: "account", Method: protocol.PluginConnectorKindOauth2,
			Input: protocol.PluginConnectorInput{Fields: map[string]string{"client_id": "fixture-client"}, Secrets: map[string]protocol.Secret{}},
		})
		if err != nil {
			return err
		}
		if err := store.StartConnectorLogin(ctx, db, capture); err != nil {
			return err
		}
		if _, err := store.CompleteConnectorLogin(ctx, db, capture, &authorization.Issued{
			Access: "access-one", Refresh: &refresh, ExpiresAtMs: &expired, Extra: map[string]string{},
		}, nil, false); err != nil {
			return err
		}
		declaration = capture.Declaration
		record, err = store.ReadConnectorRecord(ctx, db, capture.Record.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	requests, endpoint, credential := 0, "https://fixture.test/token", "refresh_token=refresh-one"
	var answer accountHTTP
	node.auth.client = &http.Client{Transport: accountHTTP(func(request *http.Request) (*http.Response, error) {
		requests++
		if body, _ := io.ReadAll(request.Body); request.URL.String() != endpoint || !strings.Contains(string(body), credential) {
			t.Errorf("renewal request: %s %s", request.URL, body)
		}
		return answer(request)
	})}
	respond := func(status int, body string) accountHTTP {
		return func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
	}
	stored := func(t *testing.T) store.ConnectorRecord {
		t.Helper()
		var current store.ConnectorRecord
		if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			current, err = store.ReadConnectorRecord(ctx, db, record.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return current
	}
	settled := func(t *testing.T, err error, code protocol.ErrorCode, marked bool) {
		t.Helper()
		var fault *protocol.Fault
		if code == "" && err != nil || code != "" && (!errors.As(err, &fault) || fault.Code != code) {
			t.Fatalf("renewal ended %v, want %q", err, code)
		}
		if current := stored(t); current.Grant == nil || (current.Grant.Extra["renewal_pending"] == "true") != marked {
			t.Fatalf("stored grant after the renewal: %+v, want the uncertain marker %v", current.Grant, marked)
		}
	}
	renew := func(t *testing.T, code protocol.ErrorCode, marked bool) *protocol.Secret {
		t.Helper()
		token, err := node.connectorAccess(ctx, record, declaration)
		settled(t, err, code, marked)
		return token
	}

	t.Run("an unreachable service can be tried again", func(t *testing.T) {
		events := func() int {
			t.Helper()
			var count int
			if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
				return db.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE json_extract(body,'$.kind')='connections_changed'").Scan(&count)
			}); err != nil {
				t.Fatal(err)
			}
			return count
		}
		before := events()
		answer = func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("no route to host")}
		}
		renew(t, protocol.ErrorCodeUnavailable, false)
		renew(t, protocol.ErrorCodeUnavailable, false)
		if requests != 2 {
			t.Fatalf("an unreachable service was asked %d times in two uses", requests)
		}
		if count := events() - before; count != 2 {
			t.Fatalf("two failed renewals published %d connection changes", count)
		}
	})
	t.Run("a cancelled waiter does not wait for the renewal owner", func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		answer = func(request *http.Request) (*http.Response, error) {
			close(entered)
			<-release
			return respond(http.StatusBadRequest, `{"error":"invalid_grant"}`)(request)
		}
		ownerDone := make(chan error, 1)
		go func() {
			_, err := node.connectorAccess(ctx, record, declaration)
			ownerDone <- err
		}()
		select {
		case <-entered:
		case err := <-ownerDone:
			t.Fatalf("fixture renewal ended before its HTTP boundary: %v", err)
		}
		waiter, cancel := context.WithCancel(ctx)
		cancel()
		waiterDone := make(chan error, 1)
		go func() {
			_, err := node.connectorAccess(waiter, record, declaration)
			waiterDone <- err
		}()
		returned := false
		select {
		case err := <-waiterDone:
			returned = true
			if !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled waiter returned %v", err)
			}
		case <-time.After(10 * time.Second):
			// Only a failing implementation waits: the owner remains at its
			// controlled HTTP boundary until the cancellation was observed.
			t.Error("cancelled waiter remained behind an unrelated renewal")
		}
		close(release)
		settled(t, <-ownerDone, protocol.ErrorCodeExpired, false)
		if !returned {
			<-waiterDone
		}
	})
	t.Run("a refusal asks for a new sign-in without the uncertain marker", func(t *testing.T) {
		answer = respond(http.StatusBadRequest, `{"error":"invalid_grant"}`)
		renew(t, protocol.ErrorCodeExpired, false)
		before := requests
		renew(t, protocol.ErrorCodeExpired, false)
		if requests != before {
			t.Fatal("a refused renewal was retried without another sign-in")
		}
	})
	t.Run("a renewed grant replaces the expired one", func(t *testing.T) {
		if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			_, err := store.SaveConnectorGrant(ctx, db, stored(t), authorization.Issued{
				Access: "access-one", Refresh: &refresh, ExpiresAtMs: &expired, Extra: map[string]string{},
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		answer = respond(http.StatusOK, `{"access_token":"access-two","refresh_token":"refresh-two","expires_in":3600}`)
		if token := renew(t, "", false); token == nil || token.Expose() != "access-two" {
			t.Fatalf("renewed token: %v", token)
		}
	})
	t.Run("an answer that settles nothing keeps the connector uncertain", func(t *testing.T) {
		// The grant is expired again, as the first three cases left it for
		// each other.
		if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			current, err := store.ReadConnectorRecord(ctx, db, record.ID)
			if err != nil {
				return err
			}
			_, err = store.SaveConnectorGrant(ctx, db, current, authorization.Issued{Access: "access-two", Refresh: &refresh, ExpiresAtMs: &expired, Extra: map[string]string{}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		before := requests
		answer = func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
		}
		renew(t, protocol.ErrorCodeOutcomeUnknown, true)
		renew(t, protocol.ErrorCodeOutcomeUnknown, true)
		if requests != before+1 {
			t.Fatalf("an uncertain connector was renewed again: %d requests", requests-before)
		}
	})
	t.Run("an MCP sign-in settles its renewals the same way", func(t *testing.T) {
		endpoint, credential = "https://fixture.test/mcp-token", "refresh_token=refresh-mcp"
		config := oauth2.Config{ClientID: "fixture-client", Endpoint: oauth2.Endpoint{TokenURL: endpoint, AuthStyle: oauth2.AuthStyleInParams}}
		for _, current := range []struct {
			name   string
			answer accountHTTP
			code   protocol.ErrorCode
			marked bool
		}{
			{"unreachable", func(*http.Request) (*http.Response, error) {
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("no route to host")}
			}, protocol.ErrorCodeUnavailable, false},
			{"refused", respond(http.StatusBadRequest, `{"error":"invalid_grant"}`), protocol.ErrorCodeExpired, false},
			{"unsettled", respond(http.StatusServiceUnavailable, `{}`), protocol.ErrorCodeOutcomeUnknown, true},
			{"renewed", respond(http.StatusOK, `{"access_token":"access-mcp","token_type":"Bearer","refresh_token":"refresh-next","expires_in":3600}`), "", false},
		} {
			t.Run(current.name, func(t *testing.T) {
				var saved store.ConnectorRecord
				if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
					var err error
					saved, err = store.SaveConnectorGrant(ctx, db, stored(t), connectorOAuthIssued(&config, &oauth2.Token{
						AccessToken: "access-old", RefreshToken: "refresh-mcp", Expiry: time.Now().Add(-time.Hour),
					}))
					return err
				}); err != nil {
					t.Fatal(err)
				}
				source, err := node.connectorMCPSource(saved)
				if err != nil {
					t.Fatal(err)
				}
				answer = current.answer
				token, err := source.Token()
				settled(t, err, current.code, current.marked)
				if current.code == "" && token.AccessToken != "access-mcp" {
					t.Fatalf("renewed token: %+v", token)
				}
			})
		}
	})
	t.Run("MCP renews at the scheduled point while access is still valid", func(t *testing.T) {
		endpoint, credential = "https://fixture.test/mcp-token", "refresh_token=refresh-mcp"
		config := oauth2.Config{ClientID: "fixture-client", Endpoint: oauth2.Endpoint{TokenURL: endpoint, AuthStyle: oauth2.AuthStyleInParams}}
		var saved store.ConnectorRecord
		if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			issued := connectorOAuthIssued(&config, &oauth2.Token{AccessToken: "access-before-due", RefreshToken: "refresh-mcp", Expiry: time.Now().Add(time.Hour)})
			past := uint64(time.Now().Add(-time.Hour).UnixMilli())
			issued.IssuedAtMs = &past
			var err error
			saved, err = store.SaveConnectorGrant(ctx, db, stored(t), issued)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		source, err := node.connectorMCPSource(saved)
		if err != nil {
			t.Fatal(err)
		}
		before := requests
		answer = func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("offline")}
		}
		token, err := source.Token()
		if err != nil || token == nil || token.AccessToken != "access-before-due" || requests != before+1 {
			t.Fatalf("early failure discarded valid access or skipped refresh: %v", err)
		}
		if current := stored(t); current.Grant.IssuedAtMs == nil || *current.Grant.IssuedAtMs != *saved.Grant.IssuedAtMs || *current.Grant.ExpiresAtMs != *saved.Grant.ExpiresAtMs {
			t.Fatal("failed renewal changed the issued lifetime")
		}
		answer = respond(http.StatusOK, `{"access_token":"access-renewed-early","token_type":"Bearer","refresh_token":"refresh-next","expires_in":3600}`)
		token, err = source.Token()
		if err != nil || token == nil || token.AccessToken != "access-renewed-early" || requests != before+2 {
			t.Fatalf("proactive MCP exchange did not reach the service: %v", err)
		}
		if _, err := source.Token(); err != nil || requests != before+2 {
			t.Fatalf("fresh MCP token was exchanged again: %v", err)
		}
	})
	t.Run("the controller retries a legacy grant without executor traffic", func(t *testing.T) {
		endpoint, credential = "https://fixture.test/token", "refresh_token=refresh-one"
		if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			_, err := store.SaveConnectorGrant(ctx, db, stored(t), authorization.Issued{
				Access: "legacy-expired", Refresh: &refresh, ExpiresAtMs: &expired, Extra: map[string]string{},
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		attempts := make(chan struct{}, 4)
		answer = func(request *http.Request) (*http.Response, error) {
			attempts <- struct{}{}
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("offline")}
		}
		clock := clockwork.NewFakeClockAt(time.Now())
		bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			node.serveCredentialRenewals(bounded, clock)
		}()
		defer func() { cancel(); <-finished }()
		for range 2 {
			select {
			case <-attempts:
			case <-bounded.Done():
				t.Fatal("controller never retried its unchanged legacy credential")
			}
			if err := clock.BlockUntilContext(bounded, 1); err != nil {
				t.Fatal(err)
			}
			clock.Advance(time.Minute)
		}
	})
}
