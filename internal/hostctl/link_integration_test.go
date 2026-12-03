//go:build integration && !windows

package hostctl

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestLinkCommandJoinsDesktopAsExecutor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	open := func(dir string, headless bool) *node.Node {
		t.Helper()
		n, err := node.StartWithOptions(ctx, dir, node.Options{Network: &scope, Headless: headless})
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
	// Darwin limits Unix socket paths to 104 bytes.
	t.Setenv("TMPDIR", "/tmp")
	root := t.TempDir()
	profile := filepath.Join(root, "e")
	desktop, executor := open(filepath.Join(root, "d"), false), open(profile, true)
	control, err := Listen(profile, executor.Link(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	go control.Serve(ctx)
	for _, role := range []link.PairingRole{link.PairingRemote, link.PairingExecutor} {
		invitation, err := desktop.Link().InviteForRole(ctx, role)
		if err != nil {
			t.Fatal(err)
		}
		broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var claim struct {
				Code string `json:"code"`
			}
			if r.URL.Path != "/v1/codes/redeem" || json.NewDecoder(r.Body).Decode(&claim) != nil || claim.Code != "123456" {
				http.Error(w, "invalid redemption", 400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ticket": invitation.Ticket(), "expires_at_ms": invitation.ExpiresAtMS()})
		}))
		var output bytes.Buffer
		_, err = RunCLI(ctx, []string{"link", "123456", "--pairing-service", broker.URL, "--data-dir", profile}, strings.NewReader(""), &output, io.Discard, CLIHandlers{})
		broker.Close()
		if role == link.PairingRemote {
			_ = invitation.Close()
			if err == nil || !strings.Contains(err.Error(), "scan it on your phone") || executor.Link().Direction(desktop.ID()).Valid() {
				t.Fatalf("phone code was not refused: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := invitation.Paired(ctx); err != nil {
			t.Fatal(err)
		}
		_ = invitation.Close()
		if executor.Link().Direction(desktop.ID()) != link.DirectionController || desktop.Link().Direction(executor.ID()) != link.DirectionHost {
			t.Fatal("incorrect desktop/executor permissions")
		}
		if !strings.Contains(output.String(), "connected to desktop") {
			t.Fatalf("missing CLI confirmation: %q", output.String())
		}
	}
}
