package externalbrowser

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseDevToolsActivePort(t *testing.T) {
	port, wsPath, ok := parseDevToolsActivePort("9222\n/devtools/browser/abc-123\n")
	if !ok || port != 9222 || wsPath != "/devtools/browser/abc-123" {
		t.Fatalf("valid parse = (%d, %q, %v)", port, wsPath, ok)
	}
	port, wsPath, ok = parseDevToolsActivePort("45123\r\n/devtools/browser/win-456\r\n")
	if !ok || port != 45123 || wsPath != "/devtools/browser/win-456" {
		t.Fatalf("crlf parse = (%d, %q, %v)", port, wsPath, ok)
	}
	for _, bad := range []string{
		"",
		"9222",
		"0\n/devtools/browser/abc",
		"70000\n/devtools/browser/abc",
		"notaport\n/devtools/browser/abc",
		"9222\n/devtools/page/abc",
		"9222\n/devtools/browser/",
		"9222\n/devtools/browser/bad path",
	} {
		if _, _, ok := parseDevToolsActivePort(bad); ok {
			t.Fatalf("expected parseDevToolsActivePort(%q) to fail", bad)
		}
	}
}

func TestDiscoverRunningCDPFrom(t *testing.T) {
	dir := t.TempDir()

	// Stale port (nothing listening) should be skipped fast.
	staleListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stalePort := staleListener.Addr().(*net.TCPAddr).Port
	_ = staleListener.Close()
	staleFile := filepath.Join(dir, "stale")
	if err := os.WriteFile(staleFile, []byte(fmt.Sprintf("%d\n/devtools/browser/stale\n", stalePort)), 0o600); err != nil {
		t.Fatal(err)
	}

	// Live port should be discovered immediately.
	liveListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer liveListener.Close()
	livePort := liveListener.Addr().(*net.TCPAddr).Port
	liveFile := filepath.Join(dir, "live")
	if err := os.WriteFile(liveFile, []byte(fmt.Sprintf("%d\n/devtools/browser/live-id\n", livePort)), 0o600); err != nil {
		t.Fatal(err)
	}

	got := discoverRunningCDPFrom(context.Background(), []string{staleFile, liveFile}, "")
	want := fmt.Sprintf("ws://127.0.0.1:%d/devtools/browser/live-id", livePort)
	if got != want {
		t.Fatalf("discoverRunningCDPFrom = %q, want %q", got, want)
	}

	// HTTP /json/version fallback when no DevToolsActivePort is live.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/version" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"webSocketDebuggerUrl": "ws://127.0.0.1:9222/devtools/browser/http-id",
		})
	}))
	defer srv.Close()

	gotHTTP := discoverRunningCDPFrom(context.Background(), []string{staleFile}, srv.URL)
	if gotHTTP != "ws://127.0.0.1:9222/devtools/browser/http-id" {
		t.Fatalf("HTTP fallback = %q", gotHTTP)
	}
}

func TestElementSelectorRefAndCSS(t *testing.T) {
	sel, err := elementSelector(map[string]any{"ref": "e12"})
	if err != nil || sel != `[data-sailry-ref="e12"]` {
		t.Fatalf("ref selector = (%q, %v)", sel, err)
	}
	sel, err = elementSelector(map[string]any{"ref": "e3", "selector": "#fallback"})
	if err != nil || sel != `[data-sailry-ref="e3"]` {
		t.Fatalf("ref should take precedence over selector: (%q, %v)", sel, err)
	}
	sel, err = elementSelector(map[string]any{"selector": "#submit"})
	if err != nil || sel != "#submit" {
		t.Fatalf("css fallback = (%q, %v)", sel, err)
	}
	for _, bad := range []string{"e", "12", "x1", `e1"]`, "e1, body"} {
		if _, err := elementSelector(map[string]any{"ref": bad}); err == nil {
			t.Fatalf("expected invalid ref %q to be rejected", bad)
		}
	}
	if _, err := elementSelector(map[string]any{}); err == nil {
		t.Fatal("expected missing ref and selector to fail")
	}

	optSel, ok, err := optionalElementSelector(map[string]any{})
	if err != nil || ok || optSel != "" {
		t.Fatalf("empty optional selector = (%q, %v, %v)", optSel, ok, err)
	}
	optSel, ok, err = optionalElementSelector(map[string]any{"ref": "e7"})
	if err != nil || !ok || optSel != `[data-sailry-ref="e7"]` {
		t.Fatalf("optional ref = (%q, %v, %v)", optSel, ok, err)
	}
}

func TestShouldUseVisibleWindow(t *testing.T) {
	if shouldUseVisibleWindow(Options{Headless: true}) {
		t.Fatal("Headless=true must disable visible window")
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if !shouldUseVisibleWindow(Options{}) {
			t.Fatalf("desktop OS %s should default to visible window", runtime.GOOS)
		}
	}
	if strings.Contains(Installed(), "does-not-exist") {
		t.Fatal("unexpected Installed() path")
	}
}
