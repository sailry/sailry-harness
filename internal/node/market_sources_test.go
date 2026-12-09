package node

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

func TestMarketHTTPPolicyAndProxy(t *testing.T) {
	t.Run("normalizedProxyAddr", func(t *testing.T) {
		cases := []struct {
			raw  string
			want string
		}{
			{"http://127.0.0.1:7890", "127.0.0.1:7890"},
			{"http://127.0.0.1", "127.0.0.1:80"},
			{"https://proxy.example.com", "proxy.example.com:443"},
			{"socks5://127.0.0.1", "127.0.0.1:1080"},
		}
		for _, tc := range cases {
			u, err := url.Parse(tc.raw)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.raw, err)
			}
			if got := normalizedProxyAddr(u); got != tc.want {
				t.Fatalf("normalizedProxyAddr(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		}
	})

	t.Run("validatePluginMarketHost rejects loopback and private IPs", func(t *testing.T) {
		for _, host := range []string{"127.0.0.1", "localhost", "10.0.0.1", "192.168.1.1", "169.254.169.254"} {
			if _, err := validatePluginMarketHost(t.Context(), host); err == nil {
				t.Fatalf("expected validatePluginMarketHost(%q) to fail", host)
			}
		}
	})

	t.Run("marketCheckRedirect blocks downgrade and cross-origin custom headers", func(t *testing.T) {
		orig, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://market.example.com/catalog.json", nil)
		httpTarget, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://market.example.com/catalog.json", nil)
		if err := marketCheckRedirect(httpTarget, []*http.Request{orig}); err == nil {
			t.Fatal("expected HTTPS->HTTP redirect downgrade to be rejected")
		}
		ctx := context.WithValue(t.Context(), marketReqPolicyKey{}, marketReqPolicy{customHeaders: true})
		otherHost, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://other.example.com/catalog.json", nil)
		if err := marketCheckRedirect(otherHost, []*http.Request{orig}); err == nil {
			t.Fatal("expected cross-origin redirect with custom headers to be rejected")
		}
		// Proxied -> direct (NO_PROXY) redirect must be rejected.
		trDirect := &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return nil, nil }}
		ctxProxied := context.WithValue(t.Context(), marketReqPolicyKey{}, marketReqPolicy{
			proxyAddr: "127.0.0.1:7890",
			transport: trDirect,
		})
		directTarget, _ := http.NewRequestWithContext(ctxProxied, http.MethodGet, "https://127.0.0.1:7890/catalog.json", nil)
		if err := marketCheckRedirect(directTarget, []*http.Request{orig}); err == nil {
			t.Fatal("expected proxied->direct redirect to be rejected")
		}
		// Direct -> proxied redirect must also be rejected.
		proxyURL, _ := url.Parse("http://127.0.0.1:7890")
		trProxied := &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return proxyURL, nil }}
		ctxDirect := context.WithValue(t.Context(), marketReqPolicyKey{}, marketReqPolicy{
			proxyAddr: "",
			transport: trProxied,
		})
		proxiedTarget, _ := http.NewRequestWithContext(ctxDirect, http.MethodGet, "https://example.com/catalog.json", nil)
		if err := marketCheckRedirect(proxiedTarget, []*http.Request{orig}); err == nil {
			t.Fatal("expected direct->proxied redirect to be rejected")
		}
	})
}
