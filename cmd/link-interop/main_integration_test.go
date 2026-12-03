//go:build integration

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
)

func TestLinkInteropAgainstHarnessHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	root := t.TempDir()
	hostScope := link.NetworkScope{Bind: "127.0.0.1:0"}
	host, err := node.StartWithOptions(ctx, filepath.Join(root, "host"), node.Options{
		Assembly: hostassembly.Harness(),
		Network:  &hostScope,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})

	offer, err := host.Link().Invite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer offer.Close()

	ticketPath := filepath.Join(root, "ticket.json")
	if err := os.WriteFile(ticketPath, []byte(offer.Ticket()), 0o600); err != nil {
		t.Fatal(err)
	}

	controllerDir := filepath.Join(root, "controller")
	if err := run(controllerDir, ticketPath, "pair", "", link.NetworkScope{}); err != nil {
		t.Fatalf("pair mode failed: %v", err)
	}
	if err := offer.Paired(ctx); err != nil {
		t.Fatalf("invitation was not marked paired: %v", err)
	}
	if err := run(controllerDir, "", "control", "", link.NetworkScope{}); err != nil {
		t.Fatalf("control mode failed: %v", err)
	}
	if err := run(controllerDir, "", "resume", "", link.NetworkScope{}); err != nil {
		t.Fatalf("resume mode failed: %v", err)
	}
}
