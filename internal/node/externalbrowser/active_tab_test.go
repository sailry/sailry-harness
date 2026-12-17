//go:build darwin || linux || windows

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
	b := New(Options{})
	t.Cleanup(b.Shutdown)
	return b, protocol.NewSessionID()
}

func TestActiveTabAuthorization(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, dir)
	}
	discover := func(t *testing.T) []struct {
		Code       string
		Background bool
	} {
		t.Helper()
		var in, out bytes.Buffer
		if err := tabbridge.Write(&in, map[string]bool{"discover": true}); err != nil {
			t.Fatal(err)
		}
		if err := tabbridge.Host(tabbridge.Origin, &in, &out); err != nil {
			t.Fatal(err)
		}
		var pending []struct {
			Code       string
			Background bool
		}
		if err := tabbridge.Read(&out, &pending); err != nil {
			t.Fatal(err)
		}
		return pending
	}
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
			g := b.sessions[id]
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
			pending := discover(t)
			if len(pending) != 1 || pending[0].Background || pending[0].Code != body.Result.Code {
				t.Fatal("wrong pending page request")
			}
			hello := map[string]any{"code": pending[0].Code, "control": control}
			if err := tabbridge.Write(send, hello); err != nil {
				t.Fatal(err)
			}
			var welcome struct{ Paired bool }
			if tabbridge.Read(receive, &welcome) != nil || !welcome.Paired {
				t.Fatal("pair failed")
			}
			<-g.ready
			if len(discover(t)) != 0 {
				t.Fatal("paired request still discoverable")
			}
			var replay bytes.Buffer
			_ = tabbridge.Write(&replay, hello)
			if tabbridge.Host(tabbridge.Origin, &replay, io.Discard) == nil {
				t.Fatal("replayed code accepted")
			}
			for _, action := range []protocol.ExternalBrowserAction{"switch_window", "close_window", "list_windows", "new_tab", "navigate", "get_cookies", "evaluate_js", "file_upload", "downloads", "switch_to_frame"} {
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
			if len(b.Sessions()) != 0 {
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
	g := b.sessions[id]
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
	if err := <-closed; err != nil || len(b.Sessions()) != 0 {
		t.Fatalf("close_session: %v, slots: %d", err, len(b.Sessions()))
	}
}

func TestGrantLifecycle(t *testing.T) {
	b, id := tabFixture(t)
	pair := Call{Session: id, Action: "switch_window", Arguments: json.RawMessage(`{"handle":"active-tab"}`)}
	pair.Check = func(context.Context) error { return tabDenied("plugin revoked") }
	_, err := b.Execute(t.Context(), pair)
	requireDenied(t, err)
	if len(b.Sessions()) != 0 {
		t.Fatal("revoked call opened a listener")
	}
	pair.Check = nil
	if _, err := b.Execute(t.Context(), pair); err != nil {
		t.Fatal(err)
	}
	_, err = b.Execute(t.Context(), pair)
	requireDenied(t, err)
	b.mu.Lock()
	g := b.sessions[id]
	b.arm(id, g, time.Millisecond)
	b.mu.Unlock()
	select {
	case <-g.ready:
	case <-time.After(time.Second):
		t.Fatal("grant did not expire")
	}
	_, err = b.Execute(t.Context(), Call{Session: id, Action: "page_info", Arguments: json.RawMessage(`{}`)})
	requireDenied(t, err)
	if _, err := b.Execute(t.Context(), pair); err != nil {
		t.Fatal(err)
	}
	b.release(id, g)
	if len(b.Sessions()) != 1 {
		t.Fatal("old grant closed a new session")
	}
	b.Shutdown()
	if _, err := b.Execute(t.Context(), pair); err == nil {
		t.Fatal("pairing after shutdown")
	}
}

func TestBackgroundTabBridge(t *testing.T) {
	for _, tc := range []struct {
		name              string
		control, mismatch bool
	}{
		{name: "read"}, {name: "control", control: true}, {name: "mode mismatch", mismatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, id := tabFixture(t)
			call := func(a protocol.ExternalBrowserAction, args string) error {
				_, err := b.Execute(t.Context(), Call{Session: id, Action: a, Arguments: json.RawMessage(args)})
				return err
			}
			if err := call("switch_window", `{"handle":"background-tabs"}`); err != nil {
				t.Fatal(err)
			}
			g := b.sessions[id]
			requireDenied(t, call("navigate", `{"url":"https://example.org"}`))
			input, send := io.Pipe()
			receive, output := io.Pipe()
			defer input.Close()
			defer send.Close()
			defer receive.Close()
			defer output.Close()
			done := make(chan error, 1)
			go func() { err := tabbridge.Host(tabbridge.Origin, input, output); _ = output.Close(); done <- err }()
			if err := tabbridge.Write(send, map[string]any{"code": g.code, "control": tc.control, "background": !tc.mismatch}); err != nil {
				t.Fatal(err)
			}
			var ack struct{ Paired bool }
			err := tabbridge.Read(receive, &ack)
			<-g.ready
			if tc.mismatch {
				if err == nil || ack.Paired {
					t.Fatal("accepted incompatible mode")
				}
				requireDenied(t, call("snapshot", "{}"))
				return
			}
			if err != nil || !ack.Paired {
				t.Fatal("could not connect")
			}
			for _, action := range []protocol.ExternalBrowserAction{"get_cookies", "evaluate_js", "file_upload", "new_window"} {
				requireDenied(t, call(action, "{}"))
			}
			if !tc.control {
				requireDenied(t, call("screenshot", "{}"))
				requireDenied(t, call("print_to_pdf", "{}"))
				requireDenied(t, call("click", `{"ref":"e7"}`))
			}
			actions := []protocol.ExternalBrowserAction{"navigate", "list_windows", "switch_window", "snapshot"}
			if tc.control {
				actions = append(actions, "new_tab", "click", "close_window")
			}
			for i, action := range actions {
				result := make(chan error, 1)
				go func() { result <- call(action, `{"url":"https://example.org","handle":"tab","ref":"e7"}`) }()
				var req struct {
					ID     int
					Action string
				}
				if tabbridge.Read(receive, &req) != nil || req.ID != i+1 || req.Action != string(action) {
					t.Fatalf("unexpected message %+v", req)
				}
				if err := tabbridge.Write(send, map[string]any{"id": req.ID, "result": map[string]bool{"success": true}}); err != nil {
					t.Fatal(err)
				}
				if err := <-result; err != nil {
					t.Fatal(err)
				}
			}
			_ = send.Close()
			<-done
			select {
			case <-g.done:
			case <-time.After(time.Second):
				t.Fatal("idle disconnect did not release the session")
			}
			if len(b.Sessions()) != 0 {
				t.Fatal("stale grant after extension disconnect")
			}
			requireDenied(t, call("snapshot", "{}"))
			if err := call("close_session", "{}"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
