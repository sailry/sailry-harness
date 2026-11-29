package client

import (
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func realisticBenchmarkSnapshot() protocol.Snapshot {
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	project := protocol.ProjectID{1}
	worktree := protocol.WorktreeID{1}
	snap.Projects = []protocol.Project{{ID: project, Name: "Workspace", Path: "/workspace"}}
	snap.Worktrees = []protocol.Worktree{{ID: worktree, Project: &project, Path: "/workspace", Main: true}}
	for i := range 8 {
		provider := protocol.DefaultConversationProvider()
		provider.ID = protocol.ProviderID{byte(i + 1)}
		provider.Name = "Provider"
		provider.Enabled = true
		for m := range 12 {
			provider.Models = append(provider.Models, protocol.ConversationModel{
				ID:            "model-" + string(rune('a'+m)),
				Context:       200_000,
				DefaultEffort: protocol.Effort{Kind: "default"},
			})
		}
		snap.Providers = append(snap.Providers, provider)
	}
	version := "1.0.0"
	for i := range 20 {
		snap.Plugins = append(snap.Plugins, protocol.PluginSummary{
			Name:    "plugin-" + string(rune('a'+i)),
			Version: &version,
			Enabled: true,
		})
	}
	for i := range 40 {
		sess := projectionSession(byte(i+1), uint64(i+1))
		sess.Project = &project
		sess.Worktree = worktree
		sess.Activity.Title = "Session title"
		snap.Sessions = append(snap.Sessions, sess)
	}
	for i := range 20 {
		snap.Notifications = append(snap.Notifications, protocol.NotificationNotice{
			ID:          protocol.NotificationID{byte(i + 1)},
			Sequence:    uint64(i + 1),
			Package:     "pkg",
			TimestampMs: 1_700_000_000_000 + int64(i*1000),
			Content: protocol.NotificationDraft{
				Kind:    protocol.NotificationKindInfo,
				Title:   "Notice",
				Message: "Details",
			},
		})
	}
	return snap
}

func TestProjectionCopyOnWriteIsolation(t *testing.T) {
	t.Parallel()
	initial := realisticBenchmarkSnapshot()
	projection := NewProjection(initial.Node, 1)
	controller := &Client{project: projection}
	mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: initial}, Applied)

	before, rev0 := controller.ReadSnapshot()
	beforeClone := protocol.Clone(before)

	// Apply a sequence of mutating events covering every major slice field.
	sess0 := initial.Sessions[0]
	updatedActivity := sess0.Activity
	updatedActivity.Title = "Updated title"
	updatedActivity.Queued = 2
	mustApply(t, projection, 1, projectionEvent(1, "conversation_changed", protocol.EventConversationChangedPayload{
		Session:  sess0.ID,
		Activity: &updatedActivity,
	}), Applied)

	turn := protocol.QueuedTurn{ID: protocol.TurnID{99}, Session: sess0.ID, Request: protocol.RequestID{99}}
	mustApply(t, projection, 1, projectionEvent(2, "turn_queued", protocol.EventTurnQueuedPayload{
		Turn:     turn,
		Activity: &updatedActivity,
	}), Applied)

	notice := protocol.NotificationNotice{
		ID:       protocol.NotificationID{200},
		Sequence: 200,
		Content:  protocol.NotificationDraft{Kind: protocol.NotificationKindSuccess, Title: "Done"},
	}
	mustApply(t, projection, 1, projectionEvent(3, "notification_changed", notice), Applied)
	mustApply(t, projection, 1, projectionEvent(4, "notifications_read", protocol.EventNotificationsReadPayload{
		IDs: []protocol.NotificationID{initial.Notifications[0].ID},
	}), Applied)
	mustApply(t, projection, 1, projectionEvent(5, "notifications_dismissed", protocol.EventNotificationsDismissedPayload{
		IDs: []protocol.NotificationID{initial.Notifications[1].ID},
	}), Applied)
	mustApply(t, projection, 1, projectionEvent(6, "sessions_removed", []protocol.SessionID{initial.Sessions[1].ID}), Applied)

	// The previously captured read-only snapshot must be byte-for-byte unchanged.
	if !reflect.DeepEqual(before, beforeClone) {
		t.Fatal("COW projection mutated a previously published ReadSnapshot")
	}
	after, rev1 := controller.ReadSnapshot()
	if rev1 != rev0 {
		t.Fatalf("direct projection.Apply changed Client revision unexpectedly: %d vs %d", rev1, rev0)
	}
	if after.Sessions[0].Activity.Title != "Updated title" {
		t.Fatalf("latest snapshot missed conversation_changed update: %q", after.Sessions[0].Activity.Title)
	}
	if len(after.Sessions) != len(before.Sessions)-1 {
		t.Fatalf("latest snapshot session count = %d, want %d", len(after.Sessions), len(before.Sessions)-1)
	}
	if !after.Notifications[len(after.Notifications)-1].Read && !after.Notifications[1].Read {
		// Verify initial.Notifications[0] is marked read in after while untouched in before.
		foundRead := false
		for _, n := range after.Notifications {
			if n.ID == initial.Notifications[0].ID && n.Read {
				foundRead = true
			}
		}
		if !foundRead {
			t.Fatal("notifications_read did not mark target notice read")
		}
	}
	if before.Notifications[0].Read {
		t.Fatal("notifications_read mutated previously captured ReadSnapshot")
	}
}

func TestActivityFeedRevisionAndZeroAllocUnchanged(t *testing.T) {
	snap := realisticBenchmarkSnapshot()
	var feed activityFeed
	feed.observe(snap)
	revAfterPrime := feed.revision
	if revAfterPrime == 0 {
		t.Fatal("initial notifications should advance feed revision")
	}
	noticesBefore := feed.notices

	// Repeated observations with unchanged notifications and no attention
	// transitions must not advance revision, mutate notices, or allocate.
	allocs := testing.AllocsPerRun(50, func() {
		feed.observe(snap)
	})
	if feed.revision != revAfterPrime {
		t.Fatalf("unchanged observation advanced revision from %d to %d", revAfterPrime, feed.revision)
	}
	if allocs > 0 {
		t.Fatalf("unchanged activityFeed.observe allocated %.1f objects/run, want 0", allocs)
	}

	// Mutating notifications must advance revision without mutating the prior slice.
	next := snap
	next.Notifications = slicesCloneNotifications(snap.Notifications)
	next.Notifications[0].Read = true
	feed.observe(next)
	if feed.revision != revAfterPrime+1 {
		t.Fatalf("notification read did not advance revision: got %d, want %d", feed.revision, revAfterPrime+1)
	}
	if noticesBefore[len(noticesBefore)-1].Read {
		t.Fatal("activityFeed.observe mutated a previously published notices slice")
	}
}

func slicesCloneNotifications(in []protocol.NotificationNotice) []protocol.NotificationNotice {
	out := make([]protocol.NotificationNotice, len(in))
	copy(out, in)
	return out
}

func BenchmarkClientReadSnapshot(b *testing.B) {
	snap := realisticBenchmarkSnapshot()
	projection := NewProjection(snap.Node, 1)
	controller := &Client{project: projection}
	if applied, err := projection.Apply(1, protocol.Update{Kind: "snapshot", Data: snap}); err != nil || applied != Applied {
		b.Fatalf("apply snapshot: %v, %v", applied, err)
	}
	b.Run("ReadSnapshot", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s, _ := controller.ReadSnapshot()
			if len(s.Sessions) != len(snap.Sessions) {
				b.Fatal("unexpected session count")
			}
		}
	})
	b.Run("Snapshot_DeepCopy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := controller.Snapshot()
			if len(s.Sessions) != len(snap.Sessions) {
				b.Fatal("unexpected session count")
			}
		}
	})
}

func BenchmarkActivityFeedObserveUnchanged(b *testing.B) {
	snap := realisticBenchmarkSnapshot()
	var feed activityFeed
	feed.observe(snap)
	b.ReportAllocs()
	for b.Loop() {
		feed.observe(snap)
	}
}
