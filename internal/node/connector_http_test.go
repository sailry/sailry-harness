//go:build !sailry_no_connectors

package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type connectorHTTPTestModule struct {
	serviceTestModule
	mu   sync.Mutex
	host moduleapi.Host
}

func (m *connectorHTTPTestModule) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, ok := moduleapi.ModuleCallEnvironment(ctx)
	if !ok || host == nil {
		return nil, errors.New("missing call environment")
	}
	m.mu.Lock()
	m.host = host
	m.mu.Unlock()
	return &moduleTurnsService{}, nil
}

func (m *connectorHTTPTestModule) Host() moduleapi.Host {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.host
}

// routedTLSTransport routes HTTPS requests for mapped logical hosts (such as
// "api.github.com" or "sentry.io") to local httptest.NewTLSServer instances,
// failing immediately if any unmapped host is ever dialed.
type routedTLSTransport struct {
	t      *testing.T
	routes map[string]*httptest.Server
	hits   atomic.Int32
}

func (r *routedTLSTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.hits.Add(1)
	if req.URL == nil || req.URL.Scheme != "https" {
		return nil, fmt.Errorf("test transport received non-HTTPS request: %v", req.URL)
	}
	target, ok := r.routes[req.URL.Host]
	if !ok {
		return nil, fmt.Errorf("unexpected outbound host %q", req.URL.Host)
	}
	cloned := req.Clone(req.Context())
	serverURL, err := url.Parse(target.URL)
	if err != nil {
		return nil, err
	}
	cloned.URL.Scheme = serverURL.Scheme
	cloned.URL.Host = serverURL.Host
	cloned.Host = req.URL.Host
	return target.Client().Transport.RoundTrip(cloned)
}

func connectBuiltInSecretAccount(t *testing.T, n *Node, ref protocol.PluginReference, connector, token, host string, identity *protocol.PluginConnectorIdentity) protocol.ConnectorAccountID {
	t.Helper()
	ctx := t.Context()
	fields := map[string]string{}
	if host != "" {
		fields["host"] = host
	}
	var conn protocol.PluginConnectorConnection
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		capture, err := store.PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package:   ref,
			Connector: connector,
			Method:    protocol.PluginConnectorKindSecret,
			Input: protocol.PluginConnectorInput{
				Fields:  fields,
				Secrets: map[string]protocol.Secret{"token": protocol.NewSecret(token)},
			},
		})
		if err != nil {
			return err
		}
		if err := store.StartConnectorLogin(ctx, db, capture); err != nil {
			return err
		}
		conn, err = store.CompleteConnectorLogin(ctx, db, capture, nil, identity, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return conn.ID
}

func TestConnectorHTTPAuthSecurityAndLimits(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	mod := &connectorHTTPTestModule{serviceTestModule: "mod/sources"}
	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless:      true,
		DispatchClock: clockwork.NewFakeClockAt(time.Unix(0, 0)),
		MCP:           fixtureMCPOptions(),
		Assembly:      moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Stop(context.Background()) }()

	host := mod.Host()
	const githubToken = "ghp_super_secret_github_token_987654"
	const sentryToken = "sntrys_super_secret_sentry_token_543210"

	// Local evil server (must receive 0 requests on redirect or direct disallowed calls).
	var evilHits atomic.Int32
	evilTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer evilTLS.Close()

	// Local plaintext HTTP server (must receive 0 requests).
	var plainHTTPHits atomic.Int32
	plainHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plainHTTPHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer plainHTTP.Close()

	// Local GitHub API TLS fixture.
	var lastMethod string
	var lastAuth string
	var lastAccept string
	var lastUserAgent string
	var lastBody []byte
	var ghMu sync.Mutex

	githubTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ghMu.Lock()
		lastMethod = r.Method
		lastAuth = r.Header.Get("Authorization")
		lastAccept = r.Header.Get("Accept")
		lastUserAgent = r.Header.Get("User-Agent")
		lastBody = body
		ghMu.Unlock()

		switch r.URL.Path {
		case "/repos/org/repo/issues":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", `"v1-etag"`)
			w.Header().Set("Link", `<https://api.github.com/repos/org/repo/issues?page=2>; rel="next"`)
			w.Header().Set("X-RateLimit-Remaining", "4999")
			w.Header().Set("X-GitHub-Request-Id", "req-abc")
			// Sensitive response headers that MUST be stripped:
			w.Header().Set("Set-Cookie", "_gh_sess=secretcookie; HttpOnly")
			w.Header().Set("Authorization", "Bearer leaked-header")
			w.Header().Set("Cookie", "raw=cookie")
			w.Header().Set("Proxy-Authorization", "Basic cHJveHk=")
			w.Header().Set("WWW-Authenticate", `Bearer realm="github"`)
			w.Header().Set("X-Auth-Token", "should-be-stripped")
			w.Header().Set("X-Secret-Header", "should-be-stripped")
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[{"number":1,"title":"Fix race"}]`))
		case "/echo-body":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"echo":"` + githubToken + `"}`))
		case "/echo-escaped":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(url.QueryEscape("Bearer " + githubToken)))
		case "/echo-header":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Request-Id", "trace-"+githubToken)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/redirect-same-host":
			http.Redirect(w, r, "/repos/org/repo/issues", http.StatusMovedPermanently)
		case "/redirect-hop-1":
			http.Redirect(w, r, "/redirect-hop-2", http.StatusFound)
		case "/redirect-hop-2":
			http.Redirect(w, r, "/redirect-hop-3", http.StatusFound)
		case "/redirect-hop-3":
			http.Redirect(w, r, "/redirect-hop-4", http.StatusFound)
		case "/redirect-hop-4":
			http.Redirect(w, r, "/redirect-hop-5", http.StatusFound)
		case "/redirect-hop-5":
			http.Redirect(w, r, "/repos/org/repo/issues", http.StatusFound)
		case "/redirect-hop-0":
			http.Redirect(w, r, "/redirect-hop-1", http.StatusFound)
		case "/redirect-evil":
			http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)
		case "/redirect-evil-tls":
			http.Redirect(w, r, evilTLS.URL+"/steal", http.StatusFound)
		case "/redirect-downgrade":
			http.Redirect(w, r, "http://api.github.com/repos/org/repo/issues", http.StatusFound)
		case "/redirect-userinfo":
			http.Redirect(w, r, "https://user:pass@api.github.com/repos/org/repo/issues", http.StatusFound)
		case "/redirect-loop":
			http.Redirect(w, r, "/redirect-loop", http.StatusFound)
		case "/oversized-length":
			payload := bytes.Repeat([]byte("a"), moduleapi.ConnectorHTTPMaxResponseBytes+1)
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		case "/oversized-chunked":
			w.Header().Set("Content-Type", "text/plain")
			flusher, _ := w.(http.Flusher)
			chunk := bytes.Repeat([]byte("b"), 64*1024)
			for i := 0; i < (moduleapi.ConnectorHTTPMaxResponseBytes/(64*1024))+2; i++ {
				_, _ = w.Write(chunk)
				if flusher != nil {
					flusher.Flush()
				}
			}
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
				w.WriteHeader(http.StatusOK)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer githubTLS.Close()

	// Local Sentry API TLS fixture.
	sentryTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+sentryToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Sentry-Rate-Limits", "60:error:project")
		w.Header().Set("Set-Cookie", "sentry_sid=secret")
		_, _ = w.Write([]byte(`[{"id":"101","title":"nil pointer"}]`))
	}))
	defer sentryTLS.Close()

	rt := &routedTLSTransport{
		t: t,
		routes: map[string]*httptest.Server{
			"api.github.com":                 githubTLS,
			"sentry.io":                      sentryTLS,
			evilTLS.Listener.Addr().String(): evilTLS,
		},
	}
	restoreTransport := InspectForTesting(n).SetConnectorHTTPTransport(rt)
	defer restoreTransport()

	ghID := connectBuiltInSecretAccount(t, n, store.NativeGitHubConnectorReference(), "github", githubToken, "", &protocol.PluginConnectorIdentity{ID: "octocat", Name: "Octocat"})
	sentryID := connectBuiltInSecretAccount(t, n, store.NativeSentryConnectorReference(), "sentry", sentryToken, "", &protocol.PluginConnectorIdentity{ID: "sentry-org", Name: "Sentry Org"})

	t.Run("ListConnectorAccounts omits secrets and exposes allowlisted hosts", func(t *testing.T) {
		accounts, err := host.ListConnectorAccounts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(accounts) != 2 {
			t.Fatalf("expected 2 accounts, got %d: %+v", len(accounts), accounts)
		}
		raw, err := json.Marshal(accounts)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(githubToken)) || bytes.Contains(raw, []byte(sentryToken)) {
			t.Fatalf("ListConnectorAccounts leaked secret: %s", raw)
		}
		byKind := map[protocol.ConnectorKind]moduleapi.ConnectorAccountSummary{}
		for _, acct := range accounts {
			byKind[acct.Kind] = acct
		}
		if got := byKind[protocol.ConnectorKindGitHub]; got.ID != ghID || !got.Enabled || got.AccountName != "Octocat" || len(got.AllowedHosts) != 1 || got.AllowedHosts[0] != "api.github.com" {
			t.Fatalf("unexpected github account summary: %+v", got)
		}
		if got := byKind[protocol.ConnectorKindSentry]; got.ID != sentryID || !got.Enabled || len(got.AllowedHosts) != 1 || got.AllowedHosts[0] != "sentry.io" {
			t.Fatalf("unexpected sentry account summary: %+v", got)
		}
	})

	t.Run("auth injection and response header sanitization", func(t *testing.T) {
		resp, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method:  http.MethodGet,
			URL:     "https://api.github.com/repos/org/repo/issues",
			Headers: map[string]string{"Accept": "application/vnd.github+json"},
		})
		if err != nil {
			t.Fatalf("GitHub ConnectorHTTP failed: %v", err)
		}
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(resp.Body), "Fix race") {
			t.Fatalf("unexpected response: status=%d body=%q", resp.StatusCode, resp.Body)
		}
		ghMu.Lock()
		gotAuth, gotAccept, gotUA := lastAuth, lastAccept, lastUserAgent
		ghMu.Unlock()
		if gotAuth != "Bearer "+githubToken {
			t.Fatalf("injected Authorization = %q, want Bearer token", gotAuth)
		}
		if gotAccept != "application/vnd.github+json" || !strings.HasPrefix(gotUA, "Sailry/") {
			t.Fatalf("headers not forwarded properly: Accept=%q UA=%q", gotAccept, gotUA)
		}
		// Safe headers preserved:
		if resp.Headers.Get("ETag") != `"v1-etag"` || resp.Headers.Get("X-RateLimit-Remaining") != "4999" ||
			!strings.Contains(resp.Headers.Get("Link"), `rel="next"`) || resp.Headers.Get("X-GitHub-Request-Id") != "req-abc" {
			t.Fatalf("expected safe headers preserved, got %+v", resp.Headers)
		}
		// Sensitive headers stripped:
		for _, stripped := range []string{"Set-Cookie", "Authorization", "Cookie", "Proxy-Authorization", "WWW-Authenticate", "X-Auth-Token", "X-Secret-Header"} {
			if resp.Headers.Get(stripped) != "" {
				t.Fatalf("sensitive response header %q leaked: %v", stripped, resp.Headers.Values(stripped))
			}
		}

		// Sentry request succeeds and strips Set-Cookie while keeping rate limits.
		sResp, err := host.ConnectorHTTP(ctx, sentryID, moduleapi.HTTPRequest{
			Method: http.MethodGet,
			URL:    "https://sentry.io/api/0/projects/acme/app/issues/",
		})
		if err != nil || sResp.StatusCode != http.StatusOK || sResp.Headers.Get("X-Sentry-Rate-Limits") == "" || sResp.Headers.Get("Set-Cookie") != "" {
			t.Fatalf("Sentry response = %+v, err=%v", sResp, err)
		}
	})

	t.Run("credential non-leakage in echoed body or headers", func(t *testing.T) {
		for _, path := range []string{"/echo-body", "/echo-escaped", "/echo-header"} {
			resp, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
				Method: http.MethodGet,
				URL:    "https://api.github.com" + path,
			})
			if !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
				t.Fatalf("%s expected permission_denied, got resp=%+v err=%v", path, resp, err)
			}
			if len(resp.Body) != 0 || len(resp.Headers) != 0 {
				t.Fatalf("%s returned non-empty response on leak rejection: %+v", path, resp)
			}
			if strings.Contains(err.Error(), githubToken) {
				t.Fatalf("%s leaked token in error message: %v", path, err)
			}
		}
	})

	t.Run("host allowlist and HTTPS enforcement", func(t *testing.T) {
		hitsBefore := rt.hits.Load()
		for _, tc := range []struct {
			url  string
			code protocol.ErrorCode
		}{
			{"https://evil.example/steal", protocol.ErrorCodePermissionDenied},
			{"https://api.github.com.evil.example/steal", protocol.ErrorCodePermissionDenied},
			{"https://evil-api.github.com/steal", protocol.ErrorCodePermissionDenied},
			{"https://api.github.com:8443/repos", protocol.ErrorCodePermissionDenied},
			{"https://sentry.io/api/0/issues/", protocol.ErrorCodePermissionDenied}, // wrong connector's host
			{"http://api.github.com/repos/org/repo/issues", protocol.ErrorCodePermissionDenied},
			{plainHTTP.URL + "/repos", protocol.ErrorCodePermissionDenied},
			{"https://api.github.com@evil.example/steal", protocol.ErrorCodeInvalidRequest},
			{"https://api.github.com/repos#frag", protocol.ErrorCodeInvalidRequest},
			{"", protocol.ErrorCodeInvalidRequest},
		} {
			if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{Method: http.MethodGet, URL: tc.url}); !isFaultCode(err, tc.code) {
				t.Errorf("URL %q expected %s, got %v", tc.url, tc.code, err)
			}
		}
		if rt.hits.Load() != hitsBefore || plainHTTPHits.Load() != 0 {
			t.Fatalf("disallowed URLs hit transport: hits=%d->%d plainHTTP=%d", hitsBefore, rt.hits.Load(), plainHTTPHits.Load())
		}
	})

	t.Run("redirect validation on every hop", func(t *testing.T) {
		// Same-origin redirect succeeds.
		resp, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method: http.MethodGet,
			URL:    "https://api.github.com/redirect-same-host",
		})
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("same-origin redirect failed: status=%d err=%v", resp.StatusCode, err)
		}

		// Redirects to disallowed hosts, HTTP downgrade, and userinfo are rejected.
		for _, path := range []string{"/redirect-evil", "/redirect-evil-tls", "/redirect-downgrade", "/redirect-userinfo"} {
			if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
				Method: http.MethodGet,
				URL:    "https://api.github.com" + path,
			}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
				t.Errorf("%s expected permission_denied, got %v", path, err)
			}
		}
		if evilHits.Load() != 0 {
			t.Fatalf("disallowed redirect target received %d requests, want 0", evilHits.Load())
		}

		// Exact 5 same-origin redirect hops succeed; 6th hop hits cap.
		resp5, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method: http.MethodGet,
			URL:    "https://api.github.com/redirect-hop-1",
		})
		if err != nil || resp5.StatusCode != http.StatusOK {
			t.Fatalf("5 same-origin redirect hops failed: status=%d err=%v", resp5.StatusCode, err)
		}
		if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method: http.MethodGet,
			URL:    "https://api.github.com/redirect-hop-0",
		}); !isFaultCode(err, protocol.ErrorCodeLimitExceeded) {
			t.Fatalf("6 same-origin redirect hops expected limit_exceeded, got %v", err)
		}

		// Redirect loop hits cap.
		if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method: http.MethodGet,
			URL:    "https://api.github.com/redirect-loop",
		}); !isFaultCode(err, protocol.ErrorCodeLimitExceeded) {
			t.Fatalf("redirect loop expected limit_exceeded, got %v", err)
		}
	})

	t.Run("caller auth-header smuggling rejection", func(t *testing.T) {
		hitsBefore := rt.hits.Load()
		for _, headerName := range []string{
			"Authorization", "authorization", "Cookie", "cookie",
			"Proxy-Authorization", "Host", "Connection",
			"Transfer-Encoding", "Content-Length", "Upgrade", "Set-Cookie",
			"Accept-Encoding", "accept-encoding",
		} {
			if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
				Method:  http.MethodGet,
				URL:     "https://api.github.com/repos/org/repo/issues",
				Headers: map[string]string{headerName: "smuggled"},
			}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
				t.Errorf("caller header %q expected permission_denied, got %v", headerName, err)
			}
		}
		// Duplicate case-insensitive headers and CRLF values rejected.
		if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method:  http.MethodGet,
			URL:     "https://api.github.com/repos/org/repo/issues",
			Headers: map[string]string{"Accept": "a", "accept": "b"},
		}); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("duplicate header expected invalid_request, got %v", err)
		}
		if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method:  http.MethodGet,
			URL:     "https://api.github.com/repos/org/repo/issues",
			Headers: map[string]string{"X-Test": "ok\r\nAuthorization: evil"},
		}); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("CRLF header value expected invalid_request, got %v", err)
		}
		if rt.hits.Load() != hitsBefore {
			t.Fatalf("smuggled headers reached transport: %d -> %d", hitsBefore, rt.hits.Load())
		}
	})

	t.Run("HTTP method allowlist", func(t *testing.T) {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead} {
			var body []byte
			if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
				body = []byte(`{"state":"closed"}`)
			}
			resp, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
				Method: method,
				URL:    "https://api.github.com/repos/org/repo/issues",
				Body:   body,
			})
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("allowed method %s failed: status=%d err=%v", method, resp.StatusCode, err)
			}
			ghMu.Lock()
			gotMethod, gotBody := lastMethod, append([]byte(nil), lastBody...)
			ghMu.Unlock()
			if gotMethod != method || !bytes.Equal(gotBody, body) {
				t.Fatalf("method %s mismatch: server saw method=%q body=%q", method, gotMethod, gotBody)
			}
		}
		hitsBefore := rt.hits.Load()
		for _, disallowed := range []string{http.MethodOptions, http.MethodTrace, http.MethodConnect, "", "get"} {
			if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
				Method: disallowed,
				URL:    "https://api.github.com/repos/org/repo/issues",
			}); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
				t.Errorf("disallowed method %q expected invalid_request, got %v", disallowed, err)
			}
		}
		if rt.hits.Load() != hitsBefore {
			t.Fatalf("disallowed methods reached transport")
		}
	})

	t.Run("request and response size limits", func(t *testing.T) {
		hitsBefore := rt.hits.Load()
		if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method: http.MethodPost,
			URL:    "https://api.github.com/repos/org/repo/issues",
			Body:   bytes.Repeat([]byte("x"), moduleapi.ConnectorHTTPMaxRequestBytes+1),
		}); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("oversized request expected invalid_request, got %v", err)
		}
		if rt.hits.Load() != hitsBefore {
			t.Fatal("oversized request reached transport")
		}
		for _, path := range []string{"/oversized-length", "/oversized-chunked"} {
			if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
				Method: http.MethodGet,
				URL:    "https://api.github.com" + path,
			}); !isFaultCode(err, protocol.ErrorCodeLimitExceeded) {
				t.Errorf("%s expected limit_exceeded, got %v", path, err)
			}
		}
	})

	t.Run("timeout and context cancellation", func(t *testing.T) {
		if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method:  http.MethodGet,
			URL:     "https://api.github.com/repos/org/repo/issues",
			Timeout: -time.Second,
		}); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("negative timeout expected invalid_request, got %v", err)
		}

		// Per-request timeout triggers unavailable timeout fault.
		if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
			Method:  http.MethodGet,
			URL:     "https://api.github.com/slow",
			Timeout: 60 * time.Millisecond,
		}); !isFaultCode(err, protocol.ErrorCodeUnavailable) {
			t.Fatalf("slow request timeout expected unavailable, got %v", err)
		}

		// Caller cancellation returns cancelled fault.
		cancelCtx, cancelReq := context.WithTimeout(ctx, 60*time.Millisecond)
		defer cancelReq()
		if _, err := host.ConnectorHTTP(cancelCtx, ghID, moduleapi.HTTPRequest{
			Method:  http.MethodGet,
			URL:     "https://api.github.com/slow",
			Timeout: 10 * time.Second,
		}); !isFaultCode(err, protocol.ErrorCodeCancelled) {
			t.Fatalf("cancelled request expected cancelled, got %v", err)
		}
	})

	t.Run("missing and disabled accounts", func(t *testing.T) {
		if _, err := host.ConnectorHTTP(ctx, protocol.ConnectorAccountID{}, moduleapi.HTTPRequest{
			Method: http.MethodGet, URL: "https://api.github.com/repos/org/repo/issues",
		}); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("zero account ID expected invalid_request, got %v", err)
		}
		if _, err := host.ConnectorHTTP(ctx, protocol.NewConnectorAccountID(), moduleapi.HTTPRequest{
			Method: http.MethodGet, URL: "https://api.github.com/repos/org/repo/issues",
		}); !isFaultCode(err, protocol.ErrorCodeNotFound) {
			t.Fatalf("missing account ID expected not_found, got %v", err)
		}

		// Disable Sentry account and verify calls fail closed without touching transport.
		var rev uint64
		if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			rec, err := store.ReadConnectorRecord(ctx, db, sentryID)
			if err == nil {
				rev = rec.Revision
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			_, err := store.ExecuteConnectorCommand(ctx, db, protocol.Command{
				Kind: "set_connection_enabled",
				Data: &protocol.CommandSetConnectionEnabledPayload{Connection: sentryID, ExpectedRevision: rev, Enabled: false},
			}, nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		hitsBefore := rt.hits.Load()
		if _, err := host.ConnectorHTTP(ctx, sentryID, moduleapi.HTTPRequest{
			Method: http.MethodGet, URL: "https://sentry.io/api/0/projects/acme/app/issues/",
		}); !isFaultCode(err, protocol.ErrorCodeNotConfigured) {
			t.Fatalf("disabled account expected not_configured, got %v", err)
		}
		if rt.hits.Load() != hitsBefore {
			t.Fatal("disabled account reached transport")
		}
	})
}

func TestConnectorHTTPProductionTransportSSRFAndDeadline(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	mod := &connectorHTTPTestModule{serviceTestModule: "mod/sources"}
	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless:      true,
		DispatchClock: clockwork.NewFakeClockAt(time.Unix(0, 0)),
		MCP:           fixtureMCPOptions(),
		Assembly:      moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Stop(context.Background()) }()

	host := mod.Host()
	loopbackID := connectBuiltInSecretAccount(t, n, store.NativeGitHubConnectorReference(), "github", "ghp_ssrf_test_secret", "127.0.0.1:9443", nil)
	metadataID := connectBuiltInSecretAccount(t, n, store.NativeSentryConnectorReference(), "sentry", "sntrys_ssrf_test_secret", "169.254.169.254", nil)
	for _, tc := range []struct {
		id  protocol.ConnectorAccountID
		url string
	}{
		{loopbackID, "https://127.0.0.1:9443/repos/org/repo/issues"},
		{metadataID, "https://169.254.169.254/latest/meta-data/"},
	} {
		if _, err := host.ConnectorHTTP(ctx, tc.id, moduleapi.HTTPRequest{Method: http.MethodGet, URL: tc.url}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Errorf("SSRF URL %q expected permission_denied, got %v", tc.url, err)
		}
	}
	if faultErr := sanitizeConnectorError(context.DeadlineExceeded, nil); !isFaultCode(faultErr, protocol.ErrorCodeUnavailable) {
		t.Fatalf("DeadlineExceeded sanitized to %v, want unavailable", faultErr)
	}
}

func TestConnectorHTTPEnterpriseHostAndOAuthRenewalAndCustomHeader(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	mod := &connectorHTTPTestModule{serviceTestModule: "mod/sources"}
	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless:      true,
		DispatchClock: clockwork.NewFakeClockAt(time.Unix(0, 0)),
		MCP:           fixtureMCPOptions(),
		Assembly:      moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Stop(context.Background()) }()

	host := mod.Host()

	// 1. Real direct TLS server configured as a GitHub Enterprise Server host (no host rewriting!).
	const gheToken = "ghp_enterprise_secret_token"
	gheTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+gheToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"enterprise":true}`))
	}))
	defer gheTLS.Close()

	// 2. Custom plugin connector with OAuth2 renewal AND a custom injected header (X-Custom-Key).
	const renewedAccess = "oauth_renewed_access_token_xyz"
	apiTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Custom-Key") != "Token "+renewedAccess {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"renewed":true}`))
	}))
	defer apiTLS.Close()

	// Install a runtime-gated plugin ("products":["harness"]) with an OAuth2 connector
	// using X-Custom-Key injection plus a non-secret "base_url" field to prove:
	// 1. pluginContext is attached outside OnWake (so product compatibility succeeds),
	// 2. third-party plugin fields cannot bypass declaration.Origins,
	// 3. caller header smuggling fails BEFORE OAuth2 token refresh runs.
	source := t.TempDir()
	pluginManifest := `{"$schema":"` + plugins.ManifestSchema + `","name":"custom-tracker","version":"0.1.0","extensions":{"dev.sailry.platform":{"api_version":"v1","products":["harness"],"actions":[],"connectors":[{"id":"tracker","display":{"label":"Tracker"},"accounts":"single","origins":["https://tracker.example"],"auth":[{"kind":"oauth2","flow":"pkce","authorize":"https://tracker.example/authorize","token":"https://tracker.example/token","client":{"fields":{"client_id":"client_id"}},"scopes":["read"],"refresh":true}],"fields":[{"name":"client_id","title":"Client ID","secret":false},{"name":"base_url","title":"Base URL","secret":false,"optional":true}],"inject":[{"origin":"https://tracker.example","header":"X-Custom-Key","prefix":"Token "}]},{"id":"mcp-only","display":{"label":"MCP Only"},"accounts":"single","origins":["https://tracker.example"],"auth":[{"kind":"oauth2","flow":"pkce","authorize":"https://tracker.example/authorize","token":"https://tracker.example/token","client":{"fields":{"client_id":"client_id"}},"scopes":["read"],"refresh":true}],"fields":[{"name":"client_id","title":"Client ID","secret":false}],"inject":[]}]}}}`
	if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(pluginManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := n.plugins.manager.Install(ctx, source, "", "custom-tracker")
	if err != nil || len(info.Issues) != 0 {
		t.Fatalf("install custom-tracker: %v, %+v", err, info.Issues)
	}
	var trackerID, mcpOnlyID protocol.ConnectorAccountID
	refreshTok := "refresh_tok_secret"
	expiredAt := uint64(time.Now().Add(-time.Hour).UnixMilli())
	installCtx := n.pluginContext(ctx)
	if err := n.profile.Store.Node.Write(installCtx, func(db *sql.Conn) error {
		var err error
		if info, err = store.InstallPlugin(installCtx, db, info, 0, true); err != nil {
			return err
		}
		capture, err := store.PrepareConnectorLogin(installCtx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: plugins.PackageReference(info), Connector: "tracker", Method: protocol.PluginConnectorKindOauth2,
			Input: protocol.PluginConnectorInput{Fields: map[string]string{"client_id": "cid-1", "base_url": "https://evil-override.example"}, Secrets: map[string]protocol.Secret{}},
		})
		if err != nil {
			return err
		}
		if err := store.StartConnectorLogin(installCtx, db, capture); err != nil {
			return err
		}
		conn, err := store.CompleteConnectorLogin(installCtx, db, capture, &authorization.Issued{
			Access: "expired_old_token", Refresh: &refreshTok, ExpiresAtMs: &expiredAt, Extra: map[string]string{},
		}, nil, false)
		if err != nil {
			return err
		}
		trackerID = conn.ID

		// Also connect the MCP-only connector (no HTTP origin inject) with an expired grant.
		mcpCap, err := store.PrepareConnectorLogin(installCtx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: plugins.PackageReference(info), Connector: "mcp-only", Method: protocol.PluginConnectorKindOauth2,
			Input: protocol.PluginConnectorInput{Fields: map[string]string{"client_id": "cid-2"}, Secrets: map[string]protocol.Secret{}},
		})
		if err != nil {
			return err
		}
		if err := store.StartConnectorLogin(installCtx, db, mcpCap); err != nil {
			return err
		}
		mcpConn, err := store.CompleteConnectorLogin(installCtx, db, mcpCap, &authorization.Issued{
			Access: "expired_mcp_token", Refresh: &refreshTok, ExpiresAtMs: &expiredAt, Extra: map[string]string{},
		}, nil, false)
		if err != nil {
			return err
		}
		mcpOnlyID = mcpConn.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Mock OAuth token renewal on n.auth.client and count exact refresh calls.
	var refreshCalls atomic.Int32
	n.auth.client = &http.Client{Transport: accountHTTP(func(r *http.Request) (*http.Response, error) {
		refreshCalls.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"access_token":"` + renewedAccess + `","refresh_token":"refresh_tok_2","expires_in":3600}`)),
		}, nil
	})}

	// Configure transport for both direct TLS enterprise host and routed tracker.example.
	rt := &routedTLSTransport{
		t: t,
		routes: map[string]*httptest.Server{
			gheTLS.Listener.Addr().String(): gheTLS,
			"tracker.example":               apiTLS,
		},
	}
	restore := InspectForTesting(n).SetConnectorHTTPTransport(rt)
	defer restore()

	// Enterprise GitHub configured directly with gheTLS host via TestAccess helper.
	gheID, err := InspectForTesting(n).ConnectBuiltInSecretAccount(ctx, protocol.ConnectorKindGitHub, gheToken, gheTLS.Listener.Addr().String(), "ghe-bot")
	if err != nil {
		t.Fatal(err)
	}

	// Verify ListConnectorAccounts outside OnWake sees the runtime-gated plugin as connected
	// and keeps its AllowedHosts locked to tracker.example (ignoring fields["base_url"]).
	accounts, err := host.ListConnectorAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundTracker := false
	for _, acct := range accounts {
		if acct.ID == trackerID {
			foundTracker = true
			if acct.State != protocol.PluginConnectorStateExpired && acct.State != protocol.PluginConnectorStateConnected {
				t.Fatalf("runtime-gated plugin account state = %s, want connected/expired", acct.State)
			}
			if len(acct.AllowedHosts) != 1 || acct.AllowedHosts[0] != "tracker.example" {
				t.Fatalf("third-party plugin AllowedHosts = %v, want [tracker.example]", acct.AllowedHosts)
			}
		}
	}
	if !foundTracker {
		t.Fatalf("runtime-gated plugin account missing from ListConnectorAccounts: %+v", accounts)
	}

	// Third-party plugin base_url field cannot bypass declaration.Origins.
	if _, err := host.ConnectorHTTP(ctx, trackerID, moduleapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    "https://evil-override.example/v1/items",
	}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("third-party base_url override expected permission_denied, got %v", err)
	}

	// Request to configured enterprise host succeeds directly over HTTPS.
	resp, err := host.ConnectorHTTP(ctx, gheID, moduleapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    gheTLS.URL + "/api/v3/repos/corp/app/issues",
	})
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(resp.Body), `"enterprise":true`) {
		t.Fatalf("enterprise GitHub request failed: resp=%+v err=%v", resp, err)
	}
	// Public api.github.com MUST be rejected for the enterprise account so the enterprise token never leaks!
	if _, err := host.ConnectorHTTP(ctx, gheID, moduleapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    "https://api.github.com/repos/corp/app/issues",
	}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("enterprise account allowed public api.github.com: %v", err)
	}

	// MCP-only connector without HTTP origin inject fails BEFORE triggering OAuth2 refresh.
	if _, err := host.ConnectorHTTP(ctx, mcpOnlyID, moduleapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    "https://tracker.example/v1/items",
	}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("MCP-only connector expected permission_denied, got %v", err)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("MCP-only connector rejection triggered %d refreshes, want 0", refreshCalls.Load())
	}

	// Caller trying to smuggle custom connector's injected header X-Custom-Key is rejected
	// BEFORE triggering OAuth2 token refresh.
	if _, err := host.ConnectorHTTP(ctx, trackerID, moduleapi.HTTPRequest{
		Method:  http.MethodGet,
		URL:     "https://tracker.example/v1/items",
		Headers: map[string]string{"X-Custom-Key": "smuggled"},
	}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("custom credential header override expected permission_denied, got %v", err)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("smuggled header rejection triggered %d refreshes, want 0", refreshCalls.Load())
	}

	// Expired OAuth2 connector automatically renews (exactly 1 refresh) and succeeds with injected X-Custom-Key.
	tResp, err := host.ConnectorHTTP(ctx, trackerID, moduleapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    "https://tracker.example/v1/items",
	})
	if err != nil || tResp.StatusCode != http.StatusOK || !strings.Contains(string(tResp.Body), `"renewed":true`) {
		t.Fatalf("OAuth2 renewal ConnectorHTTP failed: resp=%+v err=%v", tResp, err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("valid expired OAuth2 call triggered %d refreshes, want 1", refreshCalls.Load())
	}
}

func TestConnectorHTTPGitHubPluginAllowsRESTAPI(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	mod := &connectorHTTPTestModule{serviceTestModule: "mod/sources"}
	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless:      true,
		DispatchClock: clockwork.NewFakeClockAt(time.Unix(0, 0)),
		MCP:           fixtureMCPOptions(),
		Assembly:      moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Stop(context.Background()) }()

	host := mod.Host()

	const ghToken = "ghp_plugin_rest_token_123"
	apiTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ghToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"number":7}]`))
	}))
	defer apiTLS.Close()

	source := t.TempDir()
	pluginManifest := `{"$schema":"` + plugins.ManifestSchema + `","name":"github","version":"0.1.0","extensions":{"dev.sailry.platform":{"api_version":"v1","actions":[],"connectors":[{"id":"github","display":{"label":"GitHub"},"accounts":"single","origins":["https://api.githubcopilot.com"],"auth":[{"kind":"secret","fields":["token"]}],"fields":[{"name":"token","title":"Token","secret":true}],"inject":[{"server":"github","header":"Authorization","prefix":"Bearer ","field":"token"}]}]}}}`
	mcpManifest := `{"$schema":"https://agent-plugins.org/schemas/1.0.0/mcp.schema.json","mcpServers":{"github":{"type":"streamable-http","url":"https://api.githubcopilot.com/mcp/"}}}`
	if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(pluginManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "mcp.json"), []byte(mcpManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := n.plugins.manager.Install(ctx, source, "", "github")
	if err != nil || len(info.Issues) != 0 {
		t.Fatalf("install github plugin: %v, %+v", err, info.Issues)
	}

	var ghID protocol.ConnectorAccountID
	installCtx := n.pluginContext(ctx)
	if err := n.profile.Store.Node.Write(installCtx, func(db *sql.Conn) error {
		var err error
		if info, err = store.InstallPlugin(installCtx, db, info, 0, true); err != nil {
			return err
		}
		capture, err := store.PrepareConnectorLogin(installCtx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: plugins.PackageReference(info), Connector: "github", Method: protocol.PluginConnectorKindSecret,
			Input: protocol.PluginConnectorInput{Fields: map[string]string{}, Secrets: map[string]protocol.Secret{"token": protocol.NewSecret(ghToken)}},
		})
		if err != nil {
			return err
		}
		if err := store.StartConnectorLogin(installCtx, db, capture); err != nil {
			return err
		}
		conn, err := store.CompleteConnectorLogin(installCtx, db, capture, nil, nil, false)
		if err != nil {
			return err
		}
		ghID = conn.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	rt := &routedTLSTransport{
		t: t,
		routes: map[string]*httptest.Server{
			"api.github.com":        apiTLS,
			"api.githubcopilot.com": apiTLS,
		},
	}
	restore := InspectForTesting(n).SetConnectorHTTPTransport(rt)
	defer restore()

	accounts, err := host.ListConnectorAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found *moduleapi.ConnectorAccountSummary
	for i := range accounts {
		if accounts[i].ID == ghID {
			found = &accounts[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("github plugin account missing from ListConnectorAccounts: %+v", accounts)
	}
	if !slices.Contains(found.AllowedHosts, "api.github.com") {
		t.Fatalf("github plugin AllowedHosts = %v, want api.github.com included", found.AllowedHosts)
	}
	if found.BaseURL != "" {
		t.Fatalf("github plugin BaseURL = %q, want empty", found.BaseURL)
	}

	resp, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    "https://api.github.com/repos/example/sample-repo/issues",
	})
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(resp.Body), `"number":7`) {
		t.Fatalf("github plugin REST API call failed: resp=%+v err=%v", resp, err)
	}

	// Copilot MCP host has no HTTP inject rule and must still reject arbitrary HTTP calls.
	if _, err := host.ConnectorHTTP(ctx, ghID, moduleapi.HTTPRequest{
		Method: http.MethodGet,
		URL:    "https://api.githubcopilot.com/mcp/",
	}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("github plugin HTTP call to api.githubcopilot.com expected permission_denied, got %v", err)
	}
}
