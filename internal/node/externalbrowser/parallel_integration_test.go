//go:build integration

package externalbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Drive independent sessions through one managed browser. No external
// debugger, existing browser profile or system input is used.
func TestManagedBrowserParallelSessions(t *testing.T) {
	if Installed() == "" {
		t.Skip("no local browser")
	}
	entered := make(chan struct{}, 1)
	popup := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/popup" {
			popup <- struct{}{}
		}
		if r.URL.Path == "/slow" {
			select {
			case entered <- struct{}{}:
			case <-r.Context().Done():
			}
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `<!doctype html><input id="name"><button id="go" onclick="document.getElementById('out').textContent=document.getElementById('name').value">Go</button><p id="out"></p><a id="popup" href="/popup" target="_blank">Popup</a>`)
	}))
	defer server.Close()
	b := New(Options{Profile: t.TempDir(), Headless: true, DisableAttach: true})
	defer b.Shutdown()
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	a, other := protocol.NewSessionID(), protocol.NewSessionID()
	root := t.TempDir()
	call := func(ctx context.Context, id protocol.SessionID, action protocol.ExternalBrowserAction, args string) (map[string]any, error) {
		output, err := b.Execute(ctx, Call{Request: protocol.NewRequestID(), Session: id, Root: root, Action: action, Arguments: json.RawMessage(args)})
		if err != nil {
			return nil, err
		}
		var response struct {
			Result map[string]any `json:"result"`
		}
		err = json.Unmarshal(output.Data.(json.RawMessage), &response)
		return response.Result, err
	}
	do := func(id protocol.SessionID, action protocol.ExternalBrowserAction, args string) map[string]any {
		t.Helper()
		result, err := call(ctx, id, action, args)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return result
	}
	handle := func(id protocol.SessionID) string {
		t.Helper()
		info := do(id, protocol.ExternalBrowserActionListWindows, "{}")
		current, _ := info["current_window"].(string)
		windows, _ := info["windows"].([]any)
		if current == "" || len(windows) != 1 || windows[0] != current {
			t.Fatalf("unexpected session windows: %v", info)
		}
		return current
	}
	for _, id := range []protocol.SessionID{a, other} {
		do(id, protocol.ExternalBrowserActionNavigate, `{"url":"`+server.URL+`/"}`)
	}
	left, right := handle(a), handle(other)
	if left == right {
		t.Fatal("sessions share a page")
	}
	for id, foreign := range map[protocol.SessionID]string{a: right, other: left} {
		if _, err := call(ctx, id, protocol.ExternalBrowserActionSwitchWindow, `{"handle":"`+foreign+`"}`); err == nil {
			t.Fatal("selected another session's page")
		}
	}
	// Leave a popup unselected and never list it from its owner's session.
	// Closing the owner must still release it.
	do(a, protocol.ExternalBrowserActionClick, `{"selector":"#popup"}`)
	select {
	case <-popup:
	case <-ctx.Done():
		t.Fatal("popup did not open")
	}
	stall, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := call(stall, a, protocol.ExternalBrowserActionNavigate, `{"url":"`+server.URL+`/slow"}`)
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("navigation returned early: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	do(other, protocol.ExternalBrowserActionType, `{"selector":"#name","text":"parallel"}`)
	do(other, protocol.ExternalBrowserActionClick, `{"selector":"#go"}`)
	verify := func() {
		t.Helper()
		if got := do(other, protocol.ExternalBrowserActionExtractText, `{"selector":"#out"}`)["text"]; got != "parallel" || handle(other) != right {
			t.Fatalf("sibling page changed: %v", got)
		}
	}
	verify()
	select {
	case err := <-done:
		t.Fatalf("navigation not blocked: %v", err)
	default:
	}
	stop()
	var why *protocol.Fault
	if err := <-done; !errors.As(err, &why) || why.Code != protocol.ErrorCodeCancelled {
		t.Fatalf("interruption: %v", err)
	}
	verify()
	b.mu.Lock()
	shared := b.shared
	b.mu.Unlock()
	if shared == nil {
		t.Fatal("managed browser closed with an active sibling")
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(30 * time.Millisecond) {
		targets, err := chromedp.Targets(shared.rootCtx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, target := range targets {
			if target.Type == "page" && string(target.TargetID) != right {
				found = true
			}
		}
		if !found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("interrupted session retained a target")
		}
	}
}
