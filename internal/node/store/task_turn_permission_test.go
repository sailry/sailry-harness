package store

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTaskTurnPermissionCapture(t *testing.T) {
	t.Parallel()
	matchFault := func(err error, want protocol.Fault) bool {
		var f *protocol.Fault
		return errors.As(err, &f) && f.Code == want.Code && f.Message == want.Message
	}
	ctx := t.Context()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		const module = "fixture-policy"
		cfg := base.Config
		cfg.Permission = protocol.PermissionFull
		start := protocol.DefaultConversationStart()
		start.Config = &cfg
		sid, _, err := StartModuleSession(ctx, db, node, profile, module, start, "", now)
		if err != nil {
			return err
		}
		before, err := ReadSession(ctx, db, sid)
		if err != nil {
			return err
		}
		msg := protocol.DefaultConversationInput()
		msg.Text = "Continue the task"
		origin := protocol.TurnOrigin{Module: "spoofed", Label: "Continue", TaskPermission: protocol.PermissionFull}
		queue := func(key string, p protocol.Permission, ready bool) (protocol.TurnID, []protocol.Event, error) {
			return QueueTaskModuleTurn(ctx, db, node, module, sid, msg, origin, key, ready, p, now)
		}
		id, events, err := queue("first", protocol.PermissionSmart, true)
		if err != nil || len(events) != 1 || events[0].Kind != "turn_queued" || events[0].Data.(protocol.EventTurnQueuedPayload).Turn.Config.Permission != protocol.PermissionSmart {
			return fmt.Errorf("admission: %+v %v", events, err)
		}
		dup, events, err := queue("first", protocol.PermissionFull, true)
		if err != nil || dup != id || len(events) != 0 {
			return fmt.Errorf("retry: %v %+v %v", dup, events, err)
		}
		inv, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv == nil || inv.Run.Turn != id || inv.Run.TurnOrigin == nil || inv.Run.TurnOrigin.Module != module || inv.Run.TurnOrigin.TaskPermission != protocol.PermissionSmart {
			return fmt.Errorf("claimed invocation: %+v %v", inv, err)
		}
		if err := CheckTaskTurnPermission(ctx, db, inv); err != nil {
			return err
		}
		bound, _, err := queue("second", protocol.PermissionAsk, false)
		if err != nil {
			return err
		}
		if _, err := addressGuidance(ctx, db, bound, id, nil); !matchFault(err, guidanceScopeMismatch) {
			return fmt.Errorf("bound guidance: %v", err)
		}
		queued, err := readQueuedMessage(ctx, db, bound)
		if err != nil {
			return err
		}
		edit := protocol.NewRequest(node, protocol.Command{Kind: "edit_queued_turn", Data: &protocol.CommandEditQueuedTurnPayload{Turn: bound, ExpectedRevision: queued.Revision, Message: msg}})
		if _, _, err := executeQueueCommand(ctx, db, node, edit, now); !matchFault(err, queueInputNotEditable) {
			return fmt.Errorf("bound edit: %v", err)
		}
		legacy, _, err := QueueModuleTurn(ctx, db, node, module, sid, msg, origin, "ordinary", false, now)
		if err != nil {
			return err
		}
		run, err := ReadAgentRun(ctx, db, legacy)
		if err != nil || run.TurnOrigin == nil || run.TurnOrigin.TaskPermission != "" {
			return fmt.Errorf("ordinary run trusted caller stamp: %+v %v", run, err)
		}
		if _, err := addressGuidance(ctx, db, legacy, id, nil); !matchFault(err, guidanceScopeMismatch) {
			return fmt.Errorf("bound recipient: %v", err)
		}
		if _, _, err := queue("ordinary", protocol.PermissionAsk, false); !providerFixtureFault(err, protocol.ErrorCodeConflict) {
			return fmt.Errorf("unbound receipt accepted: %v", err)
		}
		after, err := ReadSession(ctx, db, sid)
		if err != nil || after.Revision != before.Revision || after.Config.Permission != protocol.PermissionFull {
			return fmt.Errorf("shared session changed: %+v %v", after, err)
		}
		after.Config.Permission = protocol.PermissionAsk
		if _, _, err := reviseSession(ctx, db, after); err != nil {
			return err
		}
		if err := CheckTaskTurnPermission(ctx, db, inv); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("revoked session accepted: %v", err)
		}
		if _, _, err := queue("third", protocol.PermissionSmart, false); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("elevated admission: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGuideTaskModuleTurn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		const module = "fixture-policy"
		cfg := base.Config
		cfg.Permission = protocol.PermissionFull
		start := protocol.DefaultConversationStart()
		start.Config = &cfg
		sid, _, err := StartModuleSession(ctx, db, node, profile, module, start, "", now)
		if err != nil {
			return err
		}
		msg := protocol.DefaultConversationInput()
		msg.Text = "Initial task"
		origin := protocol.TurnOrigin{Label: "Start"}
		firstID, _, err := QueueTaskModuleTurn(ctx, db, node, module, sid, msg, origin, "start-1", true, protocol.PermissionSmart, now)
		if err != nil {
			return err
		}
		inv, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv == nil || inv.Run.Turn != firstID {
			return fmt.Errorf("claim first turn: %+v %v", inv, err)
		}
		// Exceeding running turn's permission (Full > Smart) must fail closed.
		steerMsg := protocol.DefaultConversationInput()
		steerMsg.Text = "Also check local go.work modules"
		if _, _, _, _, _, _, err := GuideTaskModuleTurn(ctx, db, node, module, sid, steerMsg, protocol.TurnOrigin{Label: "Steer"}, "steer-deny", protocol.PermissionFull, now); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("expected permission_denied when exceeding running turn permission, got %v", err)
		}
		// Within running turn's permission -> attaches as guidance onto firstID.
		guidedID, recipient, guided, _, _, events, err := GuideTaskModuleTurn(ctx, db, node, module, sid, steerMsg, protocol.TurnOrigin{Label: "Steer"}, "steer-ok", protocol.PermissionSmart, now)
		if err != nil || !guided || recipient != firstID || guidedID == (protocol.TurnID{}) || len(events) == 0 {
			return fmt.Errorf("guide running turn: id=%v recipient=%v guided=%v events=%d err=%v", guidedID, recipient, guided, len(events), err)
		}
		run, err := ReadAgentRun(ctx, db, guidedID)
		if err != nil || run.Guidance == nil || *run.Guidance != firstID {
			return fmt.Errorf("guided run = %+v, err=%v", run, err)
		}
		got, takeEvents, err := TakeGuidance(ctx, db, firstID, guidedID)
		if err != nil || len(got) != 1 || got[0].Turn.ID != guidedID || got[0].Message.Text != steerMsg.Text || len(takeEvents) == 0 {
			return fmt.Errorf("TakeGuidance(queued target): got=%+v events=%d err=%v", got, len(takeEvents), err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGuideTaskModuleTurnConsumedOnInitialAndReboundProjectTasks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, parentTurn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		const module = "fixture-policy"
		local, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		projID := protocol.NewProjectID()
		if base.Project != nil {
			projID = *base.Project
		} else {
			if _, err := db.ExecContext(ctx, "INSERT INTO projects(id,name,path,appearance,visibility,owner) VALUES(?1,'steer','/tmp/steer',X'7B7D','private',?2)", projID.String(), local.ID.String()); err != nil {
				return err
			}
			wtID := protocol.NewWorktreeID()
			if _, err := db.ExecContext(ctx, "INSERT INTO worktrees(id,project,path,main) VALUES(?1,?2,'/tmp/steer',1)", wtID.String(), projID.String()); err != nil {
				return err
			}
		}

		// 1. Initial project task session (session.ProjectTask != nil via project_tasks, target.TurnOrigin == nil).
		cfg := base.Config
		cfg.Permission = protocol.PermissionSmart
		initialStart := protocol.DefaultConversationStart()
		initialStart.Project = &projID
		initialStart.Config = &cfg
		initialStart.Message = protocol.DefaultConversationInput()
		initialStart.Message.Text = "Initial project task turn"
		initialSess, _, err := StartModuleSession(ctx, db, node, profile, module, initialStart, "", now)
		if err != nil {
			return fmt.Errorf("start initial session: %w", err)
		}
		inv1, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv1 == nil || inv1.Session.ID != initialSess {
			return fmt.Errorf("claim initial turn: inv=%+v err=%v", inv1, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO project_tasks(session,turn,source_turn) VALUES(?1,?2,?3)`, initialSess.String(), inv1.Run.Turn.String(), parentTurn.String()); err != nil {
			return err
		}
		// Clear TurnOrigin to match StartProjectTask's initial turn (TurnOrigin == nil).
		run1, err := ReadAgentRun(ctx, db, inv1.Run.Turn)
		if err != nil {
			return err
		}
		run1.TurnOrigin = nil
		if err := putAgentRun(ctx, db, run1); err != nil {
			return err
		}
		steer1 := protocol.DefaultConversationInput()
		steer1.Text = "Check external browser modules first"
		if _, _, _, _, _, _, err := GuideTaskModuleTurn(ctx, db, node, module, initialSess, steer1, protocol.TurnOrigin{Label: "Steer"}, "init-deny", protocol.PermissionFull, now); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("expected permission_denied for Full>Smart on initial task turn, got %v", err)
		}
		guided1, recipient1, ok1, _, _, _, err := GuideTaskModuleTurn(ctx, db, node, module, initialSess, steer1, protocol.TurnOrigin{Label: "Steer"}, "init-ok", protocol.PermissionSmart, now)
		if err != nil || !ok1 || recipient1 != inv1.Run.Turn {
			return fmt.Errorf("GuideTaskModuleTurn(initial): id=%v recipient=%v guided=%v err=%v", guided1, recipient1, ok1, err)
		}
		got1, _, err := TakeGuidance(ctx, db, inv1.Run.Turn, guided1)
		if err != nil || len(got1) != 1 || got1[0].Turn.ID != guided1 || got1[0].Message.Text != steer1.Text {
			return fmt.Errorf("TakeGuidance(initial project task): got=%+v err=%v", got1, err)
		}
		if pending, err := PendingGuidance(ctx, db, inv1.Run.Turn); err != nil || pending {
			return fmt.Errorf("PendingGuidance after consume = (%v, %v), want (false, nil)", pending, err)
		}

		// 2. Escalated permission manually linked on project task turn must still be refused by TakeGuidance.
		escTurn, _, err := QueueTaskModuleTurn(ctx, db, node, module, initialSess, steer1, protocol.TurnOrigin{Label: "Steer"}, "init-esc", false, protocol.PermissionSmart, now)
		if err != nil {
			return err
		}
		if _, err := addressGuidanceInternal(ctx, db, escTurn, inv1.Run.Turn, &now, true); err != nil {
			return err
		}
		escRun, err := ReadAgentRun(ctx, db, escTurn)
		if err != nil {
			return err
		}
		escRun.TurnOrigin.TaskPermission = protocol.PermissionFull
		if err := putAgentRun(ctx, db, escRun); err != nil {
			return err
		}
		if pending, err := PendingGuidance(ctx, db, inv1.Run.Turn); err != nil || pending {
			return fmt.Errorf("PendingGuidance for escalated guidance = (%v, %v), want (false, nil)", pending, err)
		}
		if gotEsc, _, err := TakeGuidance(ctx, db, inv1.Run.Turn, escTurn); err != nil || len(gotEsc) != 0 {
			return fmt.Errorf("TakeGuidance consumed escalated guidance: got=%+v err=%v", gotEsc, err)
		}

		// 3. Rebound fresh continuation session (session.ProjectTask == nil, linked in project_task_work, target.TurnOrigin == nil).
		workID := protocol.NewRequestID()
		work := protocol.ProjectTaskWork{
			ID:      workID,
			Project: projID,
			Session: &initialSess,
			State:   protocol.ProjectTaskWorkInProgress,
		}
		workBody, err := encode(work)
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO project_task_work(id,owner,project,session,input,body) VALUES(?1,?2,?3,?4,X'7B7D',?5)`,
			workID.String(), local.ID.String(), projID.String(), initialSess.String(), workBody); err != nil {
			return err
		}
		contStart := protocol.DefaultConversationStart()
		contStart.Project = &projID
		contStart.Config = &cfg
		contStart.Message = protocol.DefaultConversationInput()
		contStart.Message.Text = "Fresh continuation turn"
		contSess, _, err := StartModuleSession(ctx, db, node, profile, module, contStart, "", now)
		if err != nil {
			return fmt.Errorf("start continuation session: %w", err)
		}
		if err := RebindProjectTaskWorkSession(ctx, db, module, initialSess, contSess, nil, protocol.WorktreeID{}); err != nil {
			return fmt.Errorf("rebind work session: %w", err)
		}
		inv2, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv2 == nil || inv2.Session.ID != contSess {
			return fmt.Errorf("claim rebound turn: inv=%+v err=%v", inv2, err)
		}
		run2, err := ReadAgentRun(ctx, db, inv2.Run.Turn)
		if err != nil {
			return err
		}
		run2.TurnOrigin = nil
		if err := putAgentRun(ctx, db, run2); err != nil {
			return err
		}
		steer2 := protocol.DefaultConversationInput()
		steer2.Text = "Also verify rebound continuation guidance"
		guided2, recipient2, ok2, _, _, _, err := GuideTaskModuleTurn(ctx, db, node, module, contSess, steer2, protocol.TurnOrigin{Label: "Steer"}, "rebind-ok", protocol.PermissionSmart, now)
		if err != nil || !ok2 || recipient2 != inv2.Run.Turn {
			return fmt.Errorf("GuideTaskModuleTurn(rebound): id=%v recipient=%v guided=%v err=%v", guided2, recipient2, ok2, err)
		}
		got2, _, err := TakeGuidance(ctx, db, inv2.Run.Turn, guided2)
		if err != nil || len(got2) != 1 || got2[0].Turn.ID != guided2 || got2[0].Message.Text != steer2.Text {
			return fmt.Errorf("TakeGuidance(rebound project task): got=%+v err=%v", got2, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGuideTaskModuleTurnAdmissionInvariant(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		const module = "fixture-policy"
		cfg := base.Config
		cfg.Permission = protocol.PermissionFull
		start := protocol.DefaultConversationStart()
		start.Config = &cfg
		start.Message = protocol.DefaultConversationInput()
		start.Message.Text = "Ordinary non-project-task turn"
		sid, _, err := StartModuleSession(ctx, db, node, profile, module, start, "", now)
		if err != nil {
			return err
		}
		inv, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv == nil || inv.Session.ID != sid {
			return fmt.Errorf("claim unbound turn: inv=%+v err=%v", inv, err)
		}
		// Clear TurnOrigin so the running turn is an ordinary unbound turn on a non-project-task session.
		run, err := ReadAgentRun(ctx, db, inv.Run.Turn)
		if err != nil {
			return err
		}
		run.TurnOrigin = nil
		if err := putAgentRun(ctx, db, run); err != nil {
			return err
		}

		// GuideTaskModuleTurn must NOT attach an unconsumable recipient row; it
		// falls back to queueing an independent follow-up turn.
		steer := protocol.DefaultConversationInput()
		steer.Text = "Follow-up on unbound session"
		turnID, recipient, guided, _, _, _, err := GuideTaskModuleTurn(ctx, db, node, module, sid, steer, protocol.TurnOrigin{Label: "Steer"}, "unbound-fallback", protocol.PermissionSmart, now)
		if err != nil || guided || recipient != (protocol.TurnID{}) || turnID == (protocol.TurnID{}) {
			return fmt.Errorf("GuideTaskModuleTurn(unbound) = (turn=%v, recipient=%v, guided=%v, err=%v), want standalone queued turn", turnID, recipient, guided, err)
		}
		if pending, err := PendingGuidance(ctx, db, inv.Run.Turn); err != nil || pending {
			return fmt.Errorf("PendingGuidance(unbound) = (%v, %v), want (false, nil)", pending, err)
		}

		// Direct addressGuidanceInternal with allowTaskPolicy=true must also
		// enforce the write-boundary invariant and reject unconsumable pairings.
		var faultErr *protocol.Fault
		if _, err := addressGuidanceInternal(ctx, db, turnID, inv.Run.Turn, &now, true); !errors.As(err, &faultErr) || faultErr.Code != guidanceScopeMismatch.Code {
			return fmt.Errorf("addressGuidanceInternal(unconsumable) = %v, want %v", err, guidanceScopeMismatch)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGuideTaskModuleTurnPreservesLowerPermissionOnRelease(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, parentTurn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		const module = "fixture-policy"
		local, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		projID := protocol.NewProjectID()
		if base.Project != nil {
			projID = *base.Project
		} else {
			if _, err := db.ExecContext(ctx, "INSERT INTO projects(id,name,path,appearance,visibility,owner) VALUES(?1,'release-perm','/tmp/release-perm',X'7B7D','private',?2)", projID.String(), local.ID.String()); err != nil {
				return err
			}
			wtID := protocol.NewWorktreeID()
			if _, err := db.ExecContext(ctx, "INSERT INTO worktrees(id,project,path,main) VALUES(?1,?2,'/tmp/release-perm',1)", wtID.String(), projID.String()); err != nil {
				return err
			}
		}

		cfg := base.Config
		cfg.Permission = protocol.PermissionFull
		start := protocol.DefaultConversationStart()
		start.Project = &projID
		start.Config = &cfg
		start.Message = protocol.DefaultConversationInput()
		start.Message.Text = "Full-permission project task"
		sid, _, err := StartModuleSession(ctx, db, node, profile, module, start, "", now)
		if err != nil {
			return err
		}
		inv1, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv1 == nil || inv1.Session.ID != sid {
			return fmt.Errorf("claim full turn: inv=%+v err=%v", inv1, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO project_tasks(session,turn,source_turn) VALUES(?1,?2,?3)`, sid.String(), inv1.Run.Turn.String(), parentTurn.String()); err != nil {
			return err
		}
		run1, err := ReadAgentRun(ctx, db, inv1.Run.Turn)
		if err != nil {
			return err
		}
		run1.TurnOrigin = nil
		if err := putAgentRun(ctx, db, run1); err != nil {
			return err
		}

		// Attach lower-permission (Smart) guidance onto the running Full turn.
		steer := protocol.DefaultConversationInput()
		steer.Text = "Continue with smart permission if released"
		guidedID, recipient, guided, _, _, _, err := GuideTaskModuleTurn(ctx, db, node, module, sid, steer, protocol.TurnOrigin{Label: "Steer"}, "lower-perm-release", protocol.PermissionSmart, now)
		if err != nil || !guided || recipient != inv1.Run.Turn {
			return fmt.Errorf("GuideTaskModuleTurn(lower perm): id=%v recipient=%v guided=%v err=%v", guidedID, recipient, guided, err)
		}

		// Finish the running Full turn BEFORE consuming the guidance so
		// releaseGuidance detaches guidedID to run as its own standalone turn.
		if _, _, err := FinishTurn(ctx, db, inv1.Run.Turn, protocol.ConversationStatusCompleted, nil, now.Add(time.Second)); err != nil {
			return fmt.Errorf("finish target turn: %w", err)
		}
		inv2, _, err := ClaimNext(ctx, db, now.Add(2*time.Second))
		if err != nil || inv2 == nil || inv2.Run.Turn != guidedID {
			return fmt.Errorf("claim released guidance turn: inv=%+v err=%v", inv2, err)
		}
		if inv2.Turn.Config.Permission != protocol.PermissionSmart {
			return fmt.Errorf("released turn permission = %q, want %q", inv2.Turn.Config.Permission, protocol.PermissionSmart)
		}
		if inv2.Run.TurnOrigin == nil || inv2.Run.TurnOrigin.TaskPermission != protocol.PermissionSmart {
			return fmt.Errorf("released turn origin = %+v, want TaskPermission=%q", inv2.Run.TurnOrigin, protocol.PermissionSmart)
		}
		if err := CheckTaskTurnPermission(ctx, db, inv2); err != nil {
			return fmt.Errorf("CheckTaskTurnPermission on released lower-perm guidance: %w", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestForkConversationAtHonorsThroughTurn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	profile := t.TempDir()
	var testErr error
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var rawOwner string
		if err := db.QueryRowContext(ctx, "SELECT id FROM users LIMIT 1").Scan(&rawOwner); err != nil {
			testErr = fmt.Errorf("select local user: %w", err)
			return nil
		}
		ownerID, err := protocol.ParseUserID(rawOwner)
		if err != nil {
			testErr = fmt.Errorf("parse user id: %w", err)
			return nil
		}
		projDir := t.TempDir()
		projOut, _, err := createProject(ctx, db, ownerID, protocol.ProjectsDraft{Name: "ForkTest", Path: projDir}, PreparedPaths{Path: projDir})
		if err != nil {
			testErr = fmt.Errorf("createProject: %w", err)
			return nil
		}
		proj := projOut.Data.(protocol.Project)
		wt2ID := protocol.NewWorktreeID()
		wt2Path := t.TempDir()
		if _, err := db.ExecContext(ctx, "INSERT INTO worktrees(id,project,path,main) VALUES(?1,?2,?3,0)", wt2ID.String(), proj.ID.String(), wt2Path); err != nil {
			testErr = fmt.Errorf("insert worktree: %w", err)
			return nil
		}
		cfg := base.Config
		sessOut, _, err := createSession(ctx, db, node, profile, protocol.CommandCreateSessionPayload{Project: &proj.ID, Config: &cfg})
		if err != nil {
			testErr = fmt.Errorf("createSession: %w", err)
			return nil
		}
		sess := sessOut.Data.(protocol.Session)
		var turns []protocol.TurnID
		for i := 0; i < 2; i++ {
			input := protocol.DefaultConversationInput()
			input.Text = fmt.Sprintf("Turn %d", i)
			request := protocol.NewRequest(node, protocol.Command{Kind: "submit_turn", Data: &protocol.CommandSubmitTurnPayload{Session: sess.ID, ExpectedRevision: sess.Revision, Message: input}})
			body, err := encode(request)
			if err != nil {
				testErr = fmt.Errorf("encode request: %w", err)
				return nil
			}
			if _, err = db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'admitted')", node[:], request.ID.String(), body); err != nil {
				testErr = fmt.Errorf("insert request: %w", err)
				return nil
			}
			capture, err := admitAgentTurn(ctx, db, node, node, request, sess, protocol.ConversationRunKindTask, true)
			if err != nil {
				testErr = fmt.Errorf("admit turn %d: %w", i, err)
				return nil
			}
			if _, _, err := ClaimNext(ctx, db, now.Add(time.Duration(i)*time.Second)); err != nil {
				testErr = fmt.Errorf("claim turn %d: %w", i, err)
				return nil
			}
			userMsg := canonical.NewMessage(canonical.User, canonical.Text(0, input.Text))
			user := canonical.NewRecord(capture.ID, "message", &userMsg, now)
			user.Provenance.Author = "user"
			if _, _, err = AppendCanonical(ctx, db, sess.ID, user); err != nil {
				testErr = fmt.Errorf("append user %d: %w", i, err)
				return nil
			}
			replyMsg := canonical.NewMessage(canonical.Assistant, canonical.Text(0, fmt.Sprintf("Reply %d", i)))
			reply := canonical.NewRecord(capture.ID, "message", &replyMsg, now)
			reply.Provenance.Author = "sailry"
			if _, _, err = AppendCanonical(ctx, db, sess.ID, reply); err != nil {
				testErr = fmt.Errorf("append reply %d: %w", i, err)
				return nil
			}
			if _, _, err = FinishTurn(ctx, db, capture.ID, protocol.ConversationStatusCompleted, nil, now); err != nil {
				testErr = fmt.Errorf("finish turn %d: %w", i, err)
				return nil
			}
			turns = append(turns, capture.ID)
		}
		out, _, err := forkConversationAt(ctx, db, protocol.CommandForkConversationAtPayload{
			Session:          sess.ID,
			Worktree:         wt2ID,
			Through:          &turns[0],
			ExpectedRevision: sess.Revision,
		})
		if err != nil {
			testErr = fmt.Errorf("forkConversationAt: %w", err)
			return nil
		}
		forked := out.Data.(protocol.Session)
		if forked.Worktree != wt2ID || forked.Fork == nil || forked.Fork.Through != turns[0] {
			testErr = fmt.Errorf("forked = %+v, want worktree=%v through=%v", forked, wt2ID, turns[0])
			return nil
		}
		history, err := ReadConversation(ctx, db, forked.ID, nil, 20)
		if err != nil {
			testErr = fmt.Errorf("read forked conversation: %w", err)
			return nil
		}
		if len(history.Page.Runs) != 1 || history.Page.Runs[0].Turn != turns[0] {
			testErr = fmt.Errorf("forked history runs = %d, want only turn[0]", len(history.Page.Runs))
			return nil
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if testErr != nil {
		t.Fatal(testErr)
	}
}
