//go:build integration && !windows && !sailry_no_remote

package hostctl

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
)

func TestShareCommandPairsAndCancels(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp") // Keep the Darwin socket path short.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root := t.TempDir()
	open := func(dir string, headless bool) *node.Node {
		t.Helper()
		n, err := node.StartWithOptions(ctx, dir, node.Options{Network: &link.NetworkScope{Bind: "127.0.0.1:0", Internet: true}, Headless: headless})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := n.Stop(context.Background()); err != nil {
				t.Error(err)
			}
		})
		return n
	}
	profile := filepath.Join(root, "e")
	desktop, executor := open(filepath.Join(root, "d"), false), open(profile, true)
	control, err := Listen(profile, executor.Link(), link.NewLocal(executor.ID(), executor.ID(), executor))
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	go control.Serve(ctx)
	for _, abort := range []bool{true, false} {
		testShareSession(t, ctx, profile, desktop, executor, abort)
	}
}

func testShareSession(t *testing.T, ctx context.Context, profile string, desktop, executor *node.Node, abort bool) {
	t.Helper()
	type publication struct {
		Ticket  string `json:"ticket"`
		Expires uint64 `json:"expires_at_ms"`
	}
	tickets := make(chan publication, 1)
	cancelled := make(chan struct{}, 1)
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/codes":
			var p publication
			if json.NewDecoder(r.Body).Decode(&p) != nil || p.Ticket == "" {
				http.Error(w, "missing invitation", 400)
				return
			}
			tickets <- p
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "012345", "expires_at_ms": p.Expires, "cancel_token": strings.Repeat("a", 64)})
		case "/v1/codes/redeem":
			var claim struct {
				Code string `json:"code"`
			}
			if json.NewDecoder(r.Body).Decode(&claim) != nil || claim.Code != "012345" {
				http.Error(w, "invalid redemption", 400)
				return
			}
			_ = json.NewEncoder(w).Encode(<-tickets)
		case "/v1/codes/cancel":
			cancelled <- struct{}{}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer broker.Close()
	scope, stop := context.WithCancel(ctx)
	defer stop()
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	go func() {
		defer writer.Close()
		_, err := RunCLI(scope, []string{"share", "--data-dir", profile, "--pairing-service", broker.URL, "--relay", "direct"}, strings.NewReader(""), writer, io.Discard, CLIHandlers{})
		done <- err
	}()
	scanner := bufio.NewScanner(reader)
	var ready, paired bool
	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, "Pairing code: 012345") {
			ready = true
			if abort {
				stop()
			} else if _, err := desktop.Link().PairPINForRole(scope, broker.URL, "012345", new(link.PairingClaim), link.PairingHost); err != nil {
				t.Fatal(err)
			}
		}
		if strings.Contains(line, "Desktop connected.") {
			paired = true
		}
	}
	err := <-done
	if !ready || abort && !errors.Is(err, context.Canceled) || !abort && (err != nil || !paired) {
		t.Fatalf("share abort=%t ready=%t paired=%t error=%v", abort, ready, paired, err)
	}
	select {
	case <-cancelled:
	case <-ctx.Done():
		t.Fatal("Host did not cancel the code")
	}
	if abort {
		if _, err := desktop.Link().PairPINForRole(ctx, broker.URL, "012345", new(link.PairingClaim), link.PairingHost); err == nil || executor.Link().Direction(desktop.ID()).Valid() {
			t.Fatal("cancelled ticket still usable")
		}
	} else if executor.Link().Direction(desktop.ID()) != link.DirectionController || desktop.Link().Direction(executor.ID()) != link.DirectionHost {
		t.Fatal("incorrect desktop/Host permissions")
	}
}
