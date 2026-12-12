package client

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type resumeTestTransport struct {
	mu          sync.Mutex
	node        protocol.NodeID
	topics      []protocol.Topic
	onSubscribe func(topic protocol.Topic) (link.Subscription, error)
	connWatch   chan link.ConnectionInfo
}

func (t *resumeTestTransport) Target() protocol.NodeID { return t.node }
func (t *resumeTestTransport) WatchConnection(ctx context.Context, onChange func(link.ConnectionInfo)) error {
	if t.connWatch == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case info := <-t.connWatch:
			onChange(info)
		}
	}
}
func (t *resumeTestTransport) Dispatch(context.Context, protocol.Request) (link.Admission, error) {
	return link.Admission{}, fault(protocol.ErrorCodeUnavailable, "unexpected dispatch")
}
func (t *resumeTestTransport) Open(context.Context, protocol.StreamID) (link.Stream, error) {
	return nil, fault(protocol.ErrorCodeUnavailable, "unexpected stream")
}
func (t *resumeTestTransport) Subscribe(_ context.Context, topic protocol.Topic) (link.Subscription, error) {
	t.mu.Lock()
	t.topics = append(t.topics, topic)
	fn := t.onSubscribe
	t.mu.Unlock()
	return fn(topic)
}

func TestSeedSnapshotAndNodeResumeBatch(t *testing.T) {
	t.Parallel()
	node := protocol.NodeID{1}
	user := protocol.User{ID: protocol.UserID{9}, State: "active"}
	cached := projectionSnapshot(5)
	cached.User = &user
	s1 := projectionSession(1, 1)
	s2 := projectionSession(2, 1)
	cached.Sessions = []protocol.Session{s1}
	cached.Worktrees = []protocol.Worktree{{ID: s1.Worktree}, {ID: s2.Worktree}}

	stream := &clientSubscription{updates: make(chan protocol.Update, 4), closed: make(chan struct{})}
	stream.updates <- protocol.Update{
		Kind: "events",
		Data: protocol.UpdateEventsPayload{
			Events: []protocol.EventEnvelope{
				{Node: node, Cursor: 6, Event: protocol.Event{Kind: "session_changed", Data: s2}},
			},
		},
	}

	transport := &resumeTestTransport{
		node: node,
		onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
			if topic.Kind != "node_resume" {
				t.Errorf("expected node_resume topic, got %q", topic.Kind)
			}
			resume, ok := topic.Data.(protocol.NodeResumeTopic)
			if !ok || resume.Cursor != 5 || resume.User == nil || *resume.User != user.ID {
				t.Errorf("unexpected resume payload: %#v", topic.Data)
			}
			return stream, nil
		},
	}

	controller := New(transport)
	defer controller.Close()
	if err := controller.SeedSnapshot(cached); err != nil {
		t.Fatalf("SeedSnapshot: %v", err)
	}
	if err := controller.Start(t.Context()); err != nil {
		t.Fatalf("Start with node_resume: %v", err)
	}
	got := controller.Snapshot()
	if got.Cursor != 6 || len(got.Sessions) != 2 {
		t.Fatalf("resumed snapshot cursor=%d sessions=%d, want cursor=6 sessions=2", got.Cursor, len(got.Sessions))
	}
}

func TestNodeResumeFallsBackToLegacyNodeTopic(t *testing.T) {
	t.Parallel()
	node := protocol.NodeID{1}
	cached := projectionSnapshot(5)
	fresh := projectionSnapshot(7)
	transport := &resumeTestTransport{
		node: node,
		onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
			if topic.Kind == "node_resume" {
				return nil, fault(protocol.ErrorCodePermissionDenied, "unknown topic on older node")
			}
			return testSubscription(fresh), nil
		},
	}
	controller := New(transport)
	defer controller.Close()
	if err := controller.SeedSnapshot(cached); err != nil {
		t.Fatalf("SeedSnapshot: %v", err)
	}
	if err := controller.Start(t.Context()); err != nil {
		t.Fatalf("Start fallback: %v", err)
	}
	if got := controller.Snapshot().Cursor; got != 7 {
		t.Fatalf("fallback snapshot cursor=%d, want 7", got)
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if len(transport.topics) != 2 || transport.topics[0].Kind != "node_resume" || transport.topics[1].Kind != "node" {
		t.Fatalf("topics = %#v, want [node_resume, node]", transport.topics)
	}
}

func TestWatchViewOmitsSnapshotOnTelemetryOnlyTick(t *testing.T) {
	t.Parallel()
	node := protocol.NodeID{1}
	snap := projectionSnapshot(3)
	connCh := make(chan link.ConnectionInfo, 2)
	transport := &resumeTestTransport{
		node:      node,
		connWatch: connCh,
		onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
			return testSubscription(snap), nil
		},
	}
	controller := New(transport)
	defer controller.Close()
	observer, err := controller.Watch(t.Context(), "watch", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()

	// Wait for the connected view containing the full snapshot.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		raw, err := observer.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Connected bool             `json:"connected"`
			Snapshot  *json.RawMessage `json:"snapshot"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		if v.Connected && v.Snapshot != nil {
			break
		}
	}

	// Trigger a telemetry-only update (no snapshot revision change).
	route := link.RouteP2P
	rtt := uint64(4)
	connCh <- link.ConnectionInfo{Route: &route, RTTMS: &rtt}
	raw, err := observer.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		SnapshotUnchanged bool             `json:"snapshot_unchanged"`
		Snapshot          *json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if !v.SnapshotUnchanged || v.Snapshot != nil {
		t.Fatalf("telemetry-only tick should omit snapshot and set snapshot_unchanged, got %s", raw)
	}
}

func TestSnapshotFileCacheRoundTrip(t *testing.T) {
	t.Parallel()
	node := protocol.NodeID{1}
	snap := projectionSnapshot(9)
	path := filepath.Join(t.TempDir(), "remote-cache", "node.json")
	if err := SaveSnapshotFile(path, snap); err != nil {
		t.Fatalf("SaveSnapshotFile: %v", err)
	}
	loaded, ok := LoadSnapshotFile(path, node)
	if !ok || loaded.Cursor != 9 || loaded.Node != node {
		t.Fatalf("LoadSnapshotFile = (%+v, %v), want cursor 9", loaded, ok)
	}
	if _, ok := LoadSnapshotFile(path, protocol.NodeID{2}); ok {
		t.Fatal("LoadSnapshotFile accepted mismatched NodeID")
	}
}

func TestResumeAcceptsAuthoritativeSnapshotAfterRestore(t *testing.T) {
	t.Parallel()
	for _, wrongNode := range []bool{false, true} {
		cached := projectionSnapshot(50)
		cached.Sessions = []protocol.Session{projectionSession(1, 1)}
		fresh := projectionSnapshot(40)
		if wrongNode {
			fresh.Node = protocol.NodeID{2}
		}
		controller := New(&resumeTestTransport{node: cached.Node, onSubscribe: func(topic protocol.Topic) (link.Subscription, error) {
			if topic.Kind != "node_resume" {
				t.Fatalf("unexpected topic %s", topic.Kind)
			}
			return testSubscription(fresh), nil
		}})
		if err := controller.SeedSnapshot(cached); err != nil {
			t.Fatal(err)
		}
		err := controller.Start(t.Context())
		got := controller.Snapshot()
		connected := controller.Connected()
		controller.Close()
		if wrongNode {
			if faultCode(err) != protocol.ErrorCodeWrongTarget || connected || got.Cursor != 50 {
				t.Fatalf("wrong node replaced cache: cursor=%d err=%v", got.Cursor, err)
			}
			continue
		}
		if err != nil || !connected || got.Cursor != 40 || len(got.Sessions) != 0 || controller.project.providerCursor != 40 {
			t.Fatalf("restored snapshot: connected=%v cursor=%d providers=%d sessions=%d err=%v", connected, got.Cursor, controller.project.providerCursor, len(got.Sessions), err)
		}
		generation := controller.project.generation
		for _, late := range []struct{ generation, cursor uint64 }{{generation - 1, 51}, {generation, 39}} {
			if got, err := controller.project.Apply(late.generation, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(late.cursor)}); err != nil || got != Ignored {
				t.Fatalf("late snapshot %v: %v %v", late, got, err)
			}
		}
	}
}
