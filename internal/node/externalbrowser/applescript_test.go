package externalbrowser

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWrapAndDecodeAppleScriptJS(t *testing.T) {
	js, err := wrapAppleScriptJS(`function(arg){ return arg.x + 1; }`, map[string]int{"x": 41})
	if err != nil {
		t.Fatalf("wrapAppleScriptJS failed: %v", err)
	}
	if !strings.Contains(js, `{"x":41}`) || !strings.Contains(js, `JSON.stringify({ok:true`) {
		t.Fatalf("unexpected wrapped JS: %s", js)
	}

	val, err := decodeAppleScriptJS(`{"ok":true,"value":{"title":"Hello","count":2}}`)
	if err != nil {
		t.Fatalf("decodeAppleScriptJS success failed: %v", err)
	}
	m, ok := val.(map[string]any)
	if !ok || m["title"] != "Hello" {
		t.Fatalf("unexpected decoded value: %#v", val)
	}

	if _, err := decodeAppleScriptJS(`{"ok":false,"error":"element not found"}`); err == nil || !strings.Contains(err.Error(), "element not found") {
		t.Fatalf("expected error envelope failure, got %v", err)
	}

	if _, err := decodeAppleScriptJS("   "); err == nil || !strings.Contains(err.Error(), "empty result") {
		t.Fatalf("expected empty result error, got %v", err)
	}

	if _, err := decodeAppleScriptJS("{not-json"); err == nil || !strings.Contains(err.Error(), "malformed result") {
		t.Fatalf("expected malformed result error, got %v", err)
	}
}

func TestStartupPrioritySkipsProbesWhenDisableAttach(t *testing.T) {
	browsers := New(Options{
		Profile:       t.TempDir(),
		DisableAttach: true,
	})
	defer browsers.Shutdown()

	if got := browsers.discover(context.Background()); got != "" {
		t.Fatalf("expected DisableAttach discover to return empty, got %q", got)
	}
	if got := browsers.discoverAppleScript(context.Background()); got != "" {
		t.Fatalf("expected DisableAttach discoverAppleScript to return empty, got %q", got)
	}
}

func TestStartupPriorityTriesCDPThenAppleScript(t *testing.T) {
	browsers := New(Options{
		Profile: t.TempDir(),
	})
	defer browsers.Shutdown()

	var order []string
	browsers.discover = func(context.Context) string {
		order = append(order, "cdp")
		return ""
	}
	browsers.discoverAppleScript = func(context.Context) string {
		order = append(order, "applescript_probe")
		return "Google Chrome"
	}
	sentinel := errors.New("applescript stub error")
	browsers.startAppleScript = func(_ context.Context, app string, _ clockwork.Clock) (*appleScriptSession, error) {
		order = append(order, "applescript_start:"+app)
		return nil, sentinel
	}

	// Pass an invalid executable so if fallback to managed Chrome runs, it fails
	// quickly without launching a real browser.
	_, err := browsers.start(context.Background(), protocol.NewSessionID(), "/nonexistent/chrome-binary")
	if err == nil {
		t.Fatal("expected start to fail with nonexistent executable after stubbed AppleScript error")
	}

	wantPrefix := []string{"cdp", "applescript_probe", "applescript_start:Google Chrome"}
	if len(order) < len(wantPrefix) {
		t.Fatalf("unexpected probe order: %v", order)
	}
	for i, want := range wantPrefix {
		if order[i] != want {
			t.Fatalf("probe order[%d] = %q, want %q (full: %v)", i, order[i], want, order)
		}
	}
}
