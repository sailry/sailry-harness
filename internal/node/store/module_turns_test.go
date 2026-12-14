package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestReuseSilentModuleDiscussionRespectsOwnerAssociationAndRoster(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		role, err := putRole(ctx, db, protocol.RoleProfile{ID: protocol.NewRoleID(), Key: "editor", Name: "Editor"}, 0)
		if err != nil {
			return err
		}
		team, err := putTeam(ctx, db, protocol.TeamProfile{ID: protocol.NewTeamID(), Key: "editors", Name: "Editors", Members: []protocol.RoleID{role.ID}}, 0)
		if err != nil {
			return err
		}
		member, err := CreateUser(ctx, db, "Another user")
		if err != nil {
			return err
		}
		assoc := protocol.ConversationAssociation{Namespace: "example", Kind: "review", ID: "document"}
		roleDraft := protocol.DefaultConversationStart()
		roleDraft.Silent, roleDraft.Config, roleDraft.Association = true, &base.Config, &assoc
		roleDraft.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
		teamDraft := roleDraft
		teamDraft.Role, teamDraft.Team = nil, &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}
		start := func(draft protocol.ConversationStart) protocol.SessionID {
			t.Helper()
			id, _, err := StartModuleSession(ctx, db, node, profile, "example", draft, "", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		check := func(draft protocol.ConversationStart, want protocol.SessionID) {
			t.Helper()
			id, err := ActiveModuleDiscussion(ctx, db, draft, []protocol.ConversationAssociation{*draft.Association})
			if err != nil || id != want {
				t.Fatalf("reusable discussion = %s, %v; want %s", id, err, want)
			}
		}
		roleSession := start(roleDraft)
		teamSession := start(teamDraft)
		visible := roleDraft
		visible.Silent = false
		start(visible)
		check(roleDraft, roleSession)
		check(teamDraft, teamSession)
		other := assoc
		other.Kind = "approval"
		if _, err := ActiveModuleDiscussion(ctx, db, roleDraft, []protocol.ConversationAssociation{other}); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("role discussion alias accepted: %v", err)
		}
		otherDraft := roleDraft
		otherDraft.Association = &other
		check(otherDraft, protocol.SessionID{})
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET owner=?1 WHERE id=?2", member.ID.String(), teamSession.String()); err != nil {
			return err
		}
		check(teamDraft, protocol.SessionID{})
		role, err = putRole(ctx, db, role, role.Revision)
		if err != nil {
			return err
		}
		if _, err := ActiveModuleDiscussion(ctx, db, roleDraft, []protocol.ConversationAssociation{assoc}); !providerFixtureFault(err, protocol.ErrorCodeRevisionConflict) {
			return fmt.Errorf("stale role selection accepted: %v", err)
		}
		roleDraft.Role.Revision = role.Revision
		check(roleDraft, protocol.SessionID{})
		current := start(roleDraft)
		check(roleDraft, current)
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET state='archived' WHERE id=?1", current.String()); err != nil {
			return err
		}
		check(roleDraft, protocol.SessionID{})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProjectWorkModuleBudgetIsScopedToHostIdentity(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, _, _, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		now := time.Now()
		taskCtx := WithProjectWorkModule(ctx, "work")
		for range DefaultModuleDailyTurnLimit + 1 {
			if err := checkAndConsumeModuleTurnBudget(taskCtx, db, local.ID, "work", now); err != nil {
				return err
			}
		}
		if err := SaveModuleTurnLimit(ctx, db, 0); err != nil {
			return err
		}
		if err := checkAndConsumeModuleTurnBudget(taskCtx, db, local.ID, "other", now); !providerFixtureFault(err, protocol.ErrorCodeLimitExceeded) {
			return fmt.Errorf("unrelated module escaped its limit: %v", err)
		}
		if err := checkAndConsumeModuleTurnBudget(ctx, db, local.ID, "work", now); !providerFixtureFault(err, protocol.ErrorCodeLimitExceeded) {
			return fmt.Errorf("module name alone bypassed its limit: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestModuleSessionAndTurnIdempotencyBudgetAndOrigin(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	cfg := base.Config
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

	var sessionID protocol.SessionID
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// Empty module identity fails closed.
		if _, _, err := StartModuleSession(ctx, db, node, profile, "", protocol.ConversationStart{Config: &cfg}, "", now); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("empty module StartModuleSession succeeded: %v", err)
		}

		// Empty message creates session without admitting a turn.
		start := protocol.DefaultConversationStart()
		start.Config = &cfg
		start.Title = "Daily assistant"
		start.Association = &protocol.ConversationAssociation{Namespace: "code", Kind: "assistant", ID: "lead-1"}
		var events []protocol.Event
		var err error
		sessionID, events, err = StartModuleSession(ctx, db, node, profile, "mod/assistant", start, "sess-key-1", now)
		if err != nil {
			return err
		}
		if len(events) != 1 || events[0].Kind != "session_changed" {
			return fmt.Errorf("unexpected empty-start events: %+v", events)
		}
		var turnCount int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM turns WHERE session=?1", sessionID.String()).Scan(&turnCount); err != nil {
			return err
		}
		if turnCount != 0 {
			return fmt.Errorf("empty-message StartModuleSession admitted %d turns", turnCount)
		}

		// Repeating StartModuleSession with same idempotency key within 7 days returns same session ID.
		againID, againEvents, err := StartModuleSession(ctx, db, node, profile, "mod/assistant", start, "sess-key-1", now.Add(6*24*time.Hour))
		if err != nil {
			return err
		}
		if againID != sessionID || len(againEvents) != 0 {
			return fmt.Errorf("idempotent session start mismatch: got %s (events=%d), want %s", againID, len(againEvents), sessionID)
		}

		// After 7 days, idempotency key expires and creates a fresh session.
		laterID, _, err := StartModuleSession(ctx, db, node, profile, "mod/assistant", start, "sess-key-1", now.Add(8*24*time.Hour))
		if err != nil {
			return err
		}
		if laterID == sessionID {
			return fmt.Errorf("expired session idempotency key reused old session %s", sessionID)
		}

		// Default daily limit is 48.
		limit, err := ReadModuleTurnLimit(ctx, db)
		if err != nil || limit != DefaultModuleDailyTurnLimit {
			return fmt.Errorf("default limit = %d, %v", limit, err)
		}
		if err := SaveModuleTurnLimit(ctx, db, 2); err != nil {
			return err
		}
		if got, err := ReadModuleTurnLimit(ctx, db); err != nil || got != 2 {
			return fmt.Errorf("saved limit = %d, %v", got, err)
		}

		// QueueModuleTurn overwrites spoofed origin.Module, stores TurnOrigin and input, and enforces AutoStart.
		msg := protocol.DefaultConversationInput()
		msg.Text = "Generate morning brief"
		t1, t1Events, err := QueueModuleTurn(ctx, db, node, "mod/assistant", sessionID, msg, protocol.TurnOrigin{
			Module:  "spoofed/other",
			Label:   "Daily brief",
			Locales: map[string]string{"zh-CN": "每日简报"},
		}, "wake-1", false, now)
		if err != nil {
			return err
		}
		if len(t1Events) != 1 || t1Events[0].Kind != "turn_queued" {
			return fmt.Errorf("unexpected turn events: %+v", t1Events)
		}
		run1, err := ReadAgentRun(ctx, db, t1)
		if err != nil {
			return err
		}
		if run1.TurnOrigin == nil || run1.TurnOrigin.Module != "mod/assistant" || run1.TurnOrigin.Label != "Daily brief" || run1.TurnOrigin.Locales["zh-CN"] != "每日简报" {
			return fmt.Errorf("unexpected run TurnOrigin: %+v", run1.TurnOrigin)
		}
		var ready bool
		if err := db.QueryRowContext(ctx, "SELECT ready FROM agent_runs WHERE turn=?1", t1.String()).Scan(&ready); err != nil {
			return err
		}
		if ready {
			return fmt.Errorf("AutoStart=false produced ready=true")
		}
		queuedInput, err := queuedInvocationInput(ctx, db, t1)
		if err != nil || queuedInput.Message.Text != msg.Text {
			return fmt.Errorf("queuedInvocationInput = %+v, %v", queuedInput, err)
		}

		// Second distinct turn consumes remaining daily budget (2/2).
		t2, _, err := QueueModuleTurn(ctx, db, node, "mod/assistant", sessionID, msg, protocol.TurnOrigin{Label: "Check"}, "wake-2", true, now)
		if err != nil {
			return err
		}
		if t2 == t1 {
			return fmt.Errorf("distinct idempotency key returned same turn")
		}

		// Third distinct turn exceeds limit (2/2) -> ErrorCodeLimitExceeded without queueing.
		if _, _, err := QueueModuleTurn(ctx, db, node, "mod/assistant", sessionID, msg, protocol.TurnOrigin{Label: "Over"}, "wake-3", true, now); !providerFixtureFault(err, protocol.ErrorCodeLimitExceeded) {
			return fmt.Errorf("over-budget turn did not return limit_exceeded: %v", err)
		}

		// Idempotent retry of wake-1 STILL succeeds even when daily limit is exhausted!
		dup1, dupEvents, err := QueueModuleTurn(ctx, db, node, "mod/assistant", sessionID, msg, protocol.TurnOrigin{Label: "Retry"}, "wake-1", true, now.Add(time.Hour))
		if err != nil || dup1 != t1 || len(dupEvents) != 0 {
			return fmt.Errorf("idempotent retry when budget full failed: got %s (events=%d), err=%v", dup1, len(dupEvents), err)
		}

		// Different module has its own independent daily budget.
		if _, _, err := QueueModuleTurn(ctx, db, node, "mod/other", sessionID, msg, protocol.TurnOrigin{Label: "Other"}, "wake-other", true, now); err != nil {
			return fmt.Errorf("other module blocked by first module budget: %v", err)
		}

		// Next UTC day resets budget.
		nextDay := now.Add(24 * time.Hour)
		if _, _, err := QueueModuleTurn(ctx, db, node, "mod/assistant", sessionID, msg, protocol.TurnOrigin{Label: "Next day"}, "wake-next-day", true, nextDay); err != nil {
			return fmt.Errorf("next UTC day turn rejected: %v", err)
		}

		// AutoStart QueueModuleTurn must unpause a queue paused by an interrupted turn
		// so ClaimNext picks up the continuation turn immediately.
		if err := pauseQueue(ctx, db, sessionID, protocol.ConversationQueuePauseInterrupted); err != nil {
			return err
		}
		actPaused, err := readActivity(ctx, db, sessionID)
		if err != nil {
			return err
		}
		if !actPaused.QueuePaused {
			return fmt.Errorf("expected readActivity.QueuePaused=true while queue is paused, got %+v", actPaused)
		}
		batchPaused, err := readActivitiesBatch(ctx, db, []string{sessionID.String()}, `["`+sessionID.String()+`"]`)
		if err != nil {
			return err
		}
		if !batchPaused[sessionID.String()].QueuePaused {
			return fmt.Errorf("expected readActivitiesBatch.QueuePaused=true while queue is paused, got %+v", batchPaused[sessionID.String()])
		}
		// Queue a stale unstarted module turn, then verify a newer AutoStart turn
		// from the same module supersedes it and clears the queue pause.
		staleTurn, _, err := QueueModuleTurn(ctx, db, node, "mod/resume", sessionID, msg, protocol.TurnOrigin{Label: "Stale"}, "wake-stale", false, now)
		if err != nil {
			return fmt.Errorf("QueueModuleTurn stale: %w", err)
		}
		resumeTurn, _, err := QueueModuleTurn(ctx, db, node, "mod/resume", sessionID, msg, protocol.TurnOrigin{Label: "Continue"}, "wake-resume", true, now)
		if err != nil {
			return fmt.Errorf("QueueModuleTurn on paused queue: %w", err)
		}
		staleRun, err := ReadAgentRun(ctx, db, staleTurn)
		if err != nil {
			return err
		}
		if staleRun.Status != protocol.ConversationStatusCancelled {
			return fmt.Errorf("expected stale queued module turn to be cancelled, got %s", staleRun.Status)
		}
		qAfter, err := ReadQueue(ctx, db, sessionID)
		if err != nil {
			return err
		}
		if qAfter.Paused {
			return fmt.Errorf("expected AutoStart QueueModuleTurn to clear queue pause, got %+v", qAfter)
		}
		if !slices.ContainsFunc(qAfter.Items, func(it protocol.ConversationPending) bool { return it.Turn == resumeTurn }) {
			return fmt.Errorf("expected resumeTurn %s in queue, got %+v", resumeTurn, qAfter.Items)
		}
		actAfter, err := readActivity(ctx, db, sessionID)
		if err != nil {
			return err
		}
		if actAfter.QueuePaused {
			return fmt.Errorf("expected readActivity.QueuePaused=false after AutoStart QueueModuleTurn, got %+v", actAfter)
		}

		// Archived session rejects QueueModuleTurn with ErrorCodeExpired (not Conflict).
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET state='archived' WHERE id=?1", sessionID.String()); err != nil {
			return err
		}
		if _, _, err := QueueModuleTurn(ctx, db, node, "mod/assistant", sessionID, msg, protocol.TurnOrigin{Label: "Archived"}, "wake-arch", true, nextDay); !providerFixtureFault(err, protocol.ErrorCodeExpired) {
			return fmt.Errorf("archived session error = %v, want expired", err)
		}

		// Missing/deleted session rejects QueueModuleTurn with ErrorCodeNotFound.
		missingID := protocol.NewSessionID()
		if _, _, err := QueueModuleTurn(ctx, db, node, "mod/assistant", missingID, msg, protocol.TurnOrigin{Label: "Missing"}, "wake-missing", true, nextDay); !providerFixtureFault(err, protocol.ErrorCodeNotFound) {
			return fmt.Errorf("missing session error = %v, want not_found", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestModuleWaitingNoticePublishedForOriginTurn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	cfg := base.Config
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		start := protocol.DefaultConversationStart()
		start.Config = &cfg
		start.Title = "Origin wait session"
		sessionID, _, err := StartModuleSession(ctx, db, node, profile, "mod/assistant", start, "", now)
		if err != nil {
			return err
		}
		msg := protocol.DefaultConversationInput()
		msg.Text = "Run tool needing approval"
		turnID, _, err := QueueModuleTurn(ctx, db, node, "mod/assistant", sessionID, msg, protocol.TurnOrigin{Label: "Daily brief"}, "wait-key", true, now)
		if err != nil {
			return err
		}
		run, err := ReadAgentRun(ctx, db, turnID)
		if err != nil {
			return err
		}
		run.Status = protocol.ConversationStatusRunning
		ms := now.UnixMilli()
		run.StartedMs = &ms
		if err := putAgentRun(ctx, db, run); err != nil {
			return err
		}
		wait := protocol.ActivityWaitingApproval
		events, err := waitingNotice(ctx, db, sessionID, protocol.ActivitySummary{
			Title:   "Origin wait session",
			Run:     &run,
			Waiting: &wait,
		})
		if err != nil {
			return err
		}
		if len(events) != 1 || events[0].Kind != "notification_changed" {
			return fmt.Errorf("expected durable waiting notice for TurnOrigin run, got: %+v", events)
		}
		notice := events[0].Data.(protocol.NotificationNotice)
		if notice.Content.Kind != protocol.NotificationKindWarning || notice.Content.Session == nil || *notice.Content.Session != sessionID {
			return fmt.Errorf("unexpected waiting notice: %+v", notice)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestModuleNotificationUpsertResolveAndValidation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, _, storage := schemaFixture(t)
	now := time.Date(2026, 11, 28, 11, 0, 0, 0, time.UTC)

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// Validation checks.
		for _, bad := range []protocol.NotificationDraft{
			{Title: "Bad page", Message: "m", Kind: protocol.NotificationKindInfo, Target: &protocol.NotificationTarget{Page: ""}},
			{Title: "Bad page space", Message: "m", Kind: protocol.NotificationKindInfo, Target: &protocol.NotificationTarget{Page: " page:x "}},
			{Title: "Bad payload JSON", Message: "m", Kind: protocol.NotificationKindInfo, Target: &protocol.NotificationTarget{Page: "page:x", Payload: json.RawMessage(`{invalid`)}},
			{Title: "Huge payload", Message: "m", Kind: protocol.NotificationKindInfo, Target: &protocol.NotificationTarget{Page: "page:x", Payload: json.RawMessage(`"` + strings.Repeat("a", 17*1024) + `"`)}},
			{Title: "Bad key", Message: "m", Kind: protocol.NotificationKindInfo, Key: "bad\nkey"},
		} {
			if _, _, err := PublishModuleNotification(ctx, db, "mod/assistant", bad, now); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
				return fmt.Errorf("invalid draft %q accepted: %v", bad.Title, err)
			}
		}

		// Publish keyed actionable notice.
		draft1 := protocol.NotificationDraft{
			Title:   "Brief ready",
			Message: "1 item",
			Kind:    protocol.NotificationKindInfo,
			Key:     "brief/p1",
			Target:  &protocol.NotificationTarget{Page: "page:example-assistant", Payload: json.RawMessage(`{"item":"1"}`)},
		}
		n1, ev1, err := PublishModuleNotification(ctx, db, "mod/assistant", draft1, now)
		if err != nil {
			return err
		}
		if ev1.Kind != "notification_changed" || n1.Read || n1.Content.Key != "brief/p1" || n1.Content.Target == nil || n1.Content.Target.Page != "page:example-assistant" {
			return fmt.Errorf("unexpected initial notice: %+v", n1)
		}

		// Mark read, then republish under the same key -> updates in place, refreshes sequence/timestamp/content, resets Read=false.
		n1.Read = true
		if err := putNotice(ctx, db, n1); err != nil {
			return err
		}
		draft2 := protocol.NotificationDraft{
			Title:   "Brief updated",
			Message: "3 items",
			Kind:    protocol.NotificationKindWarning,
			Key:     "brief/p1",
			Target:  &protocol.NotificationTarget{Page: "page:example-assistant", Payload: json.RawMessage(`{"item":"2"}`)},
		}
		n2, ev2, err := PublishModuleNotification(ctx, db, "mod/assistant", draft2, now.Add(5*time.Minute))
		if err != nil {
			return err
		}
		if ev2.Kind != "notification_changed" || n2.ID != n1.ID || n2.Sequence <= n1.Sequence || n2.Read || n2.Content.Title != "Brief updated" || string(n2.Content.Target.Payload) != `{"item":"2"}` {
			return fmt.Errorf("in-place update mismatch: n1=%+v n2=%+v", n1, n2)
		}

		// A different module with the same key gets its own separate notice.
		other, _, err := PublishModuleNotification(ctx, db, "mod/other", draft1, now.Add(6*time.Minute))
		if err != nil {
			return err
		}
		if other.ID == n1.ID {
			return fmt.Errorf("cross-module key collided on notice ID %s", n1.ID)
		}

		all, err := ReadNotifications(ctx, db)
		if err != nil || len(all) != 2 {
			return fmt.Errorf("expected 2 notices, got %d (%v)", len(all), err)
		}

		// Resolve removes only mod/assistant's notice and leaves mod/other intact.
		dismissEvents, err := ResolveModuleNotification(ctx, db, "mod/assistant", "brief/p1")
		if err != nil {
			return err
		}
		if len(dismissEvents) != 1 || dismissEvents[0].Kind != "notifications_dismissed" {
			return fmt.Errorf("unexpected dismiss events: %+v", dismissEvents)
		}
		payload := dismissEvents[0].Data.(protocol.EventNotificationsDismissedPayload)
		if len(payload.IDs) != 1 || payload.IDs[0] != n1.ID {
			return fmt.Errorf("unexpected dismissed IDs: %+v", payload.IDs)
		}

		// Resolving again is a clean no-op.
		noopEvents, err := ResolveModuleNotification(ctx, db, "mod/assistant", "brief/p1")
		if err != nil || len(noopEvents) != 0 {
			return fmt.Errorf("second resolve should be no-op: events=%+v err=%v", noopEvents, err)
		}

		remaining, err := ReadNotifications(ctx, db)
		if err != nil || len(remaining) != 1 || remaining[0].ID != other.ID {
			return fmt.Errorf("unexpected remaining notices: %+v (%v)", remaining, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestQueueModuleTurnWithPermissionSyncsSessionAndTurn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	cfg := base.Config
	cfg.Permission = protocol.PermissionSmart
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		start := protocol.DefaultConversationStart()
		start.Config = &cfg
		start.Title = "Task execution session"
		sessionID, _, err := StartModuleSession(ctx, db, node, profile, "mod/tasks", start, "", now)
		if err != nil {
			return err
		}
		before, err := ReadSession(ctx, db, sessionID)
		if err != nil {
			return err
		}
		if before.Config.Permission != protocol.PermissionSmart {
			return fmt.Errorf("initial permission = %q, want smart", before.Config.Permission)
		}

		// Invalid permission is rejected.
		bad := protocol.Permission("bogus")
		msg := protocol.DefaultConversationInput()
		msg.Text = "Rework with full permission"
		if _, _, err := QueueModuleTurnWithPermission(ctx, db, node, "mod/tasks", sessionID, msg, protocol.TurnOrigin{Label: "Rework"}, "perm-bad", true, &bad, now); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("invalid permission error = %v, want invalid_request", err)
		}

		// Upgrading permission to Full revises the session, emits session_changed
		// before turn_queued, and captures Full on the queued turn.
		full := protocol.PermissionFull
		turnID, events, err := QueueModuleTurnWithPermission(ctx, db, node, "mod/tasks", sessionID, msg, protocol.TurnOrigin{Label: "Rework"}, "perm-full", true, &full, now)
		if err != nil {
			return fmt.Errorf("QueueModuleTurnWithPermission: %w", err)
		}
		if len(events) != 2 || events[0].Kind != "session_changed" || events[1].Kind != "turn_queued" {
			return fmt.Errorf("unexpected events: %+v", events)
		}
		after, err := ReadSession(ctx, db, sessionID)
		if err != nil {
			return err
		}
		if after.Config.Permission != protocol.PermissionFull {
			return fmt.Errorf("updated session permission = %q, want full", after.Config.Permission)
		}
		if after.Revision <= before.Revision {
			return fmt.Errorf("expected session revision to advance: before=%d after=%d", before.Revision, after.Revision)
		}
		captured, err := readTurnSettings(ctx, db, turnID)
		if err != nil {
			return err
		}
		if captured.turn.Config.Permission != protocol.PermissionFull {
			return fmt.Errorf("captured turn permission = %q, want full", captured.turn.Config.Permission)
		}

		// Directory discussion sessions keep their discussion permission unchanged.
		discCtx := WithDirectoryDiscussions(ctx, DirectoryDiscussions{
			{"native-product", "bot_desk"}: {
				DirectoryDiscussion: DirectoryDiscussion{
					Namespace: "native-product",
					Kind:      "bot_desk",
					Directory: DirectoryRole,
				},
				Module: "mod/tasks",
			},
		})
		_, discRole, err := putGroupRecipient(discCtx, db, "bot", base.Config)
		if err != nil {
			return err
		}
		discStart := protocol.DefaultConversationStart()
		discCfg := base.Config
		discCfg.Permission = protocol.PermissionAsk
		discStart.Config = &discCfg
		discStart.Title = "Bot desk"
		discStart.Association = &protocol.ConversationAssociation{
			Namespace: "native-product",
			Kind:      "bot_desk",
			ID:        discRole.ID.String(),
		}
		discSessionID, _, err := StartModuleSession(discCtx, db, node, profile, "mod/tasks", discStart, "", now)
		if err != nil {
			return err
		}
		discBefore, err := ReadSession(discCtx, db, discSessionID)
		if err != nil {
			return err
		}
		_, discEvents, err := QueueModuleTurnWithPermission(discCtx, db, node, "mod/tasks", discSessionID, msg, protocol.TurnOrigin{Label: "Bot"}, "perm-disc", true, &full, now)
		if err != nil {
			return fmt.Errorf("discussion QueueModuleTurnWithPermission: %w", err)
		}
		if len(discEvents) != 1 || discEvents[0].Kind != "turn_queued" {
			return fmt.Errorf("expected no session_changed for discussion session, got %+v", discEvents)
		}
		discAfter, err := ReadSession(discCtx, db, discSessionID)
		if err != nil {
			return err
		}
		if discAfter.Config.Permission != discBefore.Config.Permission {
			return fmt.Errorf("discussion permission mutated from %q to %q", discBefore.Config.Permission, discAfter.Config.Permission)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
