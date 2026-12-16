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

func TestNativeTableAccounts(t *testing.T) {
	const secret = "fixture-secret"
	const token = "fixture-tenant-token"
	for _, tc := range []struct {
		kind, base, path string
		fields           map[string]string
	}{
		{"tencentdocs", "https://docs.qq.com/openapi/smartbook/v2", "/files/300$abc/sheets/tab", map[string]string{"client_id": "client", "open_id": "user"}},
		{"dingtable", "https://api.dingtalk.com/v1.0/notable", "/bases/abc/sheets/tab/records/list", map[string]string{"app_id": "app", "operator_id": "a+b"}},
		{"wecomtable", "https://qyapi.weixin.qq.com/cgi-bin/wedoc/smartsheet", "/get_records", map[string]string{"app_id": "corp"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx := t.Context()
			n := nodeFixture(t)
			info, ok := store.NativeConnectorInfo(tc.kind)
			if !ok {
				t.Fatal("missing connector")
			}
			var account protocol.PluginConnectorConnection
			err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
				capture, err := store.PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{Package: protocol.PluginReference{Name: tc.kind, Digest: info.Summary.Digest}, Connector: tc.kind, Method: protocol.PluginConnectorKindSecret, Input: protocol.PluginConnectorInput{Fields: tc.fields, Secrets: map[string]protocol.Secret{"token": protocol.NewSecret(secret)}}})
				if err != nil {
					return err
				}
				if err = store.StartConnectorLogin(ctx, db, capture); err != nil {
					return err
				}
				account, err = store.CompleteConnectorLogin(ctx, db, capture, nil, nil, false)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			accounts, err := n.listConnectorAccounts(ctx)
			if err != nil || len(accounts) != 1 || accounts[0].BaseURL != tc.base || string(accounts[0].Kind) != tc.kind {
				t.Fatalf("account mismatch: %+v %v", accounts, err)
			}
			auth, requests := 0, 0
			fake := tenantRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Body != nil {
					defer r.Body.Close()
				}
				resp := `{"ok":true}`
				switch r.URL.Path {
				case "/oauth/v2/userinfo":
					auth++
					if r.URL.Host != "docs.qq.com" || r.URL.Query().Get("access_token") != secret {
						t.Fatal("invalid Tencent probe")
					}
					resp = `{"ret":0,"data":{"openID":"user","nick":"Doc"}}`
				case "/v1.0/oauth2/accessToken":
					auth++
					var input map[string]string
					if r.URL.Host != "api.dingtalk.com" || json.NewDecoder(r.Body).Decode(&input) != nil || input["appKey"] != "app" || input["appSecret"] != secret {
						t.Fatal("invalid DingTalk exchange")
					}
					resp = `{"accessToken":"fixture-tenant-token","expireIn":7200}`
				case "/cgi-bin/gettoken":
					auth++
					if r.URL.Host != "qyapi.weixin.qq.com" || r.URL.Query().Get("corpid") != "corp" || r.URL.Query().Get("corpsecret") != secret {
						t.Fatal("invalid WeCom exchange")
					}
					resp = `{"errcode":0,"access_token":"fixture-tenant-token","expires_in":7200}`
				default:
					requests++
					if r.Method != "POST" || "https://"+r.URL.Host+r.URL.Path != tc.base+tc.path {
						t.Fatal("unexpected destination")
					}
					switch tc.kind {
					case "tencentdocs":
						if r.Header.Get("Access-Token") != secret || r.Header.Get("Client-Id") != "client" || r.Header.Get("Open-Id") != "user" {
							t.Fatal("missing Tencent headers")
						}
					case "dingtable":
						if r.Header.Get("x-acs-dingtalk-access-token") != token || r.URL.Query().Get("operatorId") != "a+b" {
							t.Fatal("invalid DingTalk authorization")
						}
					case "wecomtable":
						if r.URL.Query().Get("access_token") != token || r.Header.Get("Access-Token") != "" {
							t.Fatal("invalid WeCom authorization")
						}
					}
					if requests == 2 {
						resp = secret
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(resp))}, nil
			})
			defer InspectForTesting(n).SetConnectorHTTPTransport(fake)()
			call := func(endpoint string) error {
				_, err := n.connectorHTTP(ctx, account.ID, moduleapi.HTTPRequest{Method: "POST", URL: endpoint, Body: []byte(`{}`)})
				return err
			}
			for _, bad := range []string{"https://example.org/", tc.base + "/other", tc.base + tc.path + "?operatorId=another"} {
				if call(bad) == nil || auth+requests != 0 {
					t.Fatal("unsafe request accepted")
				}
			}
			if _, err = n.probeConnector(ctx, account.ID); err != nil {
				t.Fatal(err)
			}
			if err = call(tc.base + tc.path); err != nil {
				t.Fatal(err)
			}
			if err = call(tc.base + tc.path); err == nil || strings.Contains(err.Error(), secret) {
				t.Fatal("credential echo was not blocked")
			}
			if auth != 1 || requests != 2 {
				t.Fatalf("auth=%d requests=%d", auth, requests)
			}
		})
	}
}
