package model

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	modelIdleTimeout = 30 * time.Second
	maxWarmOrigins   = 6
)

var modelConnections preconnectPool

// NewClientConn negotiates TLS and HTTP without sending an API request. Go
// keeps these connections outside the ordinary Transport cache, so reserve
// them explicitly and let the regular pool handle misses and concurrent work.
type preconnectPool struct {
	mu      sync.Mutex
	entries map[warmOrigin]*warmEntry
	recent  map[warmOrigin]time.Time
}

type warmEntry struct {
	conn  *http.ClientConn
	proxy string
	idle  *time.Timer
	stop  func() bool
}

// Preconnect schedules a connection for a saved, native provider without
// waiting for DNS, proxy selection or the handshake on the command lane.
func Preconnect(owner context.Context, endpointURL string) {
	u, err := endpoint(endpointURL)
	if err != nil || owner.Err() != nil {
		return
	}
	modelConnections.start(owner, modelTransport(), u)
}

type warmOrigin struct {
	scheme, address string
}

func originKey(u *url.URL) warmOrigin {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return warmOrigin{u.Scheme, net.JoinHostPort(strings.ToLower(u.Hostname()), port)}
}

func proxyFor(t *http.Transport, r *http.Request) (*url.URL, error) {
	if t.Proxy == nil {
		return nil, nil
	}
	return t.Proxy(r)
}

func proxyKey(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.String()
}

func (p *preconnectPool) start(owner context.Context, transport *http.Transport, u *url.URL) {
	key := originKey(u)
	p.mu.Lock()
	if old := p.entries[key]; old != nil && old.conn != nil && old.conn.Err() != nil {
		old.stop()
		old.idle.Stop()
		delete(p.entries, key)
	}
	if len(p.entries) >= maxWarmOrigins || p.entries[key] != nil || time.Since(p.recent[key]) < modelIdleTimeout {
		p.mu.Unlock()
		return
	}
	if p.entries == nil {
		p.entries = make(map[warmOrigin]*warmEntry)
	}
	entry := new(warmEntry)
	p.entries[key] = entry
	p.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(owner, 5*time.Second)
		defer cancel()
		proxy, err := proxyFor(transport, (&http.Request{URL: u, Method: http.MethodGet}).WithContext(ctx))
		var conn *http.ClientConn
		if err == nil && ctx.Err() == nil {
			// Pin the proxy selected for the full endpoint (including its port).
			dial := transport.Clone()
			dial.Proxy = http.ProxyURL(proxy)
			conn, err = dial.NewClientConn(ctx, u.Scheme, key.address)
		}
		p.mu.Lock()
		if err != nil || ctx.Err() != nil || time.Since(p.recent[key]) < modelIdleTimeout {
			delete(p.entries, key)
			p.mu.Unlock()
			if conn != nil {
				conn.Close()
			}
			return
		}
		entry.conn, entry.proxy = conn, proxyKey(proxy)
		expire := func() { p.expire(key, entry) }
		entry.idle = time.AfterFunc(modelIdleTimeout, expire)
		entry.stop = context.AfterFunc(owner, expire)
		p.mu.Unlock()
	}()
}

func (p *preconnectPool) expire(key warmOrigin, e *warmEntry) {
	p.mu.Lock()
	if p.entries[key] != e {
		p.mu.Unlock()
		return
	}
	if e.conn.InFlight() > 0 {
		e.idle.Reset(modelIdleTimeout)
		p.mu.Unlock()
		return
	}
	delete(p.entries, key)
	e.stop()
	e.idle.Stop()
	p.mu.Unlock()
	e.conn.Close()
}

func (p *preconnectPool) roundTrip(t *http.Transport, req *http.Request) (*http.Response, error) {
	key := originKey(req.URL)
	p.mu.Lock()
	e := p.entries[key]
	ready := e != nil && e.conn != nil
	p.mu.Unlock()
	if ready {
		proxy, err := proxyFor(t, req)
		p.mu.Lock()
		if err == nil && p.entries[key] == e && e.proxy == proxyKey(proxy) && e.conn.Reserve() == nil {
			e.idle.Reset(modelIdleTimeout)
			p.mu.Unlock()
			// Never replay a submitted inference on another connection.
			return e.conn.RoundTrip(req)
		}
		p.mu.Unlock()
	}
	res, err := t.RoundTrip(req)
	if err == nil && !res.Close {
		p.mu.Lock()
		if p.recent == nil || len(p.recent) >= 64 {
			p.recent = make(map[warmOrigin]time.Time)
		}
		p.recent[key] = time.Now()
		p.mu.Unlock()
	}
	return res, err
}
