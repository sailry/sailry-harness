//go:build !sailry_no_connectors

package node

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var errTrackerProfileScope = &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "connector account lacks permission to read the user profile"}

var trackerIdentityPaths = map[string]string{
	"gitlab": "/api/v4/user", "gitee": "/user", "gitea": "/api/v1/user",
	"bitbucket": "/user", "jira": "/rest/api/3/myself", "linear": "", "bitable": "", "dingtable": "", "wecomtable": "", "tencentdocs": "",
}

// Read the profile only on an explicit account check. Connecting a limited
// project or repository token does not require access to the user's profile.
func (node *Node) probeTrackerAccount(ctx context.Context, capture store.ConnectorLoginCapture, path string) (*protocol.PluginConnectorIdentity, error) {
	pkg, record := capture.Attempt.Package, capture.Record
	if pkg.Name == "dingtable" || pkg.Name == "wecomtable" || pkg.Name == "tencentdocs" {
		ctx, cancel := context.WithTimeout(ctx, moduleapi.ConnectorHTTPDefaultTimeout)
		defer cancel()
		transport, _ := node.connectorHTTPTransport()
		return node.probeTable(ctx, transport, record)
	}
	if pkg.Name == "bitable" {
		appID := record.Fields["app_id"]
		transport, _ := node.connectorHTTPTransport()
		ctx, cancel := context.WithTimeout(ctx, moduleapi.ConnectorHTTPDefaultTimeout)
		defer cancel()
		if _, err := feishuTenantToken(ctx, transport, appID, record.Secrets["token"]); err != nil {
			return nil, err
		}
		return &protocol.PluginConnectorIdentity{ID: appID, Name: appID}, nil
	}
	base := store.NativeConnectorBaseURL(pkg, record)
	req := moduleapi.HTTPRequest{Method: http.MethodGet, URL: base + path, Headers: map[string]string{"Accept": "application/json"}}
	if pkg.Name == "linear" {
		req.Method = http.MethodPost
		req.Headers["Content-Type"] = "application/json"
		req.Body = []byte(`{"query":"query { viewer { id name } }"}`)
	}
	response, err := node.connectorAccountHTTP(ctx, pkg, record, capture.Declaration, req)
	if err == nil && pkg.Name == "jira" && (response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed) {
		req.URL = base + "/rest/api/2/myself"
		response, err = node.connectorAccountHTTP(ctx, pkg, record, capture.Declaration, req)
	}
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusForbidden {
		return nil, errTrackerProfileScope
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		code := protocol.ErrorCodeUnavailable
		if response.StatusCode == http.StatusUnauthorized {
			code = protocol.ErrorCodeExpired
		}
		return nil, &protocol.Fault{Code: code, Message: fmt.Sprintf("connector identity check returned HTTP %d", response.StatusCode)}
	}
	return trackerIdentity(pkg.Name, response.Body)
}

func trackerIdentity(provider string, body []byte) (*protocol.PluginConnectorIdentity, error) {
	var profile struct {
		ID            json.Number       `json:"id"`
		Name          string            `json:"name"`
		Login         string            `json:"login"`
		Username      string            `json:"username"`
		DisplayName   string            `json:"displayName"`
		BitbucketName string            `json:"display_name"`
		AccountID     string            `json:"accountId"`
		Key           string            `json:"key"`
		UUID          string            `json:"uuid"`
		Errors        []json.RawMessage `json:"errors"`
		Data          struct {
			Viewer *protocol.PluginConnectorIdentity `json:"viewer"`
		} `json:"data"`
	}
	invalid := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connector returned an invalid identity"}
	if json.Unmarshal(body, &profile) != nil {
		return nil, invalid
	}
	identity := protocol.PluginConnectorIdentity{ID: profile.ID.String(), Name: cmp.Or(profile.Name, profile.Login, profile.Username)}
	switch provider {
	case "jira":
		identity = protocol.PluginConnectorIdentity{ID: cmp.Or(profile.AccountID, profile.Key, profile.Name), Name: cmp.Or(profile.DisplayName, profile.Name)}
	case "bitbucket":
		identity = protocol.PluginConnectorIdentity{ID: profile.UUID, Name: profile.BitbucketName}
	case "linear":
		if len(profile.Errors) > 0 || profile.Data.Viewer == nil {
			return nil, invalid
		}
		identity = *profile.Data.Viewer
	}
	identity.Name = cmp.Or(identity.Name, identity.ID)
	if identity.ID == "" || len(identity.ID) > 512 || len(identity.Name) > 512 || strings.ContainsFunc(identity.ID+identity.Name, unicode.IsControl) {
		return nil, invalid
	}
	return &identity, nil
}
