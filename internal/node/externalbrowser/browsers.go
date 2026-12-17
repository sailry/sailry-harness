// Package externalbrowser routes a conversation's requests exclusively to
// a browser extension authorized by the user on this machine.
package externalbrowser

import (
	"context"
	"encoding/json"
	"runtime"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	maxSessions   = 4
	idleTimeout   = 10 * time.Minute
	scriptTimeout = 30 * time.Second
)

type Options struct {
	Node    protocol.NodeID
	Changed func(root string)
}

type Call struct {
	Request   protocol.RequestID
	Session   protocol.SessionID
	Root      string
	Action    protocol.ExternalBrowserAction
	Arguments json.RawMessage
	Check     func(context.Context) error
}

type Browsers struct {
	options  Options
	mu       sync.Mutex
	sessions map[protocol.SessionID]*tabGrant
}

func New(options Options) *Browsers {
	return &Browsers{options: options, sessions: make(map[protocol.SessionID]*tabGrant)}
}

func (b *Browsers) Available() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sessions != nil && (runtime.GOOS == "windows" || runtime.GOOS == "darwin" || runtime.GOOS == "linux")
}

func (b *Browsers) Sessions() []protocol.SessionID {
	b.mu.Lock()
	defer b.mu.Unlock()
	var ids []protocol.SessionID
	for id := range b.sessions {
		ids = append(ids, id)
	}
	return ids
}

func (b *Browsers) Execute(ctx context.Context, call Call) (protocol.Output, error) {
	args, err := Validate(call.Action, call.Arguments)
	if err != nil {
		return protocol.Output{}, err
	}
	check := func() error {
		if ctx.Err() != nil {
			return fault(protocol.ErrorCodeCancelled, "external browser call cancelled")
		}
		if call.Check != nil {
			return call.Check(ctx)
		}
		return nil
	}
	if err := check(); err != nil {
		return protocol.Output{}, err
	}
	if call.Action == protocol.ExternalBrowserActionCloseSession {
		b.Close(call.Session)
		return output(map[string]any{"closed": true, "execution_node": b.options.Node}), nil
	}
	if !b.Available() {
		return protocol.Output{}, unavailable("browser extension bridge is unavailable")
	}
	if call.Action == protocol.ExternalBrowserActionSwitchWindow {
		handle, _ := args["handle"].(string)
		if handle == "active-tab" || handle == "background-tabs" {
			if len(args) != 1 {
				return protocol.Output{}, tabDenied("pairing requires only a handle")
			}
			return b.pair(call.Session, handle == "background-tabs")
		}
	}
	b.mu.Lock()
	g := b.sessions[call.Session]
	b.mu.Unlock()
	if g == nil {
		return protocol.Output{}, tabDenied("pair Sailry Browser first using switch_window with handle background-tabs or active-tab")
	}
	// Never queue a call made before the user grants access.
	select {
	case <-g.ready:
	default:
		return protocol.Output{}, tabDenied("waiting for explicit authorization in the target tab")
	}
	select {
	case g.busy <- struct{}{}:
		defer func() { <-g.busy }()
	case <-ctx.Done():
		return protocol.Output{}, fault(protocol.ErrorCodeCancelled, "external browser call cancelled")
	}
	if err := check(); err != nil {
		return protocol.Output{}, err
	}
	b.mu.Lock()
	if b.sessions[call.Session] != g {
		b.mu.Unlock()
		return protocol.Output{}, tabDenied(tabExpired)
	}
	b.arm(call.Session, g, idleTimeout)
	b.mu.Unlock()

	stop := context.AfterFunc(ctx, func() { b.release(call.Session, g) })
	defer stop()
	result, err := g.execute(ctx, call.Action, args)
	if ctx.Err() != nil {
		b.release(call.Session, g)
		if !call.Action.ReadOnly() {
			return protocol.Output{}, fault(protocol.ErrorCodeOutcomeUnknown, "browser action interrupted; verify effects before retrying")
		}
		return protocol.Output{}, fault(protocol.ErrorCodeCancelled, "browser action interrupted")
	}
	if err != nil {
		return protocol.Output{}, err
	}
	media, err := b.artifact(ctx, call, result, args["save_to_artifacts"] == true)
	if err != nil {
		return protocol.Output{}, err
	}
	remaining := resultBytes
	bounded, truncated := bound(result, &remaining)
	data := map[string]any{"execution_node": b.options.Node, "result": bounded, "truncated": truncated}
	if media != nil {
		data["inline_data"] = []any{media}
	}
	return output(data), nil
}

func (b *Browsers) pair(id protocol.SessionID, background bool) (protocol.Output, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessions == nil {
		return protocol.Output{}, unavailable("browser extension bridge closed")
	}
	if b.sessions[id] != nil {
		return protocol.Output{}, tabDenied("close the current browser session before pairing again")
	}
	if len(b.sessions) >= maxSessions {
		return protocol.Output{}, unavailable("close an unused extension session before pairing")
	}
	g, err := startTab(background)
	if err != nil {
		return protocol.Output{}, err
	}
	b.sessions[id] = g
	b.arm(id, g, tabbridge.PairTimeout+3*time.Second)
	go func() {
		<-g.ready
		b.mu.Lock()
		if b.sessions[id] == g && !g.expires.IsZero() {
			b.arm(id, g, idleTimeout)
		}
		b.mu.Unlock()
		if !g.expires.IsZero() {
			g.receive()
		}
		b.release(id, g)
	}()
	hint := "After connection use page_info or snapshot."
	if background {
		hint = "After connection navigate to an approved URL."
	}
	return output(map[string]any{"execution_node": b.options.Node, "result": map[string]any{
		"paired": false, "pair_code": g.code, "instructions": "Ask the user to click Sailry Browser on the intended page within two minutes. Only if several requests are pending, identify this one by the last six characters. Never display the full code. " + hint,
	}}), nil
}

// arm runs under b.mu. A stale timer cannot revoke a newer grant or an
// activity extension on the same grant.
func (b *Browsers) arm(id protocol.SessionID, g *tabGrant, d time.Duration) {
	if g.timer != nil {
		g.timer.Stop()
	}
	select {
	case <-g.ready:
		if !g.expires.IsZero() {
			d = min(d, time.Until(g.expires))
		}
	default:
	}
	var timer *time.Timer
	timer = time.AfterFunc(d, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.sessions[id] == g && g.timer == timer {
			delete(b.sessions, id)
			g.close()
		}
	})
	g.timer = timer
}

func (b *Browsers) release(id protocol.SessionID, expected *tabGrant) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if g := b.sessions[id]; g != nil && (expected == nil || expected == g) {
		delete(b.sessions, id)
		g.timer.Stop()
		g.close()
	}
}

func (b *Browsers) Close(id protocol.SessionID) { b.release(id, nil) }

func (b *Browsers) Shutdown() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, g := range b.sessions {
		g.timer.Stop()
		g.close()
	}
	b.sessions = nil
}

func output(value map[string]any) protocol.Output {
	encoded, _ := json.Marshal(value)
	return protocol.Output{Kind: "external_browser", Data: json.RawMessage(encoded)}
}

func fault(code protocol.ErrorCode, message string) error {
	return &protocol.Fault{Code: code, Message: message}
}

func unavailable(message string) error { return fault(protocol.ErrorCodeUnavailable, message) }
