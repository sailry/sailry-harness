//go:build !sailry_no_connectors

package node

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTrackerAccountProbes(t *testing.T) {
	const token = "fixture-credential-long-12345"
	const user = "user@example.test"
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+token))
	for _, tc := range []struct {
		kind, host, username, method, url, header, auth, body, id string
	}{
		{"gitlab", "", "", "GET", "https://gitlab.com/api/v4/user", "PRIVATE-TOKEN", token, `{"id":9007199254740993,"name":"Pat"}`, "9007199254740993"},
		{"gitlab", "https://gitlab.example/path", "", "GET", "https://gitlab.example/path/api/v4/user", "PRIVATE-TOKEN", token, `{"id":3,"username":"Pat"}`, "3"},
		{"gitee", "", "", "GET", "https://gitee.com/api/v5/user", "Authorization", "Bearer " + token, `{"id":2,"login":"Pat"}`, "2"},
		{"gitea", "https://forge.example/team", "", "GET", "https://forge.example/team/api/v1/user", "Authorization", "token " + token, `{"id":27,"login":"Pat"}`, "27"},
		{"bitbucket", "", "", "GET", "https://api.bitbucket.org/2.0/user", "Authorization", "Bearer " + token, `{"uuid":"{2abc}","display_name":"Pat"}`, "{2abc}"},
		{"bitbucket", "", user, "GET", "https://api.bitbucket.org/2.0/user", "Authorization", basic, `{"uuid":"{2abc}","display_name":"Pat"}`, "{2abc}"},
		{"jira", "https://jira.example/jira", user, "GET", "https://jira.example/jira/rest/api/3/myself", "Authorization", basic, `{"accountId":"u-1","displayName":"Pat"}`, "u-1"},
		{"jira", "https://dc.example", "", "GET", "https://dc.example/rest/api/2/myself", "Authorization", "Bearer " + token, `{"key":"user-1","name":"Pat"}`, "user-1"},
		{"linear", "", "", "POST", "https://api.linear.app/graphql", "Authorization", token, `{"data":{"viewer":{"id":"team-user","name":"Pat"}}}`, "team-user"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			info, ok := store.NativeConnectorInfo(tc.kind)
			if !ok {
				t.Fatal("missing declaration")
			}
			record := store.ConnectorRecord{Plugin: tc.kind, Connector: tc.kind, Method: protocol.PluginConnectorKindSecret, Fields: map[string]string{"host": tc.host, "username": tc.username}, Secrets: map[string]protocol.Secret{"token": protocol.NewSecret(token)}}
			capture := store.ConnectorLoginCapture{Attempt: protocol.PluginConnectorAttempt{Package: plugins.PackageReference(info)}, Declaration: info.Extension.Connectors[0], Record: record}
			var calls int
			rt := networkPresetRoundTripper(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != tc.method || req.Header.Get(tc.header) != tc.auth {
					t.Fatal("unexpected method or authorization header")
				}
				stat := http.StatusOK
				if tc.host == "https://dc.example" && calls == 1 && req.URL.Path == "/rest/api/3/myself" {
					stat = http.StatusNotFound
				} else if req.URL.String() != tc.url {
					t.Fatalf("request URL %s, want %s", req.URL, tc.url)
				}
				if tc.kind == "linear" {
					b, _ := io.ReadAll(req.Body)
					if !strings.Contains(string(b), "viewer { id name }") || req.Header.Get("Content-Type") != "application/json" {
						t.Fatal("invalid GraphQL request")
					}
				}
				return &http.Response{StatusCode: stat, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			n := &Node{auth: &authControls{connectorTransport: rt}}
			identity, err := n.probeTrackerAccount(t.Context(), capture, trackerIdentityPaths[tc.kind])
			if err != nil || identity == nil || identity.ID != tc.id || identity.Name != "Pat" {
				t.Fatalf("identity %+v, %v", identity, err)
			}
		})
	}
	for _, body := range []string{`{"errors":[{"message":"no permission"}],"data":{"viewer":{"id":"user","name":"User"}}}`, `{"data":{}}`, "not-json"} {
		if _, err := trackerIdentity("linear", []byte(body)); err == nil {
			t.Fatalf("invalid identity accepted: %s", body)
		}
	}
}
