package mobile

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type networkTransport struct {
	noticeTransport
	stall    bool
	attempts int
}

func (transport *networkTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	transport.attempts++
	if transport.stall && transport.attempts > 1 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	stream := topicStream{updates: make(chan protocol.Update, 1)}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Cursor = transport.node, uint64(transport.attempts)
	stream.updates <- protocol.Update{Kind: "snapshot", Data: snapshot}
	return stream, nil
}

func TestNetworkChangedSharesProbeAndIsolatesRoutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := &controller{clients: map[protocol.RouteKey]*client.Client{}}
		for id := byte(1); id <= 3; id++ {
			shared := client.New(&networkTransport{noticeTransport: noticeTransport{protocol.NodeID{id}}, stall: id == 1})
			defer shared.Close()
			if err := shared.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			owner.clients[shared.Route()] = shared
		}
		// The overview's client shares a target, but not a node subscription.
		overview := client.New(&networkTransport{noticeTransport: noticeTransport{protocol.NodeID{2}}})
		observer, err := overview.Watch(t.Context(), "watch", nil)
		if err != nil {
			t.Fatal(err)
		}
		view := &observation{observer: observer, clients: []*client.Client{overview}, overview: owner}
		owner.overviews = map[*observation]struct{}{view: {}}
		defer view.close()
		synctest.Wait()
		checks := 0
		release := make(chan struct{})
		check := func(ctx context.Context) error {
			checks++
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		done := make(chan error, 20)
		for range cap(done) {
			go func() { done <- owner.networkChanged(t.Context(), check) }()
		}
		synctest.Wait()
		if checks != 1 {
			t.Fatalf("overlapping Link inspections = %d", checks)
		}
		wait, cancel := context.WithCancel(t.Context())
		go func() { done <- owner.networkChanged(wait, check) }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter: %v", err)
		}
		// A different client may replace a route while the probe is running.
		replacement := client.New(&networkTransport{noticeTransport: noticeTransport{protocol.NodeID{3}}})
		defer replacement.Close()
		if err := replacement.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		owner.mu.Lock()
		owner.clients[replacement.Route()] = replacement
		owner.mu.Unlock()
		close(release)
		start := time.Now()
		for range cap(done) {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if checks != 1 || time.Since(start) != 0 {
			t.Fatal("bridge waited on individual routes or repeated the Link check")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		healthy := owner.clients[protocol.RouteKey{Entry: protocol.NodeID{2}, Target: protocol.NodeID{2}}]
		if healthy.Snapshot().Cursor != 2 || overview.Snapshot().Cursor != 2 || replacement.Snapshot().Cursor != 1 {
			t.Fatal("stalled peer blocked recovery or stale check reached the replacement")
		}
		if err := view.close(); err != nil || len(owner.overviews) != 0 || overview.Connected() {
			t.Fatalf("closed overview was retained: %v", err)
		}
	})
}

func TestNetworkChangedBoundsLinkCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := &controller{}
		start := time.Now()
		err := owner.networkChanged(t.Context(), func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second || owner.network != nil {
			t.Fatalf("controller did not release the timed out Link check: %v", err)
		}
	})
}
