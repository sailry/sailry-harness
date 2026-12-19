package node

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/node/host"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	hostUpdateProbeTTL = 30 * time.Second
	hostUpdateWindow   = 10 * time.Minute
)

type hostUpdateState struct {
	submitMu sync.Mutex
	retryAt  time.Time

	probeMu    sync.Mutex
	probeUntil time.Time
	available  bool
}

// Cache both answers for inspect_host only. Actual submissions always recheck
// support independently of this advisory cache.
func (s *hostUpdateState) supported(release identity.HostRelease, probe func(identity.HostRelease) bool) bool {
	s.probeMu.Lock()
	defer s.probeMu.Unlock()
	if !time.Now().Before(s.probeUntil) {
		s.available = probe(release)
		s.probeUntil = time.Now().Add(hostUpdateProbeTTL)
	}
	return s.available
}

func (node *Node) updateHost(ctx context.Context, request protocol.Request) (protocol.Output, error) {
	return node.startHostUpdate(ctx, request, host.StartSelfUpdateChecked)
}

func (node *Node) startHostUpdate(ctx context.Context, request protocol.Request, start func(context.Context, identity.HostRelease, string, string, func() error) error) (protocol.Output, error) {
	user, ok := store.UserFromContext(ctx)
	if !ok || !user.Administrator || request.Plugin != nil {
		return protocol.Output{}, permissionDenied()
	}
	input, ok := dispatchPayload[protocol.CommandUpdateHostPayload](request.Command.Data)
	if !ok || input.ExpectedCurrent == "" || input.Target == "" {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "Host update requires current and target versions"}
	}
	// The ledger handles replays. Serialize distinct requests through the
	// entire preflight, then allow recovery if the detached installer fails.
	state := &node.hostUpdates
	busy := &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "Host update already in progress"}
	if !state.submitMu.TryLock() {
		return protocol.Output{}, busy
	}
	defer state.submitMu.Unlock()
	if time.Now().Before(state.retryAt) {
		return protocol.Output{}, busy
	}
	// Don't hold a read transaction across release resolution. The callback
	// takes a fresh snapshot immediately before the installer is submitted.
	idle := func() error {
		return node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			return hostUpdateIdle(ctx, db)
		})
	}
	if err := idle(); err != nil {
		return protocol.Output{}, err
	}
	if err := start(ctx, node.hostRelease, input.ExpectedCurrent, input.Target, idle); err != nil {
		return protocol.Output{}, err
	}
	state.retryAt = time.Now().Add(hostUpdateWindow)
	return protocol.Output{Kind: "host_update_started"}, nil
}

func hostUpdateBusy() error {
	return &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "Host has active work or running terminals"}
}

// A controller's snapshot can omit other users' private work. Check only
// existence, across the entire Node, and never infer idle from a failed read.
func hostUpdateIdle(ctx context.Context, db *sql.Conn) error {
	var busy bool
	err := db.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM agent_runs WHERE json_extract(body,'$.status') IN ('queued','running','stopping'))
		OR EXISTS (SELECT 1 FROM agent_background WHERE state IN ('running','pending'))
		OR EXISTS (SELECT 1 FROM terminals WHERE json_extract(body,'$.status.kind')='running')`).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return hostUpdateBusy()
	}
	return nil
}
