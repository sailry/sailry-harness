package live

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type nodePushTransport struct {
	conversationTestTransport
	nodeMu   sync.Mutex
	nodeSubs []*conversationTestSubscription
}

func (t *nodePushTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind == "node" {
		s := &conversationTestSubscription{updates: make(chan protocol.Update, 64), closed: make(chan struct{})}
		s.updates <- protocol.Update{Kind: "snapshot", Data: t.snapshot}
		t.nodeMu.Lock()
		t.nodeSubs = append(t.nodeSubs, s)
		t.nodeMu.Unlock()
		return s, nil
	}
	return t.conversationTestTransport.Subscribe(ctx, topic)
}

func (t *nodePushTransport) pushNode(u protocol.Update) {
	t.nodeMu.Lock()
	subs := append([]*conversationTestSubscription(nil), t.nodeSubs...)
	t.nodeMu.Unlock()
	for _, s := range subs {
		s.updates <- u
	}
}

func snapshotWithNoticesFixture(noticeCount int) protocol.Snapshot {
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	project := protocol.ProjectID{1}
	worktree := protocol.WorktreeID{1}
	provider := protocol.ProviderID{1}
	snap.Projects = []protocol.Project{{ID: project, Name: "Workspace", Path: "/workspace"}}
	snap.Worktrees = []protocol.Worktree{{ID: worktree, Project: &project, Path: "/workspace", Main: true}}
	snap.Providers = []protocol.ConversationProvider{{
		ID:             provider,
		Revision:       1,
		Enabled:        true,
		Name:           "Provider",
		Api:            "responses",
		Authentication: "api_key",
		Models: []protocol.ConversationModel{{
			ID:            "model-1",
			Context:       200_000,
			DefaultEffort: protocol.Effort{Kind: "default"},
		}},
	}}
	for i := range 20 {
		sess := protocol.DefaultSession()
		sess.ID = protocol.SessionID{byte(i + 1)}
		sess.Worktree = worktree
		sess.Project = &project
		sess.CreationOrder = uint64(i + 1)
		sess.Config.Provider, sess.Config.Model = provider, "model-1"
		sess.Activity.Title = "Session"
		snap.Sessions = append(snap.Sessions, sess)
	}
	for i := range noticeCount {
		finished := int64(1_700_000_001_000 + i*1000)
		snap.Notifications = append(snap.Notifications, protocol.NotificationNotice{
			ID:          protocol.NotificationID{byte(i + 1)},
			Sequence:    uint64(i + 1),
			Package:     "pkg",
			TimestampMs: finished,
			Content: protocol.NotificationDraft{
				Kind:    protocol.NotificationKindSuccess,
				Title:   "Completed",
				Message: "Task finished",
				Session: &snap.Sessions[0].ID,
				Details: &protocol.NotificationDetails{
					Kind: "task",
					Data: protocol.NotificationDetailsTask{
						Status:     protocol.ConversationStatusCompleted,
						FinishedMs: &finished,
					},
				},
			},
		})
	}
	return snap
}

func TestNotifierSkipsUnchangedControllerEvents(t *testing.T) {
	snap := snapshotWithNoticesFixture(10)
	transport := &nodePushTransport{conversationTestTransport: conversationTestTransport{snapshot: snap}}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()

	prefs := preferences.Open(filepath.Join(t.TempDir(), "preferences.json"))
	notifier := NewNotifier(controller, prefs)
	defer notifier.Close()

	var scheduled atomic.Int64
	var delivered atomic.Int64
	notifier.SetUpdate(func(fn func()) {
		scheduled.Add(1)
		fn()
	})
	notifier.SetNotify(func(id, title, body, session string) {
		delivered.Add(1)
	})
	scheduled.Store(0)
	delivered.Store(0)

	// Push 20 unrelated conversation_changed events; Notifier must skip them
	// without scheduling work or delivering duplicate notifications.
	for i := range 20 {
		activity := snap.Sessions[0].Activity
		activity.Queued = uint32(i % 2)
		transport.pushNode(protocol.Update{
			Kind: "event",
			Data: protocol.EventEnvelope{
				Node:   snap.Node,
				Cursor: uint64(i + 1),
				Event: protocol.Event{
					Kind: "conversation_changed",
					Data: protocol.EventConversationChangedPayload{
						Session:  snap.Sessions[0].ID,
						Activity: &activity,
					},
				},
			},
		})
	}
	// Wait until the final event has been applied to the projection.
	for controller.Revision() < 21 {
		if t.Context().Err() != nil {
			t.Fatal("timed out waiting for events")
		}
	}
	if got := scheduled.Load(); got != 0 {
		t.Fatalf("unrelated conversation_changed events scheduled notifier %d times, want 0", got)
	}
	if got := delivered.Load(); got != 0 {
		t.Fatalf("unrelated events delivered %d notifications, want 0", got)
	}

	// Pushing a new durable notification must immediately advance NoticesRevision
	// and trigger delivery once.
	done := make(chan struct{}, 1)
	notifier.SetNotify(func(id, title, body, session string) {
		delivered.Add(1)
		select {
		case done <- struct{}{}:
		default:
		}
	})
	transport.pushNode(protocol.Update{
		Kind: "event",
		Data: protocol.EventEnvelope{
			Node:   snap.Node,
			Cursor: 21,
			Event: protocol.Event{
				Kind: "notification_changed",
				Data: protocol.NotificationNotice{
					ID:          protocol.NotificationID{99},
					Sequence:    99,
					Package:     "pkg",
					TimestampMs: 1_700_000_999_000,
					Content: protocol.NotificationDraft{
						Kind:    protocol.NotificationKindInfo,
						Title:   "Fresh",
						Message: "New notice",
					},
				},
			},
		},
	})
	<-done
	if got := delivered.Load(); got != 1 {
		t.Fatalf("delivered = %d, want 1", got)
	}
}

func TestRuntimeCachesProjectedNoticesAcrossActivityUpdates(t *testing.T) {
	snap := snapshotWithNoticesFixture(10)
	transport := &nodePushTransport{conversationTestTransport: conversationTestTransport{snapshot: snap}}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()

	prefs := preferences.Open(filepath.Join(t.TempDir(), "preferences.json"))
	r, err := NewWithAssembly(t.Context(), controller, prefs, shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	initial := r.App.Data.Notices
	if len(initial) != 10 {
		t.Fatalf("initial notices = %d, want 10", len(initial))
	}

	activity := snap.Sessions[0].Activity
	activity.Title = "Renamed during stream"
	transport.pushNode(protocol.Update{
		Kind: "event",
		Data: protocol.EventEnvelope{
			Node:   snap.Node,
			Cursor: 1,
			Event: protocol.Event{
				Kind: "conversation_changed",
				Data: protocol.EventConversationChangedPayload{
					Session:  snap.Sessions[0].ID,
					Activity: &activity,
				},
			},
		},
	})
	for controller.Revision() < 2 {
	}
	r.project()
	if len(r.App.Data.Notices) != len(initial) || r.App.Data.Notices[0] != initial[0] {
		t.Fatal("Runtime.project rebuilt notice viewmodels even though notices did not change")
	}

	transport.pushNode(protocol.Update{
		Kind: "event",
		Data: protocol.EventEnvelope{
			Node:   snap.Node,
			Cursor: 2,
			Event: protocol.Event{
				Kind: "notifications_read",
				Data: protocol.EventNotificationsReadPayload{
					IDs: []protocol.NotificationID{snap.Notifications[0].ID},
				},
			},
		},
	})
	for controller.Revision() < 3 {
	}
	r.project()
	if r.App.Data.Notices[0] == initial[0] {
		t.Fatal("Runtime.project failed to refresh notice viewmodels after notifications_read")
	}
}

func BenchmarkRuntimeSnapshotAndNotices(b *testing.B) {
	snap := snapshotWithNoticesFixture(25)
	transport := &nodePushTransport{conversationTestTransport: conversationTestTransport{snapshot: snap}}
	controller := client.New(transport)
	if err := controller.Start(b.Context()); err != nil {
		b.Fatal(err)
	}
	defer controller.Close()
	prefs := preferences.Open(filepath.Join(b.TempDir(), "preferences.json"))
	r, err := NewWithAssembly(b.Context(), controller, prefs, shell.Assembly{})
	if err != nil {
		b.Fatal(err)
	}
	defer r.Close()

	b.Run("ReadSnapshot_ViaSnapshotAt", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			r.snapshotRead = false
			s, _ := r.snapshotAt()
			if len(s.Sessions) != len(snap.Sessions) {
				b.Fatal("unexpected sessions")
			}
		}
	})
	b.Run("ProjectedNotices_Cached", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			list := r.projectedNotices()
			if len(list) != 25 {
				b.Fatal("unexpected notices")
			}
		}
	})
	b.Run("Notices_Uncached", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			list := Notices(controller.Notices())
			if len(list) != 25 {
				b.Fatal("unexpected notices")
			}
		}
	})
}
