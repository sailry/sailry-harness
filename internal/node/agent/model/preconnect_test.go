package model

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitWarm(t *testing.T, p *preconnectPool, u *url.URL, ready bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		entry := p.entries[originKey(u)]
		ok := entry == nil && !ready || entry != nil && entry.conn != nil && ready
		p.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("preconnect ready=%t timed out", ready)
}

func TestPreconnectNegotiatesWithoutInference(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(map[bool]string{true: "h2", false: "http1"}[h2], func(t *testing.T) {
			var accepts, calls atomic.Int32
			s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "POST" || r.URL.Path != "/v1/responses" || (r.ProtoMajor == 2) != h2 {
					t.Errorf("unexpected request %s %s %s", r.Method, r.URL, r.Proto)
				}
				io.WriteString(w, "ok")
			}))
			s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateNew {
					accepts.Add(1)
				}
			}
			s.EnableHTTP2 = h2
			s.StartTLS()
			defer s.Close()
			tr := modelTransport().Clone()
			tr.Proxy = nil
			tr.TLSClientConfig = s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
			defer tr.CloseIdleConnections()
			var pool preconnectPool
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			u, _ := url.Parse(s.URL + "/v1")
			for range 12 {
				pool.start(ctx, tr, u)
			}
			waitWarm(t, &pool, u, true)
			if calls.Load() != 0 || accepts.Load() != 1 {
				t.Fatal("warmup sent a request or dialed twice")
			}
			for range 2 {
				req, _ := http.NewRequestWithContext(ctx, "POST", s.URL+"/v1/responses", strings.NewReader("{}"))
				pool.start(ctx, tr, req.URL)
				res, err := pool.roundTrip(tr, req)
				if err != nil {
					t.Fatal(err)
				}
				io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
			if calls.Load() != 2 || accepts.Load() != 1 {
				t.Fatalf("requests=%d connections=%d", calls.Load(), accepts.Load())
			}
			cancel()
			waitWarm(t, &pool, u, false)
		})
	}
}

func TestPreconnectDoesNotBlockSend(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer s.Close()
	started := make(chan struct{})
	var dials atomic.Int32
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if dials.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	defer tr.CloseIdleConnections()
	var pool preconnectPool
	u, _ := url.Parse(s.URL)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pool.start(ctx, tr, u)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("missing dial")
	}
	send, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	req, _ := http.NewRequestWithContext(send, "POST", s.URL, nil)
	res, err := pool.roundTrip(tr, req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	cancel()
	waitWarm(t, &pool, u, false)
	pool.start(t.Context(), tr, u)
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if len(pool.entries) != 0 {
		t.Fatal("already connected origin was warmed again")
	}
}

func TestPreconnectRespectsProxyChange(t *testing.T) {
	var direct, proxied atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		direct.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer service.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxy.Close()
	u, _ := url.Parse(service.URL)
	proxyURL, _ := url.Parse(proxy.URL)
	var useProxy atomic.Bool
	tr := &http.Transport{Proxy: func(*http.Request) (*url.URL, error) {
		if useProxy.Load() {
			return proxyURL, nil
		}
		return nil, nil
	}}
	defer tr.CloseIdleConnections()
	var p preconnectPool
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p.start(ctx, tr, u)
	waitWarm(t, &p, u, true)
	useProxy.Store(true)
	req, _ := http.NewRequestWithContext(ctx, "POST", service.URL, nil)
	res, err := p.roundTrip(tr, req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if direct.Load() != 0 || proxied.Load() != 1 {
		t.Fatal("bypassed current proxy")
	}
	cancel()
	waitWarm(t, &p, u, false)
}

func TestPreconnectSDKUsesReadyConnection(t *testing.T) {
	var accepts, calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected model request %s %s", r.Method, r.URL)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			accepts.Add(1)
		}
	}
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	u, _ := url.Parse(server.URL + "/v1")
	Preconnect(ctx, u.String())
	waitWarm(t, &modelConnections, u, true)
	if calls.Load() != 0 {
		t.Fatal("preconnect submitted a request")
	}
	client, err := newSDK(ctx, transportConfig{Kind: "chat", Model: "fixture", Endpoint: u.String()})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", u.String()+"/chat/completions", strings.NewReader("{}"))
	res, err := client.(*sdkModel).client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if calls.Load() != 1 || accepts.Load() != 1 {
		t.Fatalf("requests=%d connections=%d", calls.Load(), accepts.Load())
	}
	cancel()
	waitWarm(t, &modelConnections, u, false)
}
