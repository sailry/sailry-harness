package node

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Only the marker is needed for the device management module gate. No device
// method, real installer, or network transport should run in this test.
type hostUpdateTestDevice struct{ deviceManager }

func TestHostUpdateRemoteAdmin(t *testing.T) {
	ctx := t.Context()
	node := &Node{profile: &Profile{}, headless: true, hostSampler: hostUpdateTestDevice{}}
	if !node.modules.DeviceManagementEnabled() {
		t.Skip("device management not compiled")
	}
	db, err := store.OpenWithSchema(ctx, t.TempDir(), node.ID(), `CREATE TABLE IF NOT EXISTS terminals (id TEXT PRIMARY KEY,worktree TEXT REFERENCES worktrees(id) ON DELETE CASCADE,owner TEXT REFERENCES users(id),body BLOB NOT NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	node.profile.Store = db
	admin, other := protocol.NodeID{21}, protocol.NodeID{22}
	if err := db.Node.Write(ctx, func(conn *sql.Conn) error {
		if err := store.PairLinkPeer(ctx, conn, admin, link.DirectionController); err != nil {
			return err
		}
		return store.PairLinkPeer(ctx, conn, other, link.DirectionController)
	}); err != nil {
		t.Fatal(err)
	}
	request := protocol.NewRequest(node.ID(), protocol.Command{Kind: "update_host", Data: &protocol.CommandUpdateHostPayload{ExpectedCurrent: "1.0.0", Target: "1.1.0"}})
	verified, err := node.authorizeCommand(ctx, admin, request)
	if err != nil {
		t.Fatal(err)
	}
	if user, ok := store.UserFromContext(verified); !ok || user.Local || !user.Administrator {
		t.Fatal("expected a remote administrator")
	}
	checkFault := func(err error, want protocol.ErrorCode) {
		t.Helper()
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != want {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	_, err = node.authorizeCommand(ctx, other, request)
	checkFault(err, protocol.ErrorCodePermissionDenied)
	plugin := request
	scope := protocol.DefaultPluginContext()
	plugin.Plugin = &scope
	_, err = node.authorizeCommand(ctx, admin, plugin)
	checkFault(err, protocol.ErrorCodePermissionDenied)
	_, err = node.authorizeCommand(context.WithValue(verified, capturedDispatchKey{}, true), admin, request)
	checkFault(err, protocol.ErrorCodePermissionDenied)
	calls := 0
	start := func(_ context.Context, _ identity.HostRelease, current, target string, idle func() error) error {
		calls++
		if current != "1.0.0" || target != "1.1.0" {
			t.Fatalf("changed update assertion: %s -> %s", current, target)
		}
		if calls == 1 {
			return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "release changed"}
		}
		return idle()
	}
	_, err = node.startHostUpdate(ctx, request, start)
	checkFault(err, protocol.ErrorCodePermissionDenied)
	if err := db.Node.Write(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `INSERT INTO terminals(id,body) VALUES ('private','{"status":{"kind":"running"}}')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, err = node.startHostUpdate(verified, request, start)
	checkFault(err, protocol.ErrorCodeBusy)
	if err := db.Node.Write(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `UPDATE terminals SET body='{"status":{"kind":"closed"}}'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, err = node.startHostUpdate(verified, request, start)
	checkFault(err, protocol.ErrorCodeUnavailable)
	// Work starts while resolving the trusted release. A second submission
	// must not enter, and the final check must see the new terminal.
	_, err = node.startHostUpdate(verified, request, func(_ context.Context, _ identity.HostRelease, _, _ string, idle func() error) error {
		_, concurrent := node.startHostUpdate(verified, request, start)
		checkFault(concurrent, protocol.ErrorCodeBusy)
		if err := db.Node.Write(ctx, func(conn *sql.Conn) error {
			_, err := conn.ExecContext(ctx, `UPDATE terminals SET body='{"status":{"kind":"running"}}'`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return idle()
	})
	checkFault(err, protocol.ErrorCodeBusy)
	if err := db.Node.Write(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `DELETE FROM terminals`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	out, err := node.startHostUpdate(verified, request, start)
	if err != nil || out.Kind != "host_update_started" {
		t.Fatalf("start: %v, %v", out, err)
	}
	_, err = node.startHostUpdate(verified, request, start)
	checkFault(err, protocol.ErrorCodeBusy)
	if calls != 2 {
		t.Fatalf("installer submissions: %d", calls)
	}
	// No restart: simulate expiration without sleeping or starting a timer.
	node.hostUpdates.retryAt = node.hostUpdates.retryAt.Add(-hostUpdateWindow)
	retry := protocol.NewRequest(node.ID(), request.Command)
	out, err = node.startHostUpdate(verified, retry, start)
	if err != nil || out.Kind != "host_update_started" || calls != 3 {
		t.Fatalf("retry after expiry: %v, %v, calls=%d", out, err, calls)
	}
}

func TestHostUpdateProbeCache(t *testing.T) {
	var state hostUpdateState
	var release identity.HostRelease
	calls := 0
	probe := func(identity.HostRelease) bool {
		calls++
		return calls == 2
	}
	for i, want := range []bool{false, true, false} {
		for range 3 {
			if got := state.supported(release, probe); got != want || calls != i+1 {
				t.Fatalf("support = %v, probes = %d; want %v, %d", got, calls, want, i+1)
			}
		}
		state.probeUntil = time.Now().Add(-time.Second)
	}
}
