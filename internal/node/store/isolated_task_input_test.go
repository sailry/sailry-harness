package store

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestIsolatedTaskInputCommands(t *testing.T) {
	for name, origin := range map[string]protocol.TurnOrigin{
		"routed_metadata": {Module: routedFollowUpOrigin},
		"local_policy":    {Module: "fixture-policy", TaskPermission: protocol.PermissionSmart},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			storage, node, session, recipient, now := agentHistoryFixture(t, protocol.WorkModeCode)
			if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				// Install the persisted classification directly: this fixture tests queue
				// isolation, not the separate admission and payload redemption protocols.
				mark := func(id protocol.TurnID, value *protocol.TurnOrigin) error {
					run, err := ReadAgentRun(ctx, db, id)
					if err != nil {
						return err
					}
					run.TurnOrigin = value
					return putAgentRun(ctx, db, run)
				}
				cmd := func(kind string, data any) (protocol.Output, error) {
					return queueFixtureCommand(ctx, db, storage, node, kind, data, now)
				}
				refuses := func(kind string, data any, want protocol.Fault) error {
					_, err := cmd(kind, data)
					var got *protocol.Fault
					if !errors.As(err, &got) || got.Code != want.Code || got.Message != want.Message {
						return fmt.Errorf("%s: got %v, want %v", kind, err, want.Message)
					}
					return nil
				}
				message := protocol.ConversationInput{Text: "Input fixture"}
				out, err := cmd("queue_turn", &protocol.CommandQueueTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: message})
				if err != nil {
					return err
				}
				source := out.Data.(protocol.QueuedTurn).ID
				queued, err := readQueuedMessage(ctx, db, source)
				if err != nil {
					return err
				}
				address := &protocol.CommandGuideQueuedTurnPayload{Turn: source, Recipient: recipient, ExpectedRevision: queued.Revision}
				direct := &protocol.CommandGuideTurnPayload{Recipient: recipient, ExpectedRevision: session.Revision, Message: message}
				if err := mark(source, &origin); err != nil {
					return err
				}
				if err := refuses("edit_queued_turn", &protocol.CommandEditQueuedTurnPayload{Turn: source, ExpectedRevision: queued.Revision, Message: message}, queueInputNotEditable); err != nil {
					return err
				}
				if err := refuses("replace_turn", &protocol.CommandReplaceTurnPayload{Session: session.ID, Turn: source, ExpectedRevision: session.Revision, Message: message}, queueInputNotEditable); err != nil {
					return err
				}
				if err := refuses("guide_queued_turn", address, guidanceScopeMismatch); err != nil {
					return err
				}
				if err := mark(source, nil); err != nil {
					return err
				}
				if err := mark(recipient, &origin); err != nil {
					return err
				}
				if err := refuses("guide_turn", direct, guidanceScopeMismatch); err != nil {
					return err
				}
				if err := refuses("guide_queued_turn", address, guidanceScopeMismatch); err != nil {
					return err
				}
				if err := mark(recipient, nil); err != nil {
					return err
				}
				// Old pending links must not be consumed in either direction. An
				// ordinary pair is the positive control for the very same link.
				guide, err := cmd("guide_turn", direct)
				if err != nil {
					return err
				}
				id := guide.Data.(protocol.QueuedTurn).ID
				for _, side := range []protocol.TurnID{recipient, id} {
					if err := mark(side, &origin); err != nil {
						return err
					}
					got, events, err := TakeGuidance(ctx, db, recipient, id)
					if err != nil || len(got) != 0 || len(events) != 0 {
						return fmt.Errorf("consumed isolated input: %v %v %v", got, events, err)
					}
					if err := mark(side, nil); err != nil {
						return err
					}
				}
				got, _, err := TakeGuidance(ctx, db, recipient, id)
				if err != nil || len(got) != 1 || got[0].Turn.ID != id {
					return fmt.Errorf("ordinary guidance: %v %v", got, err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
