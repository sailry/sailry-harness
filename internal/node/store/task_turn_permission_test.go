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
