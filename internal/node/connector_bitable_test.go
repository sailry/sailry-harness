//go:build !sailry_no_connectors

package node

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type tenantRoundTrip func(*http.Request) (*http.Response, error)

func (f tenantRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBitableTenantFailure(t *testing.T) {
	for _, body := range []string{`{"code":100,"tenant_access_token":"tenant"}`, `{"code":0}`, `{"tenant_access_token":"tenant"}`, `bad JSON`} {
		fake := tenantRoundTrip(func(r *http.Request) (*http.Response, error) {
			r.Body.Close()
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		token, err := feishuTenantToken(t.Context(), fake, "cli_123", protocol.NewSecret("fixture"))
		if err == nil || token.Expose() != "" {
			t.Fatal("accepted invalid token exchange")
		}
	}
}

func TestBitableConnector(t *testing.T) {
	n := nodeFixture(t)
	ctx := t.Context()
	info, ok := store.NativeConnectorInfo("bitable")
	if !ok {
		t.Fatal("missing native Bitable connector")
	}
	var account protocol.PluginConnectorConnection
	err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		capture, err := store.PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: protocol.PluginReference{Name: "bitable", Digest: info.Summary.Digest}, Connector: "bitable", Method: protocol.PluginConnectorKindSecret,
			Input: protocol.PluginConnectorInput{Fields: map[string]string{"app_id": "cli_123"}, Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("fixture-app-secret")}},
		})
		if err != nil {
			return err
		}
		if err := store.StartConnectorLogin(ctx, db, capture); err != nil {
			return err
		}
		account, err = store.CompleteConnectorLogin(ctx, db, capture, nil, nil, false)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	const base = "https://open.feishu.cn/open-apis"
	accounts, err := n.listConnectorAccounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].ID != account.ID || accounts[0].Kind != "bitable" || accounts[0].BaseURL != base || !accounts[0].Enabled {
		t.Fatalf("invalid Bitable account: %+v %v", accounts, err)
	}
	const records = base + "/bitable/v1/apps/app1/tables/tblA/records"
	requests := 0
	fake := tenantRoundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.Body != nil {
			defer r.Body.Close()
		}
		response := `{"code":0,"data":{}}`
		switch r.URL.String() {
		case base + "/auth/v3/tenant_access_token/internal":
			var data map[string]string
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&data) != nil || data["app_id"] != "cli_123" || data["app_secret"] != "fixture-app-secret" {
				t.Fatal("unexpected token exchange")
			}
			response = `{"code":0,"tenant_access_token":"fixture-tenant-token"}`
		case records:
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture-tenant-token" {
				t.Fatal("expected tenant token")
			}
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	defer InspectForTesting(n).SetConnectorHTTPTransport(fake)()
	if _, err := n.connectorHTTP(ctx, account.ID, moduleapi.HTTPRequest{Method: "GET", URL: base + "/other"}); err == nil || requests != 0 {
		t.Fatal("expected a Bitable endpoint before exchanging credentials")
	}
	if _, err := n.probeConnector(ctx, account.ID); err != nil || requests != 1 {
		t.Fatalf("failed to verify the app: %v", err)
	}
	resp, err := n.connectorHTTP(ctx, account.ID, moduleapi.HTTPRequest{Method: "GET", URL: records})
	if err != nil || resp.StatusCode != 200 || requests != 3 {
		t.Fatalf("Bitable request: %d %d %v", resp.StatusCode, requests, err)
	}
}
