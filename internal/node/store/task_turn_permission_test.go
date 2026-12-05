package store

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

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
