//go:build !sailry_no_connectors

package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/net/http/httpguts"
)

const dingRecords = `^/v1\.0/notable/bases/[a-zA-Z0-9_-]+/sheets/[a-zA-Z0-9_-]+/records`

var (
	tencentSheetPath = regexp.MustCompile(`^/openapi/smartbook/v2/files/[a-zA-Z0-9_$-]+/sheets/[a-zA-Z0-9_-]+$`)
	dingRecordsPath  = regexp.MustCompile(dingRecords + `$`)
	dingListPath     = regexp.MustCompile(dingRecords + `/list$`)
	dingRecordPath   = regexp.MustCompile(dingRecords + `/[a-zA-Z0-9_-]+$`)
)

// Only accept record operations. The Node supplies all credential and operator
// parameters, and never forwards them through a redirect.
func (n *Node) prepareTableRequest(ctx context.Context, rt http.RoundTripper, r *store.ConnectorRecord, u *url.URL, method string, headers http.Header) error {
	denied := &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "expected a table record operation"}
	if u.RawQuery != "" || u.RawPath != "" {
		return denied
	}
	switch r.Connector {
	case "tencentdocs":
		if method != "POST" || !tencentSheetPath.MatchString(u.Path) {
			return denied
		}
		for name, field := range map[string]string{"Client-Id": "client_id", "Open-Id": "open_id"} {
			v := r.Fields[field]
			if v == "" || !httpguts.ValidHeaderFieldValue(v) || headers.Get(name) != "" {
				return denied
			}
			headers.Set(name, v)
		}
		return nil
	case "dingtable":
		if r.Fields["operator_id"] == "" || !(method == "POST" && dingListPath.MatchString(u.Path) || method == "PUT" && dingRecordsPath.MatchString(u.Path) || method == "GET" && dingRecordPath.MatchString(u.Path)) {
			return denied
		}
		u.RawQuery = url.Values{"operatorId": {r.Fields["operator_id"]}}.Encode()
	case "wecomtable":
		if method != "POST" || (u.Path != "/cgi-bin/wedoc/smartsheet/get_records" && u.Path != "/cgi-bin/wedoc/smartsheet/update_records") {
			return denied
		}
	default:
		return denied
	}
	token, err := n.tableToken(ctx, rt, *r, false)
	if err != nil {
		return err
	}
	r.Secrets = map[string]protocol.Secret{"token": token, "app_secret": r.Secrets["token"]}
	return nil
}

// Each native table provider supports one account. A changed credential
// invalidates the cached token even when the account ID is reused.
type tableTokenCache struct {
	sync.Mutex
	key     [32]byte
	token   protocol.Secret
	expires time.Time
}

func tableAuthFailure() error {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "table authorization failed, check the app credentials"}
}

func tableAuthJSON(rt http.RoundTripper, req *http.Request, result any) error {
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return tableAuthFailure()
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(result) != nil {
		return tableAuthFailure()
	}
	return nil
}

func (n *Node) tableToken(ctx context.Context, rt http.RoundTripper, r store.ConnectorRecord, force bool) (protocol.Secret, error) {
	app, secret := r.Fields["app_id"], r.Secrets["token"].Expose()
	if app == "" || secret == "" {
		return protocol.Secret{}, tableAuthFailure()
	}
	slot, _ := n.auth.tableTokens.LoadOrStore(r.Connector, &tableTokenCache{})
	cache := slot.(*tableTokenCache)
	cache.Lock()
	defer cache.Unlock()
	key := sha256.Sum256([]byte(app + "\x00" + secret))
	if !force && cache.key == key && time.Now().Before(cache.expires) {
		return cache.token, nil
	}
	var req *http.Request
	var err error
	var token string
	var lifetime int
	switch r.Connector {
	case "dingtable":
		body, _ := json.Marshal(map[string]string{"appKey": app, "appSecret": secret})
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, "https://api.dingtalk.com/v1.0/oauth2/accessToken", bytes.NewReader(body))
		if err != nil {
			return protocol.Secret{}, tableAuthFailure()
		}
		req.Header.Set("Content-Type", "application/json")
		var result struct {
			AccessToken string
			ExpireIn    int
		}
		if err = tableAuthJSON(rt, req, &result); err != nil {
			return protocol.Secret{}, err
		}
		token, lifetime = result.AccessToken, result.ExpireIn
	case "wecomtable":
		query := url.Values{"corpid": {app}, "corpsecret": {secret}}
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, "https://qyapi.weixin.qq.com/cgi-bin/gettoken?"+query.Encode(), nil)
		if err != nil {
			return protocol.Secret{}, tableAuthFailure()
		}
		var result struct {
			ErrCode *int
			Token   string `json:"access_token"`
			Expires int    `json:"expires_in"`
		}
		if err = tableAuthJSON(rt, req, &result); err != nil || result.ErrCode == nil || *result.ErrCode != 0 {
			return protocol.Secret{}, tableAuthFailure()
		}
		token, lifetime = result.Token, result.Expires
	}
	if token == "" || !httpguts.ValidHeaderFieldValue(token) {
		return protocol.Secret{}, tableAuthFailure()
	}
	cache.key, cache.token, cache.expires = key, protocol.NewSecret(token), time.Now().Add(time.Duration(min(lifetime, 7200)-60)*time.Second)
	return cache.token, nil
}

func (n *Node) probeTable(ctx context.Context, rt http.RoundTripper, r store.ConnectorRecord) (*protocol.PluginConnectorIdentity, error) {
	if r.Connector != "tencentdocs" {
		if _, err := n.tableToken(ctx, rt, r, true); err != nil {
			return nil, err
		}
		return &protocol.PluginConnectorIdentity{ID: r.Fields["app_id"], Name: r.Fields["app_id"]}, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://docs.qq.com/oauth/v2/userinfo?access_token="+url.QueryEscape(r.Secrets["token"].Expose()), nil)
	var result struct {
		Ret  *int
		Data struct{ OpenID, Nick string }
	}
	if err != nil || tableAuthJSON(rt, req, &result) != nil || result.Ret == nil || *result.Ret != 0 || result.Data.OpenID == "" || result.Data.OpenID != r.Fields["open_id"] {
		return nil, tableAuthFailure()
	}
	return &protocol.PluginConnectorIdentity{ID: result.Data.OpenID, Name: result.Data.Nick}, nil
}
