package node

import (
	"database/sql"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAttentionDoesNotWaitForTranscriptPublication(t *testing.T) {
	n := nodeFixture(t)
	ctx := t.Context()
	session := sessionFixture(t, n)
	commandFixture(t, n, protocol.Command{Kind: "rename_session", Data: protocol.CommandRenameSessionPayload{Session: session.ID, ExpectedRevision: session.Revision, Title: "Keep this title"}})
	set := func(read bool, revision uint64) protocol.Command {
		return protocol.Command{Kind: "set_session_read", Data: protocol.CommandSetSessionReadPayload{Session: session.ID, Read: read, ExpectedRevision: revision}}
	}
	unread := commandFixture(t, n, set(false, 0)).Data.(protocol.Session)
	cursor := snapshotFixture(t, n).Cursor
	req := protocol.NewRequest(n.ID(), set(true, 1))
	for _, lock := range []string{"publication", "admission"} {
		if lock == "admission" {
			req = protocol.NewRequest(n.ID(), set(true, 1))
		}
		var unlock func()
		if lock == "publication" {
			unlock = n.agent.LockPublication()
		} else {
			n.admitting.Lock()
			unlock = n.admitting.Unlock
		}
		done := make(chan error, 1)
		go func() {
			accepted, err := n.Dispatch(ctx, n.ID(), req)
			if err == nil {
				result, ok := <-accepted.Completion
				if !ok || !accepted.Receipt.Durable || result.Fault != nil {
					err = fmt.Errorf("missing attention receipt: %v", result.Fault)
				} else if got, ok := result.Output.Data.(protocol.Session); !ok || got.Activity.Attention.Unread || got.Activity.Attention.Revision != 2 || got.Activity.Title != unread.Activity.Title || got.Revision != unread.Revision {
					err = fmt.Errorf("incomplete attention response: %+v", got)
				}
			}
			done <- err
		}()
		select {
		case err := <-done:
			unlock()
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			unlock()
			<-done
			t.Fatalf("attention waited for %s", lock)
		}
	}
	conflict := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), set(false, 1)))
	if conflict.Fault == nil || conflict.Fault.Code != protocol.ErrorCodeRevisionConflict {
		t.Fatalf("stale update: %v", conflict.Fault)
	}
	stored := commandFixture(t, n, protocol.Command{Kind: "read_session", Data: protocol.CommandReadSessionPayload{Session: session.ID}}).Data.(protocol.Session)
	if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		_, events, err := store.EventPage(ctx, db, n.ID(), cursor, cursor+1)
		if err != nil {
			return err
		}
		if len(events) != 1 || events[0].Event.Kind != "conversation_changed" {
			return fmt.Errorf("attention events: %+v", events)
		}
		body, ok := dispatchPayload[protocol.EventConversationChangedPayload](events[0].Event.Data)
		if !ok || body.Session != session.ID || !reflect.DeepEqual(body.Activity, &stored.Activity) {
			return fmt.Errorf("incomplete activity: %+v", body)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	commandFixture(t, n, set(false, 2))
	if replay := dispatchFixture(t, n, n.ID(), req); replay.Fault != nil || snapshotFixture(t, n).Cursor != cursor+2 {
		t.Fatalf("replayed attention changed history: %v", replay.Fault)
	}
}
