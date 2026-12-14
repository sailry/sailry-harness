//go:build darwin || linux

package externalbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func requireDenied(t *testing.T, err error) {
	t.Helper()
	var f *protocol.Fault
	if !errors.As(err, &f) || f.Code != protocol.ErrorCodePermissionDenied {
		t.Fatalf("expected permission denied, got %v", err)
	}
}

func tabFixture(t *testing.T) (*Browsers, protocol.SessionID) {
	t.Helper()
	b := New(Options{Profile: t.TempDir()})
	t.Cleanup(b.Shutdown)
	b.find = func() string { t.Fatal("unexpected browser discovery"); return "" }
	b.discover = func(context.Context) string { t.Fatal("unexpected probe"); return "" }
	b.launch = func(context.Context, protocol.SessionID, string) (*session, error) {
		t.Fatal("unexpected fallback")
		return nil, nil
	}
	return b, protocol.NewSessionID()
}

func TestActiveTabAuthorization(t *testing.T) {
	for _, control := range []bool{false, true} {
		name := "read-only"
		if control {
			name = "control"
		}
		t.Run(name, func(t *testing.T) {
			b, id := tabFixture(t)
			call := func(action protocol.ExternalBrowserAction, args string) (protocol.Output, error) {
				return b.Execute(t.Context(), Call{Session: id, Action: action, Arguments: json.RawMessage(args)})
			}
			const pair = `{"handle":"active-tab"}`
			out, err := call("switch_window", pair)
			if err != nil {
				t.Fatal(err)
			}
			var body struct {
				Result struct {
					Code string `json:"pair_code"`
				}
			}
			if json.Unmarshal(out.Data.(json.RawMessage), &body) != nil || len(body.Result.Code) != 32 {
				t.Fatal("missing pair code")
			}
			g := b.sessions[id].session.tab
			for _, action := range []protocol.ExternalBrowserAction{"page_info", "click", "switch_window"} {
				_, err = call(action, `{}`)
				requireDenied(t, err)
			}
			_, err = call("switch_window", pair)
			requireDenied(t, err)
			// Use the production host's full duplex relay with synthetic stdio.
			input, send := io.Pipe()
			receive, output := io.Pipe()
			defer input.Close()
			defer send.Close()
			defer receive.Close()
			defer output.Close()
			done := make(chan error, 1)
			go func() { done <- tabbridge.Host(tabbridge.Origin, input, output) }()
			hello := map[string]any{"code": body.Result.Code, "control": control}
			if err := tabbridge.Write(send, hello); err != nil {
				t.Fatal(err)
			}
			var welcome struct{ Paired bool }
			if tabbridge.Read(receive, &welcome) != nil || !welcome.Paired {
				t.Fatal("pair failed")
			}
			<-g.ready
			var replay bytes.Buffer
			_ = tabbridge.Write(&replay, hello)
			if tabbridge.Host(tabbridge.Origin, &replay, io.Discard) == nil {
				t.Fatal("replayed code accepted")
			}
			for _, action := range []protocol.ExternalBrowserAction{"switch_window", "close_window", "list_windows", "new_tab", "navigate", "get_cookies", "evaluate_js", "file_upload", "downloads", "switch_to_frame", "screenshot"} {
				_, err = call(action, `{"handle":"other","url":"https://other.invalid"}`)
				requireDenied(t, err)
			}
			if !control {
				_, err = call("click", `{"selector":"#ok"}`)
				requireDenied(t, err)
			}
			responder := make(chan error, 1)
			go func() {
				var req struct {
					ID     int
					Action string
				}
				if err := tabbridge.Read(receive, &req); err != nil {
					responder <- err
					return
				}
				if req.ID != 1 || (control && req.Action != "click") || (!control && req.Action != "page_info") {
					responder <- errors.New("unexpected request")
					return
				}
				responder <- tabbridge.Write(send, map[string]any{"id": req.ID, "result": map[string]any{"success": true, "text": strings.Repeat("x", resultBytes+1)}})
			}()
			action := protocol.ExternalBrowserActionPageInfo
			if control {
				action = protocol.ExternalBrowserActionClick
			}
			out, err = call(action, `{"selector":"#ok"}`)
			if err != nil {
				t.Fatal(err)
			}
			if err = <-responder; err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(out.Data.(json.RawMessage), []byte(`"truncated":true`)) {
				t.Fatal("unbounded reply")
			}
			_ = send.Close()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("host did not exit")
			}
			_, err = call("page_info", `{}`)
			requireDenied(t, err)
			_, err = call("page_info", `{}`)
			requireDenied(t, err)
			if _, err = call("close_session", `{}`); err != nil {
				t.Fatal(err)
			}
			if len(b.sessions) != 0 {
				t.Fatal("session retained after close")
			}
		})
	}
}

func TestActiveTabCloseInterruptsPendingReply(t *testing.T) {
	b, id := tabFixture(t)
	call := func(action protocol.ExternalBrowserAction, args string) error {
		_, err := b.Execute(t.Context(), Call{Session: id, Action: action, Arguments: json.RawMessage(args)})
		return err
	}
	if err := call("switch_window", `{"handle":"active-tab"}`); err != nil {
		t.Fatal(err)
	}
	g := b.sessions[id].session.tab
	input, send := io.Pipe()
	receive, output := io.Pipe()
	defer input.Close()
	defer send.Close()
	defer receive.Close()
	defer output.Close()
	done := make(chan error, 1)
	go func() { done <- tabbridge.Host(tabbridge.Origin, input, output) }()
	if err := tabbridge.Write(send, map[string]any{"code": g.code}); err != nil {
		t.Fatal(err)
	}
	var welcome struct{ Paired bool }
	if tabbridge.Read(receive, &welcome) != nil || !welcome.Paired {
		t.Fatal("pair failed")
	}
	<-g.ready
	result := make(chan error, 1)
	go func() { result <- call("page_info", `{}`) }()
	var req struct{ ID int }
	if tabbridge.Read(receive, &req) != nil || req.ID != 1 {
		t.Fatal("missing request")
	}
	// The browser does not respond. Closing the session must disconnect the
	// native host now, not wait for the script timeout or the page to reply.
	closed := make(chan error, 1)
	go func() { closed <- call("close_session", `{}`) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		_ = send.Close()
		t.Error("host still connected after close_session")
	}
	requireDenied(t, <-result)
	if err := <-closed; err != nil || len(b.sessions) != 0 {
		t.Fatalf("close_session: %v, slots: %d", err, len(b.sessions))
	}
}

func TestActiveTabDisabledAndEvicted(t *testing.T) {
	b, id := tabFixture(t)
	pair := Call{Session: id, Action: "switch_window", Arguments: json.RawMessage(`{"handle":"active-tab"}`)}
	b.options.DisableAttach = true
	_, err := b.Execute(t.Context(), pair)
	requireDenied(t, err)
	b.options.DisableAttach = false
	pair.Check = func(context.Context) error { return tabDenied("plugin revoked") }
	_, err = b.Execute(t.Context(), pair)
	requireDenied(t, err)
	if len(b.sessions) != 0 {
		t.Fatal("revoked call started a session")
	}
	pair.Check = nil
	if _, err := b.Execute(t.Context(), pair); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	s := b.sessions[id]
	g := s.session.tab
	s.used = b.clock.Now().Add(-idleTimeout)
	b.mu.Unlock()
	b.expire(id, s)
	<-g.ready
	_, err = b.Execute(t.Context(), Call{Session: id, Action: "page_info", Arguments: json.RawMessage(`{}`)})
	requireDenied(t, err)
	b.Close(id)
}

func TestActiveTabDoesNotReplaceBrowser(t *testing.T) {
	b, id := tabFixture(t)
	current := &session{ctx: t.Context(), tab: &tabGrant{stop: func() {}}}
	s := b.retain(id)
	<-s.lock
	s.session = current
	b.release(id, s, true)
	_, err := b.Execute(t.Context(), Call{Session: id, Action: "switch_window", Arguments: json.RawMessage(`{"handle":"active-tab"}`)})
	requireDenied(t, err)
	if s.session != current || s.tabOnly {
		t.Fatal("replaced running browser")
	}
}

func TestAttachedCDPRefusesUnownedTarget(t *testing.T) {
	other := &window{id: "other", ctx: t.Context()}
	own := &window{id: "own", ctx: t.Context()}
	s := &session{attached: true, current: own, windows: map[target.ID]*window{"own": own, "other": other}, ownedTargets: map[target.ID]bool{"own": true}}
	requireDenied(t, s.switchTo(t.Context(), "other"))
	requireDenied(t, s.switchTo(t.Context(), "unknown"))
	if s.current != own || s.switchTo(t.Context(), "own") != nil {
		t.Fatal("selection changed")
	}
}
