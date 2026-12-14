package externalbrowser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"runtime"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	pairTab     = "\x00pair-active-tab"
	continueTab = "\x00bound-active-tab"
	tabExpired  = "tab authorization ended; close_session and request a new authorization"
)

func tabDenied(message string) error { return fault(protocol.ErrorCodePermissionDenied, message) }

// BrowserFor routes a deliberate pairing request and all subsequent calls in
// that conversation before installed-browser discovery or CDP/AppleScript.
func (b *Browsers) BrowserFor(id protocol.SessionID, action protocol.ExternalBrowserAction, raw json.RawMessage) (string, error) {
	if action == protocol.ExternalBrowserActionSwitchWindow {
		args, err := Validate(action, raw)
		if err != nil {
			return "", err
		}
		if handle, _ := args["handle"].(string); handle == "active-tab" {
			if len(args) != 1 || !b.Available() || b.options.DisableAttach || (runtime.GOOS != "darwin" && runtime.GOOS != "linux") {
				return "", tabDenied("active-tab pairing is disabled or unavailable on this Node")
			}
			return pairTab, nil
		}
	}
	b.mu.Lock()
	current := b.sessions[id]
	bound := current != nil && current.tabOnly
	b.mu.Unlock()
	if bound {
		return continueTab, nil
	}
	return b.Browser()
}

// One listener, one accepted connection, no reconnect. The slot serializes
// calls; close may interrupt an in-flight handshake or command concurrently.
type tabGrant struct {
	code    string
	ready   chan struct{}
	mu      sync.Mutex
	closed  bool
	conn    net.Conn
	control bool
	expires time.Time
	seq     int
	stop    func()
}

func (b *Browsers) startTab() (*session, error) {
	var token [16]byte
	rand.Read(token[:])
	g := &tabGrant{code: hex.EncodeToString(token[:]), ready: make(chan struct{})}
	listener, cleanup, err := tabbridge.Listen(g.code)
	if err != nil {
		return nil, unavailable("cannot prepare private tab connection")
	}
	g.stop = cleanup
	_ = listener.SetDeadline(time.Now().Add(tabbridge.PairTimeout))
	go func() {
		defer close(g.ready)
		conn, err := listener.Accept()
		cleanup()
		if err != nil {
			return
		}
		g.mu.Lock()
		if g.closed {
			g.mu.Unlock()
			_ = conn.Close()
			return
		}
		g.conn = conn
		g.mu.Unlock()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		var hello struct {
			Code    string
			Control bool
		}
		if tabbridge.Read(conn, &hello) != nil || hello.Code != g.code || tabbridge.Write(conn, map[string]bool{"paired": true}) != nil {
			g.close()
			return
		}
		g.control = hello.Control
		g.expires = time.Now().Add(tabbridge.GrantTimeout)
	}()
	return &session{ctx: b.ctx, tab: g, clock: b.clock}, nil
}

func (g *tabGrant) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	g.closed = true
	g.stop()
	if g.conn != nil {
		_ = g.conn.Close()
	}
}

func (g *tabGrant) execute(ctx context.Context, action protocol.ExternalBrowserAction, args map[string]any) (map[string]any, error) {
	if action == protocol.ExternalBrowserActionSwitchWindow && args["handle"] == "active-tab" {
		return map[string]any{"paired": false, "pair_code": g.code, "instructions": "Give this code only to the user. In the intended tab open Sailry: Share this tab and confirm within two minutes. Wait for confirmation before page_info."}, nil
	}
	// A request made before the user consents is never queued for later use.
	select {
	case <-g.ready:
	default:
		return nil, tabDenied("waiting for explicit authorization in the target tab")
	}
	g.mu.Lock()
	conn, closed := g.conn, g.closed
	g.mu.Unlock()
	if closed || conn == nil || !time.Now().Before(g.expires) {
		g.close()
		return nil, tabDenied(tabExpired)
	}
	switch action {
	case protocol.ExternalBrowserActionPageInfo, protocol.ExternalBrowserActionExtractText, protocol.ExternalBrowserActionSnapshot,
		protocol.ExternalBrowserActionClick, protocol.ExternalBrowserActionType, protocol.ExternalBrowserActionClear, protocol.ExternalBrowserActionScroll:
	default:
		return nil, tabDenied("action not permitted on a shared tab")
	}
	if !action.ReadOnly() && !g.control {
		return nil, tabDenied("this tab was shared for reading only")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	g.seq++
	request := map[string]any{"id": g.seq, "action": action, "args": args}
	var reply struct {
		ID     int
		Result map[string]any
		Error  string
	}
	_ = conn.SetDeadline(time.Now().Add(scriptTimeout))
	if tabbridge.Write(conn, request) != nil || tabbridge.Read(conn, &reply) != nil || reply.ID != g.seq || (reply.Result == nil && reply.Error == "") {
		g.close()
		if !action.ReadOnly() {
			return nil, fault(protocol.ErrorCodeOutcomeUnknown, "shared tab disconnected; verify effects before retrying")
		}
		return nil, tabDenied(tabExpired)
	}
	if reply.Error != "" {
		return nil, tabDenied("shared tab rejected the action; check permissions and the visible target")
	}
	return reply.Result, nil
}
