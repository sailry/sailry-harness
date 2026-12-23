package live

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAuthorizationFixedPortCallback(t *testing.T) {
	for _, test := range []struct {
		name, path string
		manual     bool
		localhost  bool
	}{
		{"localhost with pasted fallback", "/auth/callback", true, true},
		{"another callback path with pasted fallback", "/callback", true, true},
		{"numeric loopback with pasted fallback", "/auth/callback", true, false},
		{"automatic callback", "/auth/callback", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			reserved, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := uint16(reserved.Addr().(*net.TCPAddr).Port)
			if err := reserved.Close(); err != nil {
				t.Fatal(err)
			}
			host := "127.0.0.1"
			if test.localhost {
				host = "localhost"
			}
			expected := fmt.Sprintf("http://%s:%d%s", host, port, test.path)
			declaration := protocol.PluginModelAuthCallback{Path: test.path, Port: &port, RedirectUri: &expected, Manual: test.manual, AllowLocalhost: test.localhost}
			presentation := &protocol.PluginModelAuthPresentation{Kind: "script", Data: protocol.PluginModelAuthPresentationScriptPayload{Callback: &declaration}}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			catalog := i18n.New().WithProductName(func(string) string { return "A <Demo>" })
			redirect, returned, manual, err := localAuthorization(ctx, presentation, "zh-CN", catalog, nil)
			if err != nil || redirect == nil || returned == nil || manual {
				t.Fatalf("fixed callback: redirect=%v listener=%v manual=%v error=%v", redirect, returned != nil, manual, err)
			}
			if *redirect != expected || authorization.ValidateRedirect(*redirect, declaration) != nil {
				t.Fatalf("callback does not match the provider's declared redirect: %s", *redirect)
			}
			transport := &http.Transport{}
			defer transport.CloseIdleConnections()
			browser := &http.Client{Transport: transport, Timeout: 5 * time.Second}
			response, err := browser.Get(expected + "?code=fixture-code&state=fixture-proof")
			if err != nil {
				t.Fatal(err)
			}
			body, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != http.StatusOK || readErr != nil {
				t.Fatalf("callback response: %d", response.StatusCode)
			}
			if response.Header.Get("Content-Type") != "text/html; charset=utf-8" || response.Header.Get("Cache-Control") != "no-store" ||
				!strings.Contains(string(body), "<title>A &lt;Demo&gt;</title>") || !strings.Contains(string(body), i18n.In("zh-CN", "authorization_callback_return", "app", "A &lt;Demo&gt;")) || strings.Contains(string(body), "fixture-code") || strings.Contains(string(body), "fixture-proof") {
				t.Fatal("callback did not return a private, localized browser landing page")
			}
			select {
			case callback := <-returned:
				fields, err := authorization.CallbackFields(callback, expected, "fixture-proof", false)
				if err != nil || fields["code"] != "fixture-code" {
					t.Fatalf("callback was not accepted by the authorization owner: %v", err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}

func TestAuthorizationOccupiedCallbackPort(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	redirect := fmt.Sprintf("http://localhost:%d/auth/callback", port)
	for _, manual := range []bool{true, false} {
		t.Run(fmt.Sprintf("manual=%t", manual), func(t *testing.T) {
			declaration := protocol.PluginModelAuthCallback{Path: "/auth/callback", Port: &port, RedirectUri: &redirect, Manual: manual, AllowLocalhost: true}
			presentation := &protocol.PluginModelAuthPresentation{Kind: "script", Data: protocol.PluginModelAuthPresentationScriptPayload{Callback: &declaration}}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			address, returned, fallback, err := localAuthorization(ctx, presentation, "en", i18n.New(), nil)
			if manual {
				if err != nil || address != nil || returned != nil || !fallback {
					t.Fatalf("occupied callback did not retain pasted fallback: redirect=%v listener=%v manual=%v error=%v", address, returned != nil, fallback, err)
				}
			} else if err == nil {
				t.Fatal("occupied callback without pasted support did not fail")
			}
		})
	}
}

func TestAuthorizationPasteOnlyCallback(t *testing.T) {
	redirect := "https://accounts.example.test/returned"
	declaration := protocol.PluginModelAuthCallback{Path: "/callback", RedirectUri: &redirect, Manual: true}
	presentation := &protocol.PluginModelAuthPresentation{Kind: "script", Data: protocol.PluginModelAuthPresentationScriptPayload{Callback: &declaration}}
	address, returned, manual, err := localAuthorization(t.Context(), presentation, "en", i18n.New(), nil)
	if err != nil || address != nil || returned != nil || !manual {
		t.Fatalf("paste-only callback changed: redirect=%v listener=%v manual=%v error=%v", address, returned != nil, manual, err)
	}
}

func TestProviderLoopbackCallback(t *testing.T) {
	for _, result := range []string{"code=accepted", "error=access_denied"} {
		t.Run(result, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			listener := &providerLoopback{}
			redirect, returned, manual, err := localAuthorization(ctx, callbackPresentation(), "en", i18n.New(), &liveAuthorization{loopback: listener, cancel: cancel})
			if err != nil || redirect == nil || manual || returned == nil {
				t.Fatalf("loopback listener did not start: %v", err)
			}
			target, err := url.Parse(*redirect)
			if err != nil || target.Hostname() != "127.0.0.1" || target.Port() == "" || target.Port() == "0" || target.Path != "/auth/callback" {
				t.Fatalf("unexpected redirect %q", *redirect)
			}
			browser := http.Client{Transport: &http.Transport{}, Timeout: time.Second}
			defer browser.CloseIdleConnections()
			request := func(host, path, query string, want int) {
				t.Helper()
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+target.Host+path+"?"+query, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Host = host
				response, err := browser.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				data, err := io.ReadAll(response.Body)
				if want == http.StatusOK && (strings.Contains(string(data), "class=\"cancel\"") != strings.HasPrefix(query, "error=") || !strings.Contains(response.Header.Get("Content-Security-Policy"), "script-src 'nonce-")) {
					t.Fatal("callback returned the wrong authorization state or browser policy")
				}
				if err != nil || response.StatusCode != want || strings.Contains(string(data), "proof") || strings.Contains(string(data), "accepted") || strings.Contains(string(data), "access_denied") {
					t.Fatalf("unexpected callback response or disclosure: %d, err=%v", response.StatusCode, err)
				}
			}
			good := result + "&state=proof"
			request(target.Host, target.Path, good, http.StatusBadRequest)
			authURL := "https://example.test/authorize?state=proof&redirect_uri="
			if listener.arm(authURL+url.QueryEscape(*redirect+"/other")) || !listener.arm(authURL+url.QueryEscape(*redirect)) || listener.arm(strings.Replace(authURL, "proof", "other", 1)+url.QueryEscape(*redirect)) {
				t.Fatal("listener did not bind the browser proof to its redirect")
			}
			request("localhost:"+target.Port(), target.Path, good, http.StatusBadRequest)
			request("example.test", target.Path, good, http.StatusBadRequest)
			request(target.Host, "/other", good, http.StatusBadRequest)
			request(target.Host, "/auth/%63allback", good, http.StatusBadRequest)
			for _, malformed := range []string{
				"state=proof", result, result + "&state=other", "code=&state=proof", "error=&state=proof",
				good + "&state=proof", good + "&code=other", good + "&error=other", good + "&x=1&x=2", good + "&x=%XX",
			} {
				request(target.Host, target.Path, malformed, http.StatusBadRequest)
			}
			request(target.Host, target.Path, good, http.StatusOK)
			select {
			case got := <-returned:
				if got != *redirect+"?"+good {
					t.Fatal("callback altered or consumed before the valid response")
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			// A successful response releases the ephemeral port even if
			// the caller has not yet ended its token request.
			for {
				conn, err := net.DialTimeout("tcp4", target.Host, 100*time.Millisecond)
				if err != nil {
					break
				}
				conn.Close()
				if ctx.Err() != nil {
					t.Fatal("callback listener outlived its result")
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}

func TestAuthorizationLandingPage(t *testing.T) {
	const product = "Demo <script> & {{app}}"
	catalog := i18n.New().WithProductName(func(string) string { return product })
	for _, locale := range i18n.Languages {
		for _, denied := range []bool{true, false} {
			body, policy := authorizationPage(locale, catalog, denied)
			heading := "authorization_callback_received"
			if denied {
				heading = "authorization_callback_cancelled"
			}
			if !strings.Contains(body, "<h1>"+catalog.In(locale, heading)+"</h1>") ||
				strings.Count(body, "Demo &lt;script&gt; &amp; {{app}}") != 3 ||
				strings.Contains(body, product) || !strings.Contains(body, "history.replaceState") ||
				!strings.Contains(body, "prefers-color-scheme:dark") {
				t.Fatalf("invalid localized landing page for %s, denied=%v", locale, denied)
			}
			_, part, ok := strings.Cut(body, "<script nonce=\"")
			nonce, _, _ := strings.Cut(part, "\"")
			if !ok || len(nonce) < 20 || strings.Count(body, "nonce=\""+nonce+"\"") != 2 || strings.Count(policy, "'nonce-"+nonce+"'") != 2 || !strings.Contains(policy, "default-src 'none'") {
				t.Fatal("inline resources must be restricted to this response")
			}
		}
	}
}
