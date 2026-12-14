//go:build integration && !sailry_no_connectors

package node

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPairingProvisionsExistingCLIIdentityWithoutExecutorCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture CLI uses sh")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	start := func(headless bool, path string) *Node {
		env := process.NewEnvironment([]string{"PATH=" + path, "HOME=" + t.TempDir()})
		n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{Headless: headless,
			Network: &link.NetworkScope{Bind: "127.0.0.1:0"}, Environment: &env, MCP: fixtureMCPOptions()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.Stop(context.Background()) })
		return n
	}
	bin := t.TempDir()
	setAccount := func(account, token string) {
		t.Helper()
		next := filepath.Join(bin, "account.next")
		if err := os.WriteFile(next, []byte(account+"\n"+token+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(next, filepath.Join(bin, "account")); err != nil {
			t.Fatal(err)
		}
	}
	setAccount("fixture", "initial-grant")
	cli := `#!/bin/sh
{ IFS= read -r account && IFS= read -r token; } < "${0%/*}/account" || exit 1
case "$2" in
status) test -n "$account" && printf '{"hosts":{"github.com":[{"login":"%s","active":true}]}}' "$account" ;;
token) test "$6" = "$account" && printf '%s' "$token" ;;
*) exit 1 ;;
esac`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	source, executor := start(false, bin), start(true, t.TempDir())
	if err := source.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		c, err := store.PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: store.NativeGitHubConnectorReference(), Connector: "github", Method: protocol.PluginConnectorKindLocalCli})
		if err != nil {
			return err
		}
		if err = store.StartConnectorLogin(ctx, db, c); err != nil {
			return err
		}
		_, err = store.CompleteConnectorLogin(ctx, db, c, nil, &protocol.PluginConnectorIdentity{Name: "fixture", ID: "fixture"}, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	pairDesktopFixture(t, ctx, source, executor.Link(), link.PairingExecutor)
	var peer store.ConfigurationSyncPeer
	for ctx.Err() == nil {
		var err error
		peer, err = executor.readSyncPeer(ctx, source.ID(), "source")
		if err == nil && peer.Status == "synced" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
	checkAccess := func(want string) {
		t.Helper()
		key, err := executor.processCredential(store.WithUser(ctx, peer.User), "https://api.github.com/example/repo.git", []protocol.ConnectorKind{protocol.ConnectorKindGitHub})
		if err != nil || (want == "" && key != nil) || (want != "" && (key == nil || key.Username != "fixture" || key.Password.Expose() != want)) {
			t.Fatalf("executor used an unexpected CLI authorization: %v", err)
		}
	}
	recheck := func() {
		t.Helper()
		current, err := executor.readSyncPeer(ctx, source.ID(), "source")
		if err != nil {
			t.Fatal(err)
		}
		executor.pullConfiguration(ctx, link.EndpointAddress{ID: source.ID()}, current)
	}
	checkAccess("initial-grant")
	setAccount("fixture", "rotated-grant")
	recheck()
	checkAccess("rotated-grant")
	setAccount("other", "different-account-grant")
	recheck()
	checkAccess("")
	setAccount("fixture", "restored-grant")
	recheck()
	checkAccess("restored-grant")
	setAccount("", "")
	recheck()
	checkAccess("")
}

func TestPairedExecutorUsesRenewedConnectorAccess(t *testing.T) {
	ctx := t.Context()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	start := func(headless bool) *Node {
		n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{Headless: headless, Network: &scope, MCP: fixtureMCPOptions()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.Stop(context.Background()) })
		return n
	}
	source, host := start(false), start(true)
	installed := installRenewalFixture(t, source)
	var record store.ConnectorRecord
	var decl protocol.PluginConnectorDeclaration
	grant := authorization.Issued{Access: "before-renewal", Refresh: new("desktop-renewal-only"), ExpiresAtMs: new(uint64(time.Now().Add(time.Hour).UnixMilli()))}
	if err := source.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		info, err := store.InstallPlugin(ctx, db, installed, 0, true)
		if err != nil {
			return err
		}
		c, err := store.PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{Package: plugins.PackageReference(info), Connector: "account", Method: protocol.PluginConnectorKindOauth2, Input: protocol.PluginConnectorInput{Fields: map[string]string{"client_id": "fixture-client"}}})
		if err != nil {
			return err
		}
		if err = store.StartConnectorLogin(ctx, db, c); err != nil {
			return err
		}
		if _, err = store.CompleteConnectorLogin(ctx, db, c, &grant, nil, false); err != nil {
			return err
		}
		record, err = store.ReadConnectorRecord(ctx, db, c.Record.ID)
		decl = c.Declaration
		return err
	}); err != nil {
		t.Fatal(err)
	}
	pairDesktopFixture(t, ctx, source, host.Link(), link.PairingExecutor)
	wait := func(want string, limit time.Duration) {
		t.Helper()
		until := time.Now().Add(limit)
		for time.Now().Before(until) {
			state, err := host.readSyncPeer(ctx, source.ID(), "source")
			if err == nil && state.Status == "failed" {
				t.Fatal(state.Failure)
			}
			if err == nil && state.Status == "synced" {
				owner := store.WithUser(ctx, state.User)
				key, err := host.processCredential(owner, "https://fixture.test/repository.git", []protocol.ConnectorKind{"account"})
				if err != nil {
					t.Fatal(err)
				}
				if key != nil && key.Password.Expose() == want {
					err = host.profile.Store.Node.Read(owner, func(db *sql.Conn) error {
						r, err := store.ReadConnectorRecord(owner, db, record.ID)
						if err == nil && (r.Grant == nil || r.Grant.Refresh != nil || len(r.Grant.Extra) != 0) {
							t.Fatal("executor received renewal material")
						}
						return err
					})
					if err != nil {
						t.Fatal(err)
					}
					return
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("executor did not receive the expected access grant")
	}
	wait("before-renewal", 20*time.Second)
	manifest, err := source.readSyncDocument(ctx, host.ID(), true)
	if err != nil || bytes.Contains(manifest.Document, []byte("desktop-renewal-only")) {
		t.Fatal("unexpected renewal field in sync document", err)
	}
	source.auth.client = &http.Client{Transport: accountHTTP(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://fixture.test/token" {
			t.Error("wrong renewal destination")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"after-renewal","expires_in":3600}`))}, nil
	})}
	grant.ExpiresAtMs = new(uint64(time.Now().Add(-time.Minute).UnixMilli()))
	if err := source.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		record, err = store.SaveConnectorGrant(ctx, db, record, grant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.connectorAccess(ctx, record, decl); err != nil {
		t.Fatal(err)
	}
	wait("after-renewal", 3*time.Second)
}
