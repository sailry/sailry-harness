package client

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func projectionSnapshot(cursor uint64) protocol.Snapshot {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Cursor = protocol.NodeID{1}, cursor
	return snapshot
}

func projectionSession(index byte, order uint64) protocol.Session {
	session := protocol.DefaultSession()
	session.ID, session.Worktree, session.CreationOrder = protocol.SessionID{index}, protocol.WorktreeID{index}, order
	return session
}

func projectionEvent(cursor uint64, kind string, data any) protocol.Update {
	return protocol.Update{Kind: "event", Data: protocol.EventEnvelope{Node: protocol.NodeID{1}, Cursor: cursor, Event: protocol.Event{Kind: kind, Data: data}}}
}

func mustApply(t *testing.T, projection *Projection, generation uint64, update protocol.Update, expected Apply) {
	t.Helper()
	actual, err := projection.Apply(generation, update)
	if err != nil || actual != expected {
		t.Fatalf("apply %s = %v, %v; want %v", update.Kind, actual, err, expected)
	}
}

func TestSessionExistsTracksAuthoritativeInventory(t *testing.T) {
	p := NewProjection(protocol.NodeID{1}, 1)
	c := &Client{project: p, connected: true}
	s := projectionSession(2, 1)
	check := func(exists, known bool) {
		t.Helper()
		if got, ready := c.SessionExists(s.ID); got != exists || ready != known {
			t.Fatalf("SessionExists = (%v, %v), want (%v, %v)", got, ready, exists, known)
		}
	}
	check(false, false)
	snapshot := projectionSnapshot(1)
	snapshot.Worktrees = []protocol.Worktree{{ID: s.Worktree}}
	mustApply(t, p, 1, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
	check(false, true)
	mustApply(t, p, 1, projectionEvent(2, "session_changed", s), Applied)
	check(true, true)
	if n := testing.AllocsPerRun(100, func() { c.SessionExists(s.ID) }); n != 0 {
		t.Fatalf("session inventory lookup allocated %v objects", n)
	}
	mustApply(t, p, 1, projectionEvent(3, "sessions_removed", []protocol.SessionID{s.ID}), Applied)
	check(false, true)
	if err := p.Reconnect(2); err != nil {
		t.Fatal(err)
	}
	check(false, false)
	snapshot.Sessions = []protocol.Session{s}
	mustApply(t, p, 2, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
	check(true, true)
	c.connected = false
	check(false, false)
}

func TestCredentialMetadataRevision(t *testing.T) {
	t.Parallel()
	projection := NewProjection(protocol.NodeID{1}, 1)
	controller := &Client{project: projection}
	changed := func(revision uint64) {
		t.Helper()
		if got := controller.CredentialMetadataRevision(); got != revision {
			t.Fatalf("credential metadata revision = %d, want %d", got, revision)
		}
	}
	changed(0)
	mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(0)}, Applied)
	changed(1)
	mustApply(t, projection, 1, projectionEvent(1, "power_settings_changed", protocol.EventPowerSettingsChangedPayload{Revision: 1}), Applied)
	changed(1)

	credential := protocol.CredentialRef{Node: protocol.NodeID{1}, ID: protocol.CredentialID{1}}
	update := projectionEvent(2, "credential_changed", protocol.EventCredentialChangedPayload{Credential: credential, Revision: 2})
	mustApply(t, projection, 1, update, Applied)
	changed(2)
	mustApply(t, projection, 1, update, Ignored)
	mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(1)}, Ignored)
	changed(2)

	if err := projection.Reconnect(2); err != nil {
		t.Fatal(err)
	}
	mustApply(t, projection, 1, update, Ignored)
	changed(2)
	mustApply(t, projection, 2, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(3)}, Applied)
	changed(3)
}

func TestTaskAdmissionSurvivesCompletionAndSnapshotReplacement(t *testing.T) {
	t.Parallel()
	snapshot := projectionSnapshot(0)
	session := projectionSession(1, 1)
	snapshot.Worktrees = []protocol.Worktree{{ID: session.Worktree}}
	project := NewProjection(snapshot.Node, 1)
	c := &Client{project: project}
	mustApply(t, project, 1, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)

	turn := protocol.QueuedTurn{ID: protocol.TurnID{1}, Session: session.ID, Request: protocol.RequestID{1}}
	receipt, release := c.WatchTaskAdmission(turn.Request)
	defer release()
	unrelated, stop := c.WatchTaskAdmission(protocol.RequestID{2})
	defer stop()
	mustApply(t, project, 1, projectionEvent(1, "task_started", protocol.EventTaskStartedPayload{Session: &session, Turn: turn}), Applied)
	mustApply(t, project, 1, projectionEvent(2, "conversation_changed", protocol.EventConversationChangedPayload{Session: session.ID, Activity: &session.Activity}), Applied)
	if len(project.snapshot.Turns) != 0 {
		t.Fatal("completed task remained in the live turn list")
	}
	if err := project.Reconnect(2); err != nil {
		t.Fatal(err)
	}
	snapshot.Cursor, snapshot.Sessions = 3, []protocol.Session{session}
	mustApply(t, project, 2, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
	select {
	case got := <-receipt:
		if got.Request != turn.Request || got.ID != turn.ID || got.Session != session.ID {
			t.Fatalf("unexpected task admission: %+v", got)
		}
	default:
		t.Fatal("lost the first-message admission before its owner read it")
	}
	select {
	case <-unrelated:
		t.Fatal("unrelated request received this admission")
	default:
	}
	stop()
	if len(project.admissions) != 0 {
		t.Fatal("settled and released watches should be removed")
	}
}

func TestQueuedAdmissionSurvivesPruning(t *testing.T) {
	t.Parallel()
	snapshot := projectionSnapshot(0)
	project := NewProjection(snapshot.Node, 1)
	controller := &Client{project: project}
	mustApply(t, project, 1, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
	session := projectionSession(1, 1)
	turn := protocol.QueuedTurn{ID: protocol.TurnID{1}, Session: session.ID, Request: protocol.RequestID{1}}
	receipt, release := controller.WatchTaskAdmission(turn.Request)
	defer release()
	mustApply(t, project, 1, projectionEvent(1, "turn_queued", protocol.EventTurnQueuedPayload{Turn: turn, Activity: &session.Activity}), Applied)
	mustApply(t, project, 1, projectionEvent(2, "conversation_changed", protocol.EventConversationChangedPayload{Session: session.ID, Activity: &session.Activity}), Applied)
	select {
	case got := <-receipt:
		if got.Request != turn.Request || len(project.snapshot.Turns) != 0 {
			t.Fatalf("unexpected queued receipt or remaining live turns: %+v, %+v", got, project.snapshot.Turns)
		}
	default:
		t.Fatal("lost admission for the queued turn")
	}
}

func TestProjectionOrder(t *testing.T) {
	t.Parallel()
	t.Run("conversation", testConversationProjectionOrder)
	t.Run("activity lanes", testActivityLanes)
	t.Run("plugin_change_cursors", testPluginChangeCursors)
	t.Run("finished_terminals_leave_inventory", func(t *testing.T) {
		snapshot := projectionSnapshot(0)
		for index, kind := range []string{"running", "stopped", "exited", "failed", "closed"} {
			terminal := protocol.DefaultTerminalInfo()
			terminal.ID = protocol.TerminalID{byte(index + 1)}
			terminal.Status.Kind = kind
			snapshot.Terminals = append(snapshot.Terminals, terminal)
		}
		projection := NewProjection(snapshot.Node, 1)
		mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
		if terminals := projection.Snapshot().Terminals; len(terminals) != 1 || terminals[0].Status.Kind != "running" {
			t.Fatalf("terminal inventory includes history: %#v", terminals)
		}
		for index, kind := range []string{"stopped", "exited", "failed", "closed"} {
			terminal := snapshot.Terminals[0]
			mustApply(t, projection, 1, projectionEvent(uint64(2*index+1), "terminal_changed", terminal), Applied)
			terminal.Status.Kind = kind
			mustApply(t, projection, 1, projectionEvent(uint64(2*index+2), "terminal_changed", terminal), Applied)
			if terminals := projection.Snapshot().Terminals; len(terminals) != 0 {
				t.Fatalf("%s terminal remained: %#v", kind, terminals)
			}
		}
	})
	t.Run("sessions_keep_authority_order", func(t *testing.T) {
		first, second, created := projectionSession(1, 1), projectionSession(2, 2), projectionSession(3, 3)
		snapshot := projectionSnapshot(0)
		snapshot.Sessions = []protocol.Session{second, first}
		for _, session := range []protocol.Session{first, second, created} {
			snapshot.Worktrees = append(snapshot.Worktrees, protocol.Worktree{ID: session.Worktree})
		}
		projection := NewProjection(snapshot.Node, 1)
		mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
		first.Activity.Title = "Renamed"
		mustApply(t, projection, 1, projectionEvent(1, "session_changed", &first), Applied)
		mustApply(t, projection, 1, projectionEvent(2, "session_changed", created), Applied)
		if got := projection.Snapshot().Sessions; !reflect.DeepEqual(got, []protocol.Session{created, second, first}) {
			t.Fatalf("session order: %v", got)
		}
		order := []protocol.SessionID{first.ID, created.ID, second.ID}
		mustApply(t, projection, 1, projectionEvent(3, "sessions_reordered", &order), Applied)
		if got := projection.Snapshot().Sessions; !reflect.DeepEqual(got, []protocol.Session{first, created, second}) {
			t.Fatal("manual order did not follow authority")
		}
		mustApply(t, projection, 1, projectionEvent(4, "sessions_removed", []protocol.SessionID{created.ID}), Applied)
		if got := projection.Snapshot().Sessions; !reflect.DeepEqual(got, []protocol.Session{first, second}) {
			t.Fatal("removed session remained in projection")
		}
		mustApply(t, projection, 1, projectionEvent(5, "sessions_reordered", []protocol.SessionID{first.ID, first.ID}), Recover)
	})
	t.Run("recent_filters_and_stable_creation_order", func(t *testing.T) {
		snapshot := projectionSnapshot(0)
		active := protocol.ProjectID{1}
		removed := protocol.ProjectID{2}
		snapshot.Projects = []protocol.Project{{ID: active}}
		first, second := projectionSession(1, 0), projectionSession(2, 0)
		older := projectionSession(3, 1)
		older.Project = &active
		newer := projectionSession(4, 3)
		hidden := projectionSession(5, 4)
		hidden.Project = &removed
		archived := projectionSession(6, 5)
		archived.Archived = true
		delegated := projectionSession(7, 6)
		delegation := &protocol.Delegation{}
		delegated.Delegation = &delegation
		snapshot.Sessions = []protocol.Session{second, first, older, newer, hidden, archived, delegated}
		if got := Recent(snapshot); !reflect.DeepEqual(got, []protocol.Session{newer, older, second, first}) {
			t.Fatalf("recent sessions: %v", got)
		}
	})
	t.Run("notifications_and_revisions", func(t *testing.T) {
		projection := NewProjection(protocol.NodeID{1}, 1)
		mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(0)}, Applied)
		first := protocol.NotificationNotice{ID: protocol.NotificationID{1}, Sequence: 1}
		second := protocol.NotificationNotice{ID: protocol.NotificationID{2}, Sequence: 2}
		mustApply(t, projection, 1, projectionEvent(1, "notification_changed", first), Applied)
		mustApply(t, projection, 1, projectionEvent(2, "notification_changed", second), Applied)
		mustApply(t, projection, 1, projectionEvent(3, "notifications_read", protocol.EventNotificationsReadPayload{IDs: []protocol.NotificationID{first.ID}}), Applied)
		mustApply(t, projection, 1, projectionEvent(4, "power_settings_changed", protocol.EventPowerSettingsChangedPayload{Revision: 8}), Applied)
		state := projection.Snapshot()
		if len(state.Notifications) != 2 || state.Notifications[0].ID != second.ID || !state.Notifications[1].Read || state.PowerSettingsRevision != 8 {
			t.Fatal("notification order/read state or settings revision was lost")
		}
		mustApply(t, projection, 1, projectionEvent(5, "notifications_dismissed", protocol.EventNotificationsDismissedPayload{IDs: []protocol.NotificationID{first.ID}}), Applied)
		if got := projection.Snapshot().Notifications; len(got) != 1 || got[0].ID != second.ID {
			t.Fatal("dismissed notice remained")
		}
	})
	t.Run("undeclared_events_keep_the_sequence", func(t *testing.T) {
		projection := NewProjection(protocol.NodeID{1}, 1)
		mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(0)}, Applied)
		// What a newer Node of this protocol version sends, as the wire
		// reader decodes it.
		var update protocol.Update
		data := `{"kind":"event","data":{"node":[1` + strings.Repeat(",0", 31) + `],"cursor":1,"event":{"kind":"future_changed","data":{"revision":3}}}}`
		if err := protocol.DecodeAs(protocol.PeerData, []byte(data), &update); err != nil {
			t.Fatalf("decode: %v", err)
		}
		mustApply(t, projection, 1, update, Applied)
		mustApply(t, projection, 1, projectionEvent(2, "power_settings_changed", protocol.EventPowerSettingsChangedPayload{Revision: 8}), Applied)
		if state := projection.Snapshot(); state.Cursor != 2 || state.PowerSettingsRevision != 8 {
			t.Fatalf("cursor %d after an undeclared event", state.Cursor)
		}
		if err := protocol.DecodeAs(protocol.PeerData, []byte(`{"kind":"future_update","data":{}}`), &update); err != nil {
			t.Fatalf("decode: %v", err)
		}
		mustApply(t, projection, 1, update, Ignored)
		// An event this build declares and does not reduce is still a defect.
		if _, err := projection.Apply(1, projectionEvent(3, "undeclared_here", nil)); err == nil {
			t.Fatal("an event without a peer's content was applied")
		}
	})
	t.Run("project_and_reserved_worktree_recovery", func(t *testing.T) {
		for _, update := range []protocol.Update{
			projectionEvent(1, "project_registered", protocol.Project{ID: protocol.ProjectID{1}}),
			projectionEvent(1, "session_changed", projectionSession(1, 1)),
		} {
			projection := NewProjection(protocol.NodeID{1}, 1)
			mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(0)}, Applied)
			mustApply(t, projection, 1, update, Recover)
			if projection.Snapshot().Cursor != 0 {
				t.Fatal("recovery advanced a partial projection")
			}
		}
	})
}

func TestProjectionDedup(t *testing.T) {
	t.Parallel()
	projection := NewProjection(protocol.NodeID{1}, 1)
	mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(0)}, Applied)
	change := projectionEvent(1, "defaults_changed", protocol.Defaults{Revision: 7})
	mustApply(t, projection, 1, change, Applied)
	mustApply(t, projection, 1, change, Ignored)
	mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(0)}, Ignored)
	if projection.Snapshot().Defaults.Revision != 7 {
		t.Fatal("duplicate or stale snapshot replaced newer state")
	}
	for _, test := range []struct {
		name   string
		update protocol.Update
		code   protocol.ErrorCode
	}{
		{"wrong_node", protocol.Update{Kind: "snapshot", Data: protocol.Snapshot{Node: protocol.NodeID{2}}}, protocol.ErrorCodeWrongTarget},
		{"wrong_resource", protocol.Update{Kind: "status"}, protocol.ErrorCodeInvalidRequest},
		{"wrong_payload", protocol.Update{Kind: "event", Data: "invalid"}, protocol.ErrorCodeInvalidRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := projection.Apply(1, test.update); faultCode(err) != test.code {
				t.Fatalf("error %v; want %s", err, test.code)
			}
			if projection.Snapshot().Cursor != 1 {
				t.Fatal("invalid update mutated the projection")
			}
		})
	}
	mustApply(t, projection, 1, projectionEvent(3, "defaults_changed", protocol.Defaults{Revision: 9}), Recover)
	mustApply(t, projection, 1, projectionEvent(2, "defaults_changed", protocol.Defaults{Revision: 8}), Recover)
	if err := projection.Reconnect(2); err != nil {
		t.Fatal(err)
	}
	mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(99)}, Ignored)
	if err := projection.Reconnect(2); faultCode(err) != protocol.ErrorCodeInvalidRequest {
		t.Fatalf("repeated generation: %v", err)
	}
	mustApply(t, projection, 2, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(0)}, Applied)
	if projection.Snapshot().Cursor != 0 {
		t.Fatal("reconnect rejected restored authority cursor")
	}
	mustApply(t, projection, 2, protocol.Update{Kind: "reset_required"}, Recover)
	mustApply(t, projection, 2, protocol.Update{Kind: "snapshot", Data: projectionSnapshot(5)}, Applied)
	state := projection.Snapshot()
	state.Defaults.Revision = 123
	if projection.Snapshot().Defaults.Revision == 123 {
		t.Fatal("snapshot reader mutated the shared projection")
	}
}
