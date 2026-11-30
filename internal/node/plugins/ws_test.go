package plugins

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWSOriginAllowed(t *testing.T) {
	origins := []string{"wss://msg-frontier.feishu.cn", "wss://*.dingtalk.com:8443"}
	if _, err := WSOriginAllowed("wss://msg-frontier.feishu.cn/ws/v2?token=1", origins, false); err != nil {
		t.Fatalf("exact wss origin rejected: %v", err)
	}
	if _, err := WSOriginAllowed("wss://stream.dingtalk.com:8443/connect", origins, false); err != nil {
		t.Fatalf("wildcard wss origin rejected: %v", err)
	}
	for _, bad := range []string{
		"ws://msg-frontier.feishu.cn/ws",
		"wss://evil.example.com/ws",
		"wss://dingtalk.com:8443/connect",
		"wss://user:pass@msg-frontier.feishu.cn/ws",
		"wss://msg-frontier.feishu.cn:9443/ws",
	} {
		if _, err := WSOriginAllowed(bad, origins, false); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestWSDialerRejectsLoopbackWithoutOverride(t *testing.T) {
	u, err := WSOriginAllowed("ws://127.0.0.1:9999/ws", []string{"ws://127.0.0.1:9999"}, true)
	if err != nil {
		t.Fatal(err)
	}
	d := WSDialer{AllowInsecure: true, AllowLoopback: false}
	if _, err := d.Dial(context.Background(), u, nil, nil); err == nil {
		t.Fatal("expected loopback IP to be rejected by SSRF guard")
	}
}

type testWSServer struct {
	ln       net.Listener
	url      string
	received chan WSFrame
	sendCh   chan WSFrame
	mu       sync.Mutex
	conns    []net.Conn
}

func startTestWSServer(t *testing.T) *testWSServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &testWSServer{
		ln:       ln,
		url:      fmt.Sprintf("ws://%s/ws", ln.Addr().String()),
		received: make(chan WSFrame, 16),
		sendCh:   make(chan WSFrame, 16),
	}
	go srv.serve()
	t.Cleanup(func() {
		_ = ln.Close()
		srv.mu.Lock()
		for _, c := range srv.conns {
			_ = c.Close()
		}
		srv.mu.Unlock()
	})
	return srv
}

func (s *testWSServer) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, c)
		s.mu.Unlock()
		go s.handleConn(c)
	}
}

func (s *testWSServer) handleConn(c net.Conn) {
	defer func() { _ = c.Close() }()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	key := req.Header.Get("Sec-WebSocket-Key")
	accept := wsAcceptKey(key)
	_, _ = fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)

	done := make(chan struct{})
	go func() {
		defer close(done)
		w := &WSConn{conn: c, br: br, maxFrameBytes: wsDefaultMaxFrameBytes}
		for {
			fin, op, payload, err := w.readRawFrame()
			if err != nil || !fin || op == wsOpClose {
				return
			}
			if op == wsOpText {
				s.received <- WSFrame{Type: "text", Data: payload}
			} else if op == wsOpBinary {
				s.received <- WSFrame{Type: "binary", Data: payload}
			}
		}
	}()

	for {
		select {
		case <-done:
			return
		case f := <-s.sendCh:
			var op byte = wsOpText
			if f.Type == "binary" {
				op = wsOpBinary
			}
			_ = writeServerFrame(c, op, f.Data)
		}
	}
}

func writeServerFrame(w io.Writer, op byte, data []byte) error {
	hdr := []byte{0x80 | op}
	n := len(data)
	switch {
	case n < 126:
		hdr = append(hdr, byte(n))
	case n <= 65535:
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 127, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint64(hdr[len(hdr)-8:], uint64(n))
	}
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

func TestWebSocketSupervisorEndToEnd(t *testing.T) {
	srv := startTestWSServer(t)
	origin := strings.TrimSuffix(srv.url, "/ws")

	var mu sync.Mutex
	var gotFrames []string
	var ticks int
	connectedCh := make(chan struct{}, 2)

	invoke := func(_ context.Context, pkg, handler string, input any) (json.RawMessage, error) {
		switch handler {
		case "wsConnect":
			return json.Marshal(WSConnectResult{
				URL:            srv.url,
				PingIntervalMs: 40,
				State:          json.RawMessage(`{"seq":1}`),
			})
		case "wsOnFrame":
			m := input.(map[string]any)
			typ := m["type"].(string)
			mu.Lock()
			if typ == "binary" {
				b, _ := base64.StdEncoding.DecodeString(m["data_base64"].(string))
				gotFrames = append(gotFrames, "bin:"+string(b))
			} else {
				gotFrames = append(gotFrames, "txt:"+m["data_text"].(string))
			}
			mu.Unlock()
			return json.Marshal(WSFrameResult{
				Replies: []WSWireFrame{{Type: "text", DataText: "ack:" + typ}},
			})
		case "wsOnTick":
			mu.Lock()
			ticks++
			mu.Unlock()
			return json.Marshal(WSFrameResult{
				Replies: []WSWireFrame{{Type: "binary", DataBase64: base64.StdEncoding.EncodeToString([]byte("ping"))}},
			})
		default:
			return nil, fmt.Errorf("unexpected handler %q", handler)
		}
	}

	sup := NewWebSocketSupervisor(
		context.Background(),
		invoke,
		WSDialer{AllowLoopback: true, AllowInsecure: true},
		func(_ WSConnectionKey, st WSConnectionState) {
			if st.Connected {
				select {
				case connectedCh <- struct{}{}:
				default:
				}
			}
		},
	)
	defer sup.Close()

	sup.Reconcile([]WSDesiredConnection{{
		Key: WSConnectionKey{Package: "example.im", ConnectionKey: "app-1"},
		Declaration: protocol.PluginWebSocketDeclaration{
			Origins:  []string{origin},
			Handlers: protocol.PluginWebSocketHandlers{Connect: "wsConnect", OnFrame: "wsOnFrame", OnTick: "wsOnTick"},
		},
	}})

	select {
	case <-connectedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WebSocket connection")
	}

	srv.sendCh <- WSFrame{Type: "text", Data: []byte("hello-wecom")}
	srv.sendCh <- WSFrame{Type: "binary", Data: []byte{0x08, 0x01, 0x10, 0x02}}

	var sawTextAck, sawBinAck, sawPing bool
	deadline := time.After(3 * time.Second)
	for !(sawTextAck && sawBinAck && sawPing) {
		select {
		case f := <-srv.received:
			switch {
			case f.Type == "text" && string(f.Data) == "ack:text":
				sawTextAck = true
			case f.Type == "text" && string(f.Data) == "ack:binary":
				sawBinAck = true
			case f.Type == "binary" && string(f.Data) == "ping":
				sawPing = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for replies: textAck=%v binAck=%v ping=%v", sawTextAck, sawBinAck, sawPing)
		}
	}

	mu.Lock()
	if len(gotFrames) != 2 || gotFrames[0] != "txt:hello-wecom" || ticks == 0 {
		t.Fatalf("unexpected frames=%v ticks=%d", gotFrames, ticks)
	}
	mu.Unlock()

	// Reconciling to empty stops the connection cleanly.
	sup.Reconcile(nil)
	if len(sup.States()) != 0 {
		t.Fatalf("expected 0 states after reconcile(nil), got %d", len(sup.States()))
	}
}

func TestWebSocketStatusPublishesOnlyCurrentTransitions(t *testing.T) {
	var seen []WSConnectionState
	sup := NewWebSocketSupervisor(t.Context(), nil, WSDialer{}, func(_ WSConnectionKey, state WSConnectionState) {
		seen = append(seen, state)
	})
	defer sup.Close()
	key := WSConnectionKey{Package: "example.im", ConnectionKey: "room"}
	sup.active[key] = &managedWS{}
	sup.setStatus(t.Context(), key, true, "")
	sup.setStatus(t.Context(), key, true, "")
	retired, cancel := context.WithCancel(t.Context())
	cancel()
	sup.setStatus(retired, key, false, "retired")
	sup.setStatus(t.Context(), key, false, "disconnected")
	sup.setStatus(t.Context(), key, false, "disconnected")
	if len(seen) != 2 || !seen[0].Connected || seen[1].LastError != "disconnected" || sup.States()[key].Connected {
		t.Fatalf("unexpected status transitions: %+v", seen)
	}
}
