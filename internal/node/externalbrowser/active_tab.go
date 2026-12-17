package externalbrowser

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const tabExpired = "tab authorization ended; close_session and request a new authorization"

func tabDenied(message string) error { return fault(protocol.ErrorCodePermissionDenied, message) }

// One listener, one accepted connection, no reconnect. The busy channel serializes
// calls; close may interrupt an in-flight handshake or command concurrently.
type tabGrant struct {
	timer      *time.Timer // protected by Browsers.mu
	busy       chan struct{}
	done       chan struct{}
	capture    chan bool
	replies    chan tabReply
	code       string
	ready      chan struct{}
	mu         sync.Mutex
	closed     bool
	conn       net.Conn
	control    bool
	background bool
	expires    time.Time
	seq        int
	stop       func()
}

func startTab(background bool) (*tabGrant, error) {
	var token [16]byte
	rand.Read(token[:])
	g := &tabGrant{
		done: make(chan struct{}), busy: make(chan struct{}, 1), ready: make(chan struct{}),
		capture: make(chan bool, 1), replies: make(chan tabReply),
		code: hex.EncodeToString(token[:]), background: background,
	}
	listener, cleanup, err := tabbridge.Listen(g.code, background)
	if err != nil {
		return nil, unavailable("cannot prepare private tab connection")
	}
	g.stop = cleanup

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
			Code       string
			Control    bool
			Background bool
		}
		if tabbridge.Read(conn, &hello) != nil || hello.Code != g.code || hello.Background != g.background || tabbridge.Write(conn, map[string]bool{"paired": true}) != nil {
			g.close()
			return
		}
		g.control = hello.Control
		duration := tabbridge.GrantTimeout
		if g.background {
			duration = tabbridge.BackgroundTimeout
		}
		g.expires = time.Now().Add(duration)
		_ = conn.SetDeadline(g.expires)
	}()
	return g, nil
}

func (g *tabGrant) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	g.closed = true
	close(g.done)
	g.stop()
	if g.conn != nil {
		_ = g.conn.Close()
	}
}

type tabReply struct {
	ID     int
	Result map[string]any
	Error  string
}

// Watch the native port even when idle so a popup disconnect frees the
// conversation immediately. A reply must have one outstanding request.
func (g *tabGrant) receive() {
	reader := bufio.NewReader(g.conn)
	for {
		if _, err := reader.Peek(1); err != nil {
			return
		}
		read := tabbridge.Read
		select {
		case capture := <-g.capture:
			if capture {
				read = tabbridge.ReadCapture
			}
		default:
			return
		}
		var reply tabReply
		if read(reader, &reply) != nil {
			return
		}
		_ = g.conn.SetDeadline(g.expires)
		select {
		case g.replies <- reply:
		case <-g.done:
			return
		}
	}
}

func (g *tabGrant) execute(ctx context.Context, action protocol.ExternalBrowserAction, args map[string]any) (map[string]any, error) {
	g.mu.Lock()
	conn, closed := g.conn, g.closed
	g.mu.Unlock()
	if closed || conn == nil || !time.Now().Before(g.expires) {
		g.close()
		return nil, tabDenied(tabExpired)
	}
	switch action {
	case protocol.ExternalBrowserActionPageInfo, protocol.ExternalBrowserActionExtractText, protocol.ExternalBrowserActionSnapshot,
		protocol.ExternalBrowserActionClick, protocol.ExternalBrowserActionType, protocol.ExternalBrowserActionClear, protocol.ExternalBrowserActionScroll,
		protocol.ExternalBrowserActionScreenshot, protocol.ExternalBrowserActionPrintToPdf, protocol.ExternalBrowserActionWait:
	case protocol.ExternalBrowserActionNavigate, protocol.ExternalBrowserActionNewTab, protocol.ExternalBrowserActionListWindows,
		protocol.ExternalBrowserActionSwitchWindow, protocol.ExternalBrowserActionCloseWindow, protocol.ExternalBrowserActionRefresh:
		if !g.background {
			return nil, tabDenied("action not permitted on a shared tab")
		}
	default:
		return nil, tabDenied("action not permitted on a shared tab")
	}
	if !action.ReadOnly() && !g.control {
		return nil, tabDenied("this tab was shared for reading only")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if action == protocol.ExternalBrowserActionWait {
		timer := time.NewTimer(time.Duration(args["seconds"].(float64) * float64(time.Second)))
		defer timer.Stop()
		select {
		case <-timer.C:
			return map[string]any{"success": true}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-g.done:
			return nil, tabDenied(tabExpired)
		}
	}
	g.seq++
	request := map[string]any{"id": g.seq, "action": action, "args": args}
	var reply tabReply
	g.capture <- (action == protocol.ExternalBrowserActionScreenshot || action == protocol.ExternalBrowserActionPrintToPdf)
	_ = conn.SetDeadline(time.Now().Add(scriptTimeout))
	if tabbridge.Write(conn, request) == nil {
		select {
		case reply = <-g.replies:
		case <-g.done:
		}
	}
	if reply.ID != g.seq || (reply.Result == nil && reply.Error == "") {
		g.close()
		if !action.ReadOnly() {
			return nil, fault(protocol.ErrorCodeOutcomeUnknown, "shared tab disconnected; verify effects before retrying")
		}
		return nil, tabDenied(tabExpired)
	}
	if reply.Error == "capture" {
		return nil, unavailable("capture failed; check browser permissions, page size and open developer tools")
	}
	if g.background && reply.Error == "site" {
		return nil, tabDenied("site access required; ask the user to review the Sailry extension permission prompt before retrying")
	}
	if g.background && reply.Error == "loading" {
		return nil, unavailable("background page is loading; check page_info before continuing")
	}
	if g.background && reply.Error == "changed" && !action.ReadOnly() {
		return nil, fault(protocol.ErrorCodeOutcomeUnknown, "background page changed; verify effects before retrying")
	}
	if reply.Error != "" {
		return nil, tabDenied("shared tab rejected the action; check permissions and the visible target")
	}
	return reply.Result, nil
}
