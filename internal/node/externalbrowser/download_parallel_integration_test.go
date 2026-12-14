//go:build integration

package externalbrowser

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestManagedBrowserDownloadOwnership(t *testing.T) {
	if Installed() == "" {
		t.Skip("no local browser")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			w.Header().Set("Content-Disposition", `attachment; filename="report.txt"`)
			fmt.Fprint(w, r.URL.RawQuery)
			return
		}
		fmt.Fprintf(w, `<!doctype html><a id="download" href="/file?%s">Download</a>`, r.URL.RawQuery)
	}))
	defer server.Close()
	temp := func() string {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	b := New(Options{Profile: temp(), Headless: true, DisableAttach: true})
	defer b.Shutdown()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root := temp()
	a, other := protocol.NewSessionID(), protocol.NewSessionID()
	do := func(id protocol.SessionID, action protocol.ExternalBrowserAction, args string) map[string]any {
		t.Helper()
		out, err := b.Execute(ctx, Call{Request: protocol.NewRequestID(), Session: id, Root: root, Action: action, Arguments: json.RawMessage(args)})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		var v map[string]any
		if err := json.Unmarshal(out.Data.(json.RawMessage), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, id := range []protocol.SessionID{a, other} {
		do(id, protocol.ExternalBrowserActionNavigate, `{"url":"`+server.URL+`/?`+id.String()+`"}`)
	}
	ready := make(chan error, 2)
	for _, id := range []protocol.SessionID{a, other} {
		go func() {
			_, err := b.Execute(ctx, Call{Request: protocol.NewRequestID(), Session: id, Root: root, Action: protocol.ExternalBrowserActionClick, Arguments: json.RawMessage(`{"selector":"#download"}`)})
			ready <- err
		}()
	}
	for range 2 {
		if err := <-ready; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []protocol.SessionID{a, other} {
		for until := time.Now().Add(4 * time.Second); ; time.Sleep(40 * time.Millisecond) {
			list, _ := do(id, protocol.ExternalBrowserActionDownloads, "{}")["files"].([]any)
			if len(list) == 1 {
				break
			}
			if len(list) > 1 || time.Now().After(until) {
				t.Fatalf("expected one download per session, got %d; other listing: %v", len(list), do(other, protocol.ExternalBrowserActionDownloads, "{}")["files"])
			}
		}
		saved := do(id, protocol.ExternalBrowserActionSaveDownload, `{"name":"report.txt"}`)
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(saved["path"].(string))))
		if err != nil || string(data) != id.String() {
			t.Fatalf("wrong download owner: got %q for %s: %v", data, id, err)
		}
	}

	// Closing the latest session must leave the older download directory
	// usable, including normal filename disambiguation.
	b.Close(other)
	do(a, protocol.ExternalBrowserActionClick, `{"selector":"#download"}`)
	for until := time.Now().Add(4 * time.Second); ; time.Sleep(40 * time.Millisecond) {
		files, _ := do(a, protocol.ExternalBrowserActionDownloads, "{}")["files"].([]any)
		if len(files) == 2 {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("subsequent download missing: %v", files)
		}
	}
	do(a, protocol.ExternalBrowserActionSaveDownload, `{"name":"report (1).txt"}`)
}
