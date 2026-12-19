package store

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestImmediateStopEditAndSendProjection(t *testing.T) {
	t.Parallel()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		command := func(kind string, data any) error {
			_, err := queueFixtureCommand(ctx, db, storage, node, kind, data, now)
			return err
		}
		snapshot, err := ReadConversationSnapshot(ctx, db, session.ID, 20, nil)
		if err != nil {
			return err
		}
		snapshot.Node = node
		projection := client.NewConversationProjection(node, session.ID, 1)
		if _, err = projection.Apply(1, protocol.Update{Kind: "conversation_snapshot", Data: snapshot}); err != nil {
			return err
		}
		publish := func(kind string, data any) error {
			frame := protocol.ConversationFrame{Node: node, Session: session.ID, Sequence: projection.Snapshot().Sequence + 1, Change: protocol.ConversationChange{Kind: kind, Data: data}}
			if applied, err := projection.Apply(1, protocol.Update{Kind: "conversation_frame", Data: frame}); err != nil || applied != client.Applied {
				return fmt.Errorf("publish %s: %v, %v", kind, applied, err)
			}
			return nil
		}
		refresh := func() error {
			activity, err := ReadConversationActivity(ctx, db, session.ID, 20)
			if err != nil {
				return err
			}
			for _, run := range activity.Runs {
				if err = publish("run", run); err != nil {
					return err
				}
			}
			return publish("queue", activity.Queue)
		}
		if err = command("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn}); err != nil {
			return err
		}
		if _, _, err = FinishTurn(ctx, db, turn, protocol.ConversationStatusCancelled, nil, now); err != nil {
			return err
		}
		if err = refresh(); err != nil {
			return err
		}
		item := projection.Snapshot().Page.Queue.Items[0]
		edited := protocol.ConversationInput{Text: "Edited input"}
		if err = command("edit_queued_turn", &protocol.CommandEditQueuedTurnPayload{Turn: turn, ExpectedRevision: item.Revision, Message: edited}); err != nil {
			return err
		}
		if err = refresh(); err != nil {
			return err
		}
		page := projection.Snapshot().Page
		if page.Runs[0].Input != nil || page.Queue.Items[0].Preview != edited.Text {
			return fmt.Errorf("edited input was not exclusive to the queue: %+v", page)
		}
		reopened, err := ReadConversationSnapshot(ctx, db, session.ID, 20, nil)
		if err != nil || reopened.Page.Runs[0].Input != nil {
			return fmt.Errorf("stopped input reappeared in history: %v", err)
		}
		if err = command("send_queued_turn", &protocol.CommandSendQueuedTurnPayload{Turn: turn, ExpectedRevision: page.Queue.Items[0].Revision}); err != nil {
			return err
		}
		if err = refresh(); err != nil {
			return err
		}
		invocation, _, err := ClaimNext(ctx, db, now)
		if err != nil || invocation == nil || invocation.Run.Turn != turn || invocation.Message.Text != edited.Text {
			return fmt.Errorf("edited input was not claimed: %v", err)
		}
		if err = refresh(); err != nil {
			return err
		}
		page = projection.Snapshot().Page
		if len(page.Queue.Items) != 0 || len(page.Runs) != 1 || page.Runs[0].Input == nil || page.Runs[0].Input.Message.Text != edited.Text {
			return fmt.Errorf("unexpected handoff: %+v", page)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
