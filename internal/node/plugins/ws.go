package plugins

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// WSConnectionKey uniquely identifies one managed plugin WebSocket connection.
type WSConnectionKey struct {
	Package       string
	ConnectionKey string
}

// WSDesiredConnection describes one desired managed WebSocket connection.
type WSDesiredConnection struct {
	Key         WSConnectionKey
	Declaration protocol.PluginWebSocketDeclaration
	Input       json.RawMessage
}

// WSConnectResult is returned by the plugin's connect handler.
type WSConnectResult struct {
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers,omitempty"`
	Subprotocols   []string          `json:"subprotocols,omitempty"`
	PingIntervalMs int               `json:"ping_interval_ms,omitempty"`
	State          json.RawMessage   `json:"state,omitempty"`
}

// WSWireFrame is the JSON representation of a WebSocket frame exchanged with
// plugin JS handlers.
type WSWireFrame struct {
	Type       string `json:"type"` // "text" or "binary"
	DataText   string `json:"data_text,omitempty"`
	DataBase64 string `json:"data_base64,omitempty"`
}

// WSFrameResult is returned by the plugin's on_frame or on_tick handler.
type WSFrameResult struct {
	Replies        []WSWireFrame   `json:"replies,omitempty"`
	PingIntervalMs *int            `json:"ping_interval_ms,omitempty"`
	State          json.RawMessage `json:"state,omitempty"`
	Reconnect      bool            `json:"reconnect,omitempty"`
}

// WSConnectionState tracks the live status of a managed plugin WebSocket.
type WSConnectionState struct {
	Connected bool
	LastError string
	UpdatedAt int64
}

// WSInvokeFn invokes a declared host callback on a plugin package.
type WSInvokeFn func(ctx context.Context, pkg, handler string, input any) (json.RawMessage, error)

type managedWS struct {
	spec   WSDesiredConnection
	cancel context.CancelFunc
}

// WebSocketSupervisor manages long-lived WebSocket connections on behalf of
// installed plugins while dispatching frames to stateless plugin callbacks.
type WebSocketSupervisor struct {
	ctx      context.Context
	cancel   context.CancelFunc
	invoke   WSInvokeFn
	dialer   WSDialer
	onStatus func(WSConnectionKey, WSConnectionState)

	mu     sync.Mutex
	active map[WSConnectionKey]*managedWS
	states map[WSConnectionKey]WSConnectionState
	wg     sync.WaitGroup
}

func NewWebSocketSupervisor(
	ctx context.Context,
	invoke WSInvokeFn,
	dialer WSDialer,
	onStatus func(WSConnectionKey, WSConnectionState),
) *WebSocketSupervisor {
	sub, cancel := context.WithCancel(ctx)
	return &WebSocketSupervisor{
		ctx:      sub,
		cancel:   cancel,
		invoke:   invoke,
		dialer:   dialer,
		onStatus: onStatus,
		active:   map[WSConnectionKey]*managedWS{},
		states:   map[WSConnectionKey]WSConnectionState{},
	}
}

func wsSpecsEqual(a, b WSDesiredConnection) bool {
	if a.Key != b.Key || !bytes.Equal(a.Input, b.Input) {
		return false
	}
	ab, _ := json.Marshal(a.Declaration)
	bb, _ := json.Marshal(b.Declaration)
	return bytes.Equal(ab, bb)
}

// Reconcile converges active managed WebSockets to the desired set.
func (s *WebSocketSupervisor) Reconcile(desired []WSDesiredConnection) {
	if s == nil {
		return
	}
	want := make(map[WSConnectionKey]WSDesiredConnection, len(desired))
	for _, d := range desired {
		if d.Key.Package == "" || d.Key.ConnectionKey == "" {
			continue
		}
		want[d.Key] = d
	}

	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	var removed []WSConnectionKey
	for key, cur := range s.active {
		next, ok := want[key]
		if !ok || !wsSpecsEqual(cur.spec, next) {
			if !ok && s.states[key].Connected {
				removed = append(removed, key)
			}
			cur.cancel()
			delete(s.active, key)
			delete(s.states, key)
		}
	}
	for key, spec := range want {
		if _, exists := s.active[key]; exists {
			continue
		}
		connCtx, cancel := context.WithCancel(s.ctx)
		s.active[key] = &managedWS{spec: spec, cancel: cancel}
		s.wg.Add(1)
		go s.runConnection(connCtx, spec)
	}
	onStatus := s.onStatus
	s.mu.Unlock()
	if onStatus != nil {
		for _, key := range removed {
			onStatus(key, WSConnectionState{Connected: false})
		}
	}
}

// States returns a snapshot of all currently tracked WebSocket connection states.
func (s *WebSocketSupervisor) States() map[WSConnectionKey]WSConnectionState {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[WSConnectionKey]WSConnectionState, len(s.states))
	for k, v := range s.states {
		out[k] = v
	}
	return out
}

// Close cancels all managed connections and waits for their goroutines to exit.
func (s *WebSocketSupervisor) Close() {
	if s == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
}

func (s *WebSocketSupervisor) setStatus(ctx context.Context, key WSConnectionKey, connected bool, errMsg string) {
	st := WSConnectionState{
		Connected: connected,
		LastError: errMsg,
		UpdatedAt: time.Now().UnixMilli(),
	}
	s.mu.Lock()
	if _, ok := s.active[key]; !ok || ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	previous, known := s.states[key]
	s.states[key] = st
	s.mu.Unlock()
	if s.onStatus != nil && (!known || previous.Connected != st.Connected || previous.LastError != st.LastError) {
		s.onStatus(key, st)
	}
}

func (s *WebSocketSupervisor) runConnection(ctx context.Context, spec WSDesiredConnection) {
	defer s.wg.Done()
	delay := time.Second
	maxDelay := time.Minute
	if s.dialer.AllowLoopback {
		delay = 50 * time.Millisecond
		maxDelay = 500 * time.Millisecond
	}
	for ctx.Err() == nil {
		started := time.Now()
		err := s.runOnce(ctx, spec)
		if ctx.Err() != nil {
			return
		}
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		s.setStatus(ctx, spec.Key, false, errMsg)
		if time.Since(started) > time.Minute {
			delay = time.Second
			if s.dialer.AllowLoopback {
				delay = 50 * time.Millisecond
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(2*delay, maxDelay)
	}
}

func (s *WebSocketSupervisor) runOnce(ctx context.Context, spec WSDesiredConnection) error {
	if s.invoke == nil {
		return errors.New("WebSocket callback invoker unavailable")
	}
	connectInput := map[string]any{
		"connection_key": spec.Key.ConnectionKey,
	}
	if len(spec.Input) > 0 {
		connectInput["input"] = spec.Input
	}
	raw, err := s.invoke(ctx, spec.Key.Package, spec.Declaration.Handlers.Connect, connectInput)
	if err != nil {
		return err
	}
	var connectRes WSConnectResult
	if err := json.Unmarshal(raw, &connectRes); err != nil {
		return errors.New("invalid WebSocket connect response")
	}
	u, err := WSOriginAllowed(connectRes.URL, spec.Declaration.Origins, s.dialer.AllowInsecure)
	if err != nil {
		return err
	}
	dialer := s.dialer
	if spec.Declaration.MaxFrameBytes > 0 {
		dialer.MaxFrameBytes = spec.Declaration.MaxFrameBytes
	}
	conn, err := dialer.Dial(ctx, u, connectRes.Headers, connectRes.Subprotocols)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	s.setStatus(ctx, spec.Key, true, "")

	state := connectRes.State
	pingInterval := clampPingInterval(connectRes.PingIntervalMs, s.dialer.AllowLoopback)

	connCtx, cancelConn := context.WithCancel(ctx)
	defer cancelConn()

	var stateMu sync.Mutex
	var tickErrCh chan error
	var tickDone chan struct{}
	if spec.Declaration.Handlers.OnTick != "" && pingInterval > 0 {
		tickErrCh = make(chan error, 1)
		tickDone = make(chan struct{})
		defer func() {
			cancelConn()
			_ = conn.Close()
			<-tickDone
		}()
		go func() {
			defer close(tickDone)
			ticker := time.NewTicker(pingInterval)
			defer ticker.Stop()
			for {
				select {
				case <-connCtx.Done():
					return
				case <-ticker.C:
					stateMu.Lock()
					curState := state
					stateMu.Unlock()
					tickIn := map[string]any{
						"connection_key": spec.Key.ConnectionKey,
						"state":          curState,
					}
					resRaw, err := s.invoke(connCtx, spec.Key.Package, spec.Declaration.Handlers.OnTick, tickIn)
					if err != nil {
						select {
						case tickErrCh <- err:
						default:
						}
						cancelConn()
						return
					}
					var res WSFrameResult
					if len(bytes.TrimSpace(resRaw)) > 0 && !bytes.Equal(bytes.TrimSpace(resRaw), []byte("null")) {
						if err := json.Unmarshal(resRaw, &res); err != nil {
							continue
						}
					}
					if err := sendWireReplies(conn, res.Replies); err != nil {
						select {
						case tickErrCh <- err:
						default:
						}
						cancelConn()
						return
					}
					stateMu.Lock()
					if len(res.State) > 0 {
						state = res.State
					}
					if res.PingIntervalMs != nil {
						if next := clampPingInterval(*res.PingIntervalMs, s.dialer.AllowLoopback); next > 0 && next != pingInterval {
							pingInterval = next
							ticker.Reset(next)
						}
					}
					stateMu.Unlock()
					if res.Reconnect {
						cancelConn()
						return
					}
				}
			}
		}()
	}

	for connCtx.Err() == nil {
		frame, err := conn.ReadFrame(connCtx)
		if err != nil {
			if tickErrCh != nil {
				select {
				case tErr := <-tickErrCh:
					return tErr
				default:
				}
			}
			return err
		}
		stateMu.Lock()
		curState := state
		stateMu.Unlock()
		frameIn := map[string]any{
			"connection_key": spec.Key.ConnectionKey,
			"type":           frame.Type,
			"state":          curState,
		}
		if frame.Type == "binary" {
			frameIn["data_base64"] = base64.StdEncoding.EncodeToString(frame.Data)
		} else {
			frameIn["data_text"] = string(frame.Data)
		}
		resRaw, err := s.invoke(connCtx, spec.Key.Package, spec.Declaration.Handlers.OnFrame, frameIn)
		if err != nil {
			return err
		}
		var res WSFrameResult
		if len(bytes.TrimSpace(resRaw)) > 0 && !bytes.Equal(bytes.TrimSpace(resRaw), []byte("null")) {
			if err := json.Unmarshal(resRaw, &res); err != nil {
				return errors.New("invalid WebSocket on_frame response")
			}
		}
		if err := sendWireReplies(conn, res.Replies); err != nil {
			return err
		}
		stateMu.Lock()
		if len(res.State) > 0 {
			state = res.State
		}
		stateMu.Unlock()
		if res.Reconnect {
			return nil
		}
	}
	return connCtx.Err()
}

func sendWireReplies(conn *WSConn, replies []WSWireFrame) error {
	for _, r := range replies {
		var data []byte
		switch r.Type {
		case "binary":
			var err error
			data, err = base64.StdEncoding.DecodeString(r.DataBase64)
			if err != nil {
				return errors.New("invalid base64 in WebSocket binary reply")
			}
		default:
			r.Type = "text"
			data = []byte(r.DataText)
		}
		if err := conn.WriteFrame(WSFrame{Type: r.Type, Data: data}); err != nil {
			return err
		}
	}
	return nil
}

func clampPingInterval(ms int, allowFast bool) time.Duration {
	if ms <= 0 {
		return 0
	}
	d := time.Duration(ms) * time.Millisecond
	minD := 5 * time.Second
	if allowFast {
		minD = 25 * time.Millisecond
	}
	if d < minD {
		return minD
	}
	if d > 10*time.Minute {
		return 10 * time.Minute
	}
	return d
}
