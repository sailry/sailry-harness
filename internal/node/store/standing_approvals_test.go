package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStandingApprovalsCRUDAndValidation(t *testing.T) {
	t.Parallel()
	storage, node, _, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()

	var owner, other protocol.User
	var projA, projB protocol.Project
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		if owner, err = LocalUser(ctx, db); err != nil {
			return err
		}
		if other, err = CreateUser(ctx, db, "Remote peer"); err != nil {
			return err
		}
		if projA, err = projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate); err != nil {
			return err
		}
		projB, err = projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	ownerCtx := WithUser(ctx, owner)
	otherCtx := WithUser(ctx, other)

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		snap0, err := Snapshot(ownerCtx, db, node)
		if err != nil {
			return err
		}
		if snap0.StandingApprovalsRevision != 0 {
			return fmt.Errorf("initial StandingApprovalsRevision = %d, want 0", snap0.StandingApprovalsRevision)
		}

		// Non-local user cannot create standing approvals.
		if _, _, err := CreateStandingApproval(otherCtx, db, protocol.StandingApprovalDraft{
			Module:    "assistant",
			Operation: protocol.ToolOperationStartProjectTask,
		}, now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("non-local create = %v, want permission_denied", err)
		}

		// Invalid inputs rejected.
		past := now.Add(-time.Minute).UnixMilli()
		if _, _, err := CreateStandingApproval(ownerCtx, db, protocol.StandingApprovalDraft{
			Module:      "assistant",
			Operation:   protocol.ToolOperationStartProjectTask,
			ExpiresAtMs: &past,
		}, now); !projectTaskFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("past expiry create = %v, want invalid_request", err)
		}
		zero := uint64(0)
		if _, _, err := CreateStandingApproval(ownerCtx, db, protocol.StandingApprovalDraft{
			Module:    "assistant",
			Operation: protocol.ToolOperationStartProjectTask,
			MaxUses:   &zero,
		}, now); !projectTaskFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("zero max_uses create = %v, want invalid_request", err)
		}

		// Create a project-scoped grant for projA and an all-project grant.
		maxTen := uint64(10)
		exp := now.Add(24 * time.Hour).UnixMilli()
		grantA, evA, err := CreateStandingApproval(ownerCtx, db, protocol.StandingApprovalDraft{
			Module:      "assistant",
			Operation:   protocol.ToolOperationStartProjectTask,
			Scope:       protocol.StandingApprovalScope{Project: &projA.ID},
			MaxUses:     &maxTen,
			ExpiresAtMs: &exp,
			Note:        "allow A",
		}, now)
		if err != nil {
			return err
		}
		if grantA.Revision != 1 || grantA.Uses != 0 || grantA.Scope.Project == nil || *grantA.Scope.Project != projA.ID || len(evA) != 1 || evA[0].Kind != "standing_approvals_changed" {
			return fmt.Errorf("unexpected grantA = %+v, events=%+v", grantA, evA)
		}

		grantGlobal, _, err := CreateStandingApproval(ownerCtx, db, protocol.StandingApprovalDraft{
			Module:    "assistant",
			Operation: protocol.ToolOperationCreateProjectTodo,
			Note:      "global todo",
		}, now.Add(time.Second))
		if err != nil {
			return err
		}

		// List for projA includes grantA + grantGlobal; list for projB includes only grantGlobal.
		listA, err := ListStandingApprovals(ownerCtx, db, protocol.CommandListStandingApprovalsPayload{Project: &projA.ID}, now)
		if err != nil || len(listA) != 2 {
			return fmt.Errorf("listA = %+v, err=%v", listA, err)
		}
		listB, err := ListStandingApprovals(ownerCtx, db, protocol.CommandListStandingApprovalsPayload{Project: &projB.ID}, now)
		if err != nil || len(listB) != 1 || listB[0].ID != grantGlobal.ID {
			return fmt.Errorf("listB = %+v, err=%v", listB, err)
		}

		// Non-local user sees no grants.
		otherList, err := ListStandingApprovals(otherCtx, db, protocol.CommandListStandingApprovalsPayload{IncludeHistory: true}, now)
		if err != nil || len(otherList) != 0 {
			return fmt.Errorf("otherList = %+v, err=%v", otherList, err)
		}

		// Revoke with wrong revision returns revision_conflict.
		if _, _, err := RevokeStandingApproval(ownerCtx, db, grantA.ID, 99, now); !projectTaskFaultCode(err, protocol.ErrorCodeRevisionConflict) {
			return fmt.Errorf("wrong revision revoke = %v, want revision_conflict", err)
		}
		// Non-local user cannot revoke.
		if _, _, err := RevokeStandingApproval(otherCtx, db, grantA.ID, 1, now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("non-local revoke = %v, want permission_denied", err)
		}
		// Valid revoke succeeds and advances revision.
		revoked, evRev, err := RevokeStandingApproval(ownerCtx, db, grantA.ID, 1, now.Add(2*time.Second))
		if err != nil {
			return err
		}
		if revoked.Revision != 2 || revoked.RevokedAtMs == nil || len(evRev) != 1 || evRev[0].Kind != "standing_approvals_changed" {
			return fmt.Errorf("unexpected revoked = %+v, events=%+v", revoked, evRev)
		}
		// Double revoke returns conflict.
		if _, _, err := RevokeStandingApproval(ownerCtx, db, grantA.ID, 2, now.Add(3*time.Second)); !projectTaskFaultCode(err, protocol.ErrorCodeConflict) {
			return fmt.Errorf("double revoke = %v, want conflict", err)
		}

		// Active list excludes revoked; history list includes it.
		active, err := ListStandingApprovals(ownerCtx, db, protocol.CommandListStandingApprovalsPayload{}, now.Add(3*time.Second))
		if err != nil || len(active) != 1 || active[0].ID != grantGlobal.ID {
			return fmt.Errorf("active list = %+v, err=%v", active, err)
		}
		all, err := ListStandingApprovals(ownerCtx, db, protocol.CommandListStandingApprovalsPayload{IncludeHistory: true}, now.Add(3*time.Second))
		if err != nil || len(all) != 2 {
			return fmt.Errorf("history list = %+v, err=%v", all, err)
		}

		snap1, err := Snapshot(ownerCtx, db, node)
		if err != nil {
			return err
		}
		if snap1.StandingApprovalsRevision != 3 { // grantA(rev 2) + grantGlobal(rev 1)
			return fmt.Errorf("StandingApprovalsRevision = %d, want 3", snap1.StandingApprovalsRevision)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTryConsumeStandingApprovalScopesExpiryRevocationPlanAndProjectTask(t *testing.T) {
	t.Parallel()
	storage, node, source, parent, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()

	var owner protocol.User
	var projA, projB protocol.Project
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		if owner, err = LocalUser(ctx, db); err != nil {
			return err
		}
		if projA, err = projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate); err != nil {
			return err
		}
		projB, err = projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	ownerCtx := WithUser(ctx, owner)
	op := protocol.ToolOperationStartProjectTask

	prepareCall := func(db *sql.Conn, sessionID protocol.SessionID, turnID protocol.TurnID, callID string, draft protocol.StartProjectTaskInput, binding *ApprovalBinding) (protocol.ConversationApproval, error) {
		args, err := json.Marshal(draft)
		if err != nil {
			return protocol.ConversationApproval{}, err
		}
		call := canonical.ToolRequest{ID: callID, Name: binding.Tool, Arguments: args}
		rec := canonical.NewRecord(turnID, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
		rec.Provenance.Author = "assistant"
		if _, _, err := AppendCanonical(ownerCtx, db, sessionID, rec); err != nil {
			return protocol.ConversationApproval{}, err
		}
		app, _, err := BeginApproval(ownerCtx, db, turnID, canonical.ToolIdentity{ID: &callID, Name: binding.Tool, Arguments: args}, binding, now)
		if err != nil {
			return protocol.ConversationApproval{}, err
		}
		if err := PrepareProjectTaskApproval(ownerCtx, db, app, draft); err != nil {
			return protocol.ConversationApproval{}, err
		}
		return app, nil
	}

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		maxTwo := uint64(2)
		expires := now.Add(time.Hour).UnixMilli()
		grantA, _, err := CreateStandingApproval(ownerCtx, db, protocol.StandingApprovalDraft{
			Module:      "assistant",
			Operation:   op,
			Scope:       protocol.StandingApprovalScope{Project: &projA.ID},
			MaxUses:     &maxTwo,
			ExpiresAtMs: &expires,
		}, now)
		if err != nil {
			return err
		}

		binding := &ApprovalBinding{Module: "assistant", Tool: "dispatch_task", Operation: &op, DiscussionProject: true, AllowStandingApproval: true}

		// 0. Default binding (AllowStandingApproval == false) does NOT consume a matching active grant.
		optOutBinding := &ApprovalBinding{Module: "assistant", Tool: "dispatch_task", Operation: &op, DiscussionProject: true}
		draftOptOut := protocol.StartProjectTaskInput{Project: projA.ID, Message: "Work on A without opt-in"}
		appOptOut, err := prepareCall(db, source.ID, parent, "call-opt-out", draftOptOut, optOutBinding)
		if err != nil {
			return err
		}
		gotOptOut, evOptOut, matchedOptOut, err := TryConsumeStandingApproval(ownerCtx, db, appOptOut, optOutBinding, now)
		if err != nil || matchedOptOut || len(evOptOut) != 0 || gotOptOut.State != protocol.ConversationApprovalStatePending || gotOptOut.StandingGrant != nil {
			return fmt.Errorf("tool without AllowStandingApproval unexpectedly matched grant: matched=%v state=%s grant=%v err=%v", matchedOptOut, gotOptOut.State, gotOptOut.StandingGrant, err)
		}
		grantsAfterOptOut, err := ListStandingApprovals(ownerCtx, db, protocol.CommandListStandingApprovalsPayload{Module: "assistant"}, now)
		if err != nil || len(grantsAfterOptOut) != 1 || grantsAfterOptOut[0].Uses != 0 {
			return fmt.Errorf("opt-out call mutated grant uses: %+v, err=%v", grantsAfterOptOut, err)
		}

		// 1. Wrong project (projB) does NOT match projA grant -> stays Pending.
		draftB := protocol.StartProjectTaskInput{Project: projB.ID, Message: "Work on B"}
		appB, err := prepareCall(db, source.ID, parent, "call-b", draftB, binding)
		if err != nil {
			return err
		}
		gotB, evB, matchedB, err := TryConsumeStandingApproval(ownerCtx, db, appB, binding, now)
		if err != nil || matchedB || len(evB) != 0 || gotB.State != protocol.ConversationApprovalStatePending {
			return fmt.Errorf("projB unexpectedly matched: matched=%v state=%s err=%v", matchedB, gotB.State, err)
		}

		// 2. Wrong module does NOT match.
		wrongMod := &ApprovalBinding{Module: "other-module", Tool: "dispatch_task", Operation: &op, DiscussionProject: true, AllowStandingApproval: true}
		draftWrongMod := protocol.StartProjectTaskInput{Project: projA.ID, Message: "Work on A wrong mod"}
		appWM, err := prepareCall(db, source.ID, parent, "call-wm", draftWrongMod, wrongMod)
		if err != nil {
			return err
		}
		if _, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, appWM, wrongMod, now); err != nil || matched {
			return fmt.Errorf("wrong module unexpectedly matched: matched=%v err=%v", matched, err)
		}

		// 3. Matching projA call succeeds, records StandingGrant, and StartProjectTask passes approvedProjectTask!
		draftA1 := protocol.StartProjectTaskInput{Project: projA.ID, Message: "Work on A #1"}
		appA1, err := prepareCall(db, source.ID, parent, "call-a1", draftA1, binding)
		if err != nil {
			return err
		}
		gotA1, evA1, matchedA1, err := TryConsumeStandingApproval(ownerCtx, db, appA1, binding, now)
		if err != nil || !matchedA1 {
			return fmt.Errorf("projA #1 did not match: matched=%v err=%v", matchedA1, err)
		}
		if gotA1.State != protocol.ConversationApprovalStateApproved || gotA1.Source != protocol.ConversationApprovalSourceStandingGrant || gotA1.StandingGrant == nil || *gotA1.StandingGrant != grantA.ID || gotA1.CanRemember {
			return fmt.Errorf("unexpected standing approval record: %+v", gotA1)
		}
		if len(evA1) != 1 || evA1[0].Kind != "standing_approvals_changed" {
			return fmt.Errorf("unexpected events: %+v", evA1)
		}
		// Claim and invoke StartProjectTask to verify approvedProjectTask compatibility!
		var reqText string
		if err := db.QueryRowContext(ownerCtx, `UPDATE agent_approvals SET claimed=1 WHERE id=?1 AND claimed=0 AND json_extract(body,'$.state')='approved' RETURNING request`, gotA1.ID.String()).Scan(&reqText); err != nil {
			return err
		}
		reqID, err := protocol.ParseRequestID(reqText)
		if err != nil {
			return err
		}
		progress, _, err := StartProjectTask(ownerCtx, db, node, storage.Profile, source.ID, parent, gotA1.ID, reqID, draftA1)
		if err != nil || progress.Project != projA.ID {
			return fmt.Errorf("StartProjectTask with standing grant failed: %+v, err=%v", progress, err)
		}

		// 4. Expired timestamp falls back cleanly to Pending without consuming.
		draftExp := protocol.StartProjectTaskInput{Project: projA.ID, Message: "After expiry"}
		appExp, err := prepareCall(db, source.ID, parent, "call-exp", draftExp, binding)
		if err != nil {
			return err
		}
		if got, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, appExp, binding, now.Add(time.Hour)); err != nil || matched || got.State != protocol.ConversationApprovalStatePending {
			return fmt.Errorf("expired grant matched: matched=%v state=%s err=%v", matched, got.State, err)
		}

		// 5. Consume 2nd (final) use, then 3rd call falls back cleanly to Pending (exhausted).
		draftA2 := protocol.StartProjectTaskInput{Project: projA.ID, Message: "Work on A #2"}
		appA2, err := prepareCall(db, source.ID, parent, "call-a2", draftA2, binding)
		if err != nil {
			return err
		}
		if _, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, appA2, binding, now.Add(time.Minute)); err != nil || !matched {
			return fmt.Errorf("second use failed: matched=%v err=%v", matched, err)
		}
		draftA3 := protocol.StartProjectTaskInput{Project: projA.ID, Message: "Work on A #3"}
		appA3, err := prepareCall(db, source.ID, parent, "call-a3", draftA3, binding)
		if err != nil {
			return err
		}
		if got, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, appA3, binding, now.Add(2*time.Minute)); err != nil || matched || got.State != protocol.ConversationApprovalStatePending {
			return fmt.Errorf("exhausted grant matched: matched=%v state=%s err=%v", matched, got.State, err)
		}

		// 6. Immediate revocation stops matching immediately.
		grantB, _, err := CreateStandingApproval(ownerCtx, db, protocol.StandingApprovalDraft{
			Module:    "assistant",
			Operation: op,
			Scope:     protocol.StandingApprovalScope{Project: &projB.ID},
		}, now)
		if err != nil {
			return err
		}
		if _, _, err := RevokeStandingApproval(ownerCtx, db, grantB.ID, grantB.Revision, now); err != nil {
			return err
		}
		draftB2 := protocol.StartProjectTaskInput{Project: projB.ID, Message: "Work on B revoked"}
		appB2, err := prepareCall(db, source.ID, parent, "call-b2", draftB2, binding)
		if err != nil {
			return err
		}
		if got, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, appB2, binding, now); err != nil || matched || got.State != protocol.ConversationApprovalStatePending {
			return fmt.Errorf("revoked grant matched: matched=%v state=%s err=%v", matched, got.State, err)
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 7. WorkModePlan rejects matching even with an active grant.
	planStorage, _, planSession, planTurn, planNow := agentHistoryFixture(t, protocol.WorkModePlan)
	if err := planStorage.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		lctx := WithUser(ctx, local)
		writeOp := protocol.ToolOperationWriteFile
		if _, _, err := CreateStandingApproval(lctx, db, protocol.StandingApprovalDraft{
			Module:    "files",
			Operation: writeOp,
		}, planNow); err != nil {
			return err
		}
		callID := "plan-call"
		args := json.RawMessage(`{"path":"a.txt","content":"hi"}`)
		binding := &ApprovalBinding{Module: "files", Tool: "write_file", Operation: &writeOp, AllowStandingApproval: true}
		call := canonical.ToolRequest{ID: callID, Name: binding.Tool, Arguments: args}
		rec := canonical.NewRecord(planTurn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), planNow)
		rec.Provenance.Author = "assistant"
		if _, _, err := AppendCanonical(lctx, db, planSession.ID, rec); err != nil {
			return err
		}
		app, _, err := BeginApproval(lctx, db, planTurn, canonical.ToolIdentity{ID: &callID, Name: binding.Tool, Arguments: args}, binding, planNow)
		if err != nil {
			return err
		}
		if got, _, matched, err := TryConsumeStandingApproval(lctx, db, app, binding, planNow); err != nil || matched || got.State != protocol.ConversationApprovalStatePending {
			return fmt.Errorf("WorkModePlan unexpectedly consumed standing grant: matched=%v state=%s err=%v", matched, got.State, err)
		}
		// SSH trust approval must never be bypassed by a standing grant either.
		app.Ssh = &protocol.SshTrust{Host: "example.com", Port: 22}
		if _, _, matched, err := TryConsumeStandingApproval(lctx, db, app, binding, planNow); err != nil || matched {
			return fmt.Errorf("SSH trust unexpectedly matched standing grant")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTryConsumeStandingApprovalConcurrentMaxUses(t *testing.T) {
	t.Parallel()
	storage, _, source, parent, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()

	var owner protocol.User
	var proj protocol.Project
	var grantID protocol.StandingApprovalID
	op := protocol.ToolOperationStartProjectTask
	binding := &ApprovalBinding{Module: "assistant", Tool: "dispatch_task", Operation: &op, DiscussionProject: true, AllowStandingApproval: true}

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		if owner, err = LocalUser(ctx, db); err != nil {
			return err
		}
		if proj, err = projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate); err != nil {
			return err
		}
		maxThree := uint64(3)
		g, _, err := CreateStandingApproval(WithUser(ctx, owner), db, protocol.StandingApprovalDraft{
			Module:    "assistant",
			Operation: op,
			Scope:     protocol.StandingApprovalScope{Project: &proj.ID},
			MaxUses:   &maxThree,
		}, now)
		if err != nil {
			return err
		}
		grantID = g.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ownerCtx := WithUser(ctx, owner)
	const workers = 10
	var matchedCount atomic.Int32
	var pendingCount atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			callID := fmt.Sprintf("concurrent-%d", idx)
			draft := protocol.StartProjectTaskInput{Project: proj.ID, Message: fmt.Sprintf("Task %d", idx)}
			args, err := json.Marshal(draft)
			if err != nil {
				errs <- err
				return
			}
			err = storage.Node.Write(ownerCtx, func(db *sql.Conn) error {
				call := canonical.ToolRequest{ID: callID, Name: binding.Tool, Arguments: args}
				rec := canonical.NewRecord(parent, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
				rec.Provenance.Author = "assistant"
				if _, _, err := AppendCanonical(ownerCtx, db, source.ID, rec); err != nil {
					return err
				}
				app, _, err := BeginApproval(ownerCtx, db, parent, canonical.ToolIdentity{ID: &callID, Name: binding.Tool, Arguments: args}, binding, now)
				if err != nil {
					return err
				}
				if err := PrepareProjectTaskApproval(ownerCtx, db, app, draft); err != nil {
					return err
				}
				got, _, matched, err := TryConsumeStandingApproval(ownerCtx, db, app, binding, now)
				if err != nil {
					return err
				}
				if matched {
					if got.StandingGrant == nil || *got.StandingGrant != grantID {
						return fmt.Errorf("unexpected grant ID %v", got.StandingGrant)
					}
					matchedCount.Add(1)
				} else {
					pendingCount.Add(1)
				}
				return nil
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	if matchedCount.Load() != 3 || pendingCount.Load() != workers-3 {
		t.Fatalf("concurrent matches = %d, pending = %d, want 3 and %d", matchedCount.Load(), pendingCount.Load(), workers-3)
	}
	// Verify persisted counter is exactly 3 and grant is no longer active.
	if err := storage.Node.Read(ownerCtx, func(db *sql.Conn) error {
		active, err := ListStandingApprovals(ownerCtx, db, protocol.CommandListStandingApprovalsPayload{}, now)
		if err != nil {
			return err
		}
		if len(active) != 0 {
			return fmt.Errorf("exhausted grant still listed as active: %+v", active)
		}
		all, err := ListStandingApprovals(ownerCtx, db, protocol.CommandListStandingApprovalsPayload{IncludeHistory: true}, now)
		if err != nil || len(all) != 1 || all[0].Uses != 3 || all[0].Revision != 4 {
			return fmt.Errorf("persisted grant = %+v, err=%v", all, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestUsageDimensionProjectIncludesProjectLeadSessions(t *testing.T) {
	t.Parallel()
	storage, node, baseSession, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()

	var owner, peer protocol.User
	var proj protocol.Project
	var taskTurn, leadTurn, unrelatedTurn protocol.TurnID
	var taskSession, leadSession, unrelatedSession protocol.SessionID

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		if owner, err = LocalUser(ctx, db); err != nil {
			return err
		}
		if peer, err = CreateUser(ctx, db, "Shared viewer"); err != nil {
			return err
		}
		// Shared project so we can also assert the peer does NOT see the owner's private lead session!
		proj, err = projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityShared)
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO model_catalog(provider,id,body) VALUES('openai','fixture',?1)`, []byte(`{"cost":{"input":10,"output":20}}`)); err != nil {
			return err
		}
		ownerCtx := WithUser(ctx, owner)

		// 1. Task execution session directly attached to proj (s.project = proj.ID).
		taskDraft := protocol.DefaultConversationStart()
		taskDraft.Project = &proj.ID
		taskDraft.Config = &baseSession.Config
		taskDraft.Execution = protocol.ConversationExecutionModel
		taskDraft.Message.Text = "Execute project task"
		outTask, err := queueFixtureCommand(ownerCtx, db, storage, node, "start_session", &taskDraft, now)
		if err != nil {
			return err
		}
		qtTask := outTask.Data.(protocol.QueuedTurn)
		taskSession, taskTurn = qtTask.Session, qtTask.ID

		// 2. Project lead discussion session (s.project = NULL, association kind = project_lead).
		leadDraft := protocol.DefaultConversationStart()
		leadDraft.Config = &baseSession.Config
		leadDraft.Execution = protocol.ConversationExecutionModel
		leadDraft.Association = &protocol.ConversationAssociation{
			Namespace: "example-product",
			Kind:      protocol.ProjectLeadAssociationKind,
			ID:        "project:" + proj.ID.String(),
		}
		leadDraft.Message.Text = "Project lead heartbeat"
		outLead, err := queueFixtureCommand(ownerCtx, db, storage, node, "start_session", &leadDraft, now.Add(time.Second))
		if err != nil {
			return err
		}
		qtLead := outLead.Data.(protocol.QueuedTurn)
		leadSession, leadTurn = qtLead.Session, qtLead.ID

		// 3. Unrelated projectless session (should NOT be attributed to proj).
		unrelDraft := protocol.DefaultConversationStart()
		unrelDraft.Config = &baseSession.Config
		unrelDraft.Execution = protocol.ConversationExecutionModel
		unrelDraft.Message.Text = "Personal chat"
		outUnrel, err := queueFixtureCommand(ownerCtx, db, storage, node, "start_session", &unrelDraft, now.Add(2*time.Second))
		if err != nil {
			return err
		}
		qtUnrel := outUnrel.Data.(protocol.QueuedTurn)
		unrelatedSession, unrelatedTurn = qtUnrel.Session, qtUnrel.ID

		appendUsage := func(sess protocol.SessionID, turn protocol.TurnID, input, output uint64, ts time.Time) error {
			msg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, "ok"))
			msg.Usage = &canonical.Usage{Input: &input, Output: &output}
			rec := canonical.NewRecord(turn, "message", &msg, ts)
			rec.Provenance.Author = "assistant"
			_, _, err := AppendCanonical(ownerCtx, db, sess, rec)
			return err
		}
		if err := appendUsage(taskSession, taskTurn, 1000, 500, now.Add(10*time.Second)); err != nil {
			return err
		}
		if err := appendUsage(leadSession, leadTurn, 2000, 1000, now.Add(20*time.Second)); err != nil {
			return err
		}
		if err := appendUsage(unrelatedSession, unrelatedTurn, 9999, 9999, now.Add(30*time.Second)); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	query := protocol.DefaultUsageQuery()
	query.StartMs = now.Add(-time.Hour).UnixMilli()
	query.EndMs = now.Add(time.Hour).UnixMilli()
	query.Dimension = protocol.UsageDimensionProject
	query.Projects = []protocol.ProjectID{proj.ID}

	// Local owner sees BOTH task + project_lead session usage under proj (3000 input, 1500 output, 2 responses).
	if err := storage.Node.Read(WithUser(ctx, owner), func(db *sql.Conn) error {
		out, err := ReadAgentCommand(WithUser(ctx, owner), db, node, protocol.Command{Kind: "read_usage", Data: &query})
		if err != nil {
			return err
		}
		report := out.Data.(protocol.UsageReport)
		if report.Totals.Responses != 2 || report.Totals.Tokens == nil || report.Totals.Tokens.Input != 3000 || report.Totals.Tokens.Output != 1500 {
			return fmt.Errorf("owner project usage totals = %+v (tokens=%+v), want 2 responses / 3000 in / 1500 out", report.Totals, report.Totals.Tokens)
		}
		if len(report.Groups) != 1 || report.Groups[0].Key.Kind != "project" || report.Groups[0].Key.Data.(protocol.ProjectID) != proj.ID {
			return fmt.Errorf("owner project usage groups = %+v", report.Groups)
		}
		if report.Groups[0].Name == nil || *report.Groups[0].Name != proj.Name {
			return fmt.Errorf("owner project group name = %v, want %q", report.Groups[0].Name, proj.Name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Another user with shared project access sees only the shared project's task session, NOT the owner's private lead session!
	if err := storage.Node.Read(WithUser(ctx, peer), func(db *sql.Conn) error {
		out, err := ReadAgentCommand(WithUser(ctx, peer), db, node, protocol.Command{Kind: "read_usage", Data: &query})
		if err != nil {
			return err
		}
		report := out.Data.(protocol.UsageReport)
		if report.Totals.Responses != 1 || report.Totals.Tokens == nil || report.Totals.Tokens.Input != 1000 || report.Totals.Tokens.Output != 500 {
			return fmt.Errorf("peer project usage leaked private lead session: totals=%+v tokens=%+v", report.Totals, report.Totals.Tokens)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
