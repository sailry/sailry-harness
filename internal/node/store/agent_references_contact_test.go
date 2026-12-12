package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAgentHistoryContactBoundary(t *testing.T) {
	for _, directory := range []string{DirectoryRole, DirectoryTeam} {
		t.Run(directory, func(t *testing.T) {
			t.Parallel()
			storage, node, session, turn, _ := agentHistoryFixture(t, protocol.WorkModeCode)
			ctx := t.Context()
			source := AgentHistorySource{Caller: node, Session: session.ID, Turn: turn}
			err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				bind := func(id protocol.SessionID, namespace, kind, identity, dir string) error {
					_, err := db.ExecContext(ctx, "INSERT INTO session_associations(session,namespace,kind,identity,directory) VALUES(?1,?2,?3,?4,?5)", id.String(), namespace, kind, identity, dir)
					return err
				}
				contact := protocol.RoleID{1}.String()
				if err := bind(session.ID, "test", "desk", contact, directory); err != nil {
					return err
				}
				var sessions []protocol.Session
				for _, a := range [][4]string{
					{"test", "desk", contact, directory},
					{"test", "desk", contact, directory},
					{"test", "desk", protocol.RoleID{2}.String(), directory},
					{"test", "other-desk", contact, directory},
					{"other", "desk", contact, directory},
					{"test", "desk", contact, ""},
					{},
				} {
					out, _, err := createSession(ctx, db, node, "", protocol.CommandCreateSessionPayload{Config: &session.Config})
					if err != nil {
						return err
					}
					target := out.Data.(protocol.Session)
					if a[0] != "" {
						if err = bind(target.ID, a[0], a[1], a[2], a[3]); err != nil {
							return err
						}
					}
					sessions = append(sessions, target)
				}
				list := func(args map[string]any) (page agentDirectoryPage, err error) {
					raw, err := encode(args)
					if err != nil {
						return page, err
					}
					data, err := ReadAgentReference(ctx, db, node, source, "list_sessions", raw)
					if err != nil {
						return page, err
					}
					return page, json.Unmarshal(data, &page)
				}
				page, err := list(map[string]any{"limit": 1})
				if err != nil || len(page.Sessions) != 1 || page.Sessions[0].Session != sessions[1].ID || page.NextBefore == nil {
					return fmt.Errorf("first page: %+v, %v", page, err)
				}
				if _, err := db.ExecContext(ctx, "UPDATE sessions SET history_revision=history_revision+1 WHERE id=?1", sessions[2].ID.String()); err != nil {
					return err
				}
				next, err := list(map[string]any{"revision": page.Revision, "before": *page.NextBefore})
				if err != nil || len(next.Sessions) != 1 || next.Sessions[0].Session != sessions[0].ID || next.NextBefore != nil {
					return fmt.Errorf("next page: %+v, %v", next, err)
				}
				order, err := ReadSession(ctx, db, sessions[2].ID)
				if err != nil {
					return err
				}
				if _, err := list(map[string]any{"before": order.CreationOrder}); err == nil {
					return errors.New("foreign cursor accepted")
				}
				check := func(id protocol.SessionID, allowed bool) error {
					for _, kind := range []string{"read_session", "search_session"} {
						args := map[string]any{"session": id}
						if kind == "search_session" {
							args["text"] = "fixture"
						}
						raw, err := encode(args)
						if err != nil {
							return err
						}
						_, err = ReadAgentReference(ctx, db, node, source, kind, raw)
						var f *protocol.Fault
						if (allowed && err != nil) || (!allowed && (!errors.As(err, &f) || f.Code != protocol.ErrorCodePermissionDenied)) {
							return fmt.Errorf("%s for %s, allowed=%v: %v", kind, id, allowed, err)
						}
					}
					return nil
				}
				for i, target := range sessions {
					if err := check(target.ID, i < 2); err != nil {
						return err
					}
				}
				// The user may share a specific conversation on this turn.
				input := protocol.DefaultConversationInput()
				input.Text = "Review this"
				input.References = []protocol.ConversationReference{{Label: "Shared", Target: protocol.ConversationReferenceTarget{Kind: "session", Data: sessions[2].ID}}}
				if err := validateAgentReferences(ctx, db, session, input, nil, nil); err != nil {
					return err
				}
				raw, err := encode(input)
				if err != nil {
					return err
				}
				if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET input=?1 WHERE turn=?2", raw, turn.String()); err != nil {
					return err
				}
				if err := check(sessions[2].ID, true); err != nil {
					return err
				}
				if err := check(sessions[3].ID, false); err != nil {
					return err
				}
				page, err = list(map[string]any{"include_current": true})
				if err != nil || len(page.Sessions) != 3 {
					return fmt.Errorf("directory after reference: %+v %v", page, err)
				}
				// A child inherits the parent directory, but not the parent's
				// explicit references, and can always read its own session.
				if _, err = db.ExecContext(ctx, "DELETE FROM session_associations WHERE session=?1", session.ID.String()); err != nil {
					return err
				}
				parent, err := encode(protocol.Delegation{Session: sessions[0].ID, Turn: turn, Entry: "call"})
				if err != nil {
					return err
				}
				if _, err = db.ExecContext(ctx, "INSERT INTO agent_delegations(turn,parent_turn,entry,part,body) VALUES(?1,?1,'call',0,?2)", turn.String(), parent); err != nil {
					return err
				}
				if err := check(session.ID, true); err != nil {
					return err
				}
				if err := check(sessions[0].ID, true); err != nil {
					return err
				}
				if err := check(sessions[2].ID, false); err != nil {
					return err
				}
				page, err = list(map[string]any{"include_current": true})
				if err != nil || len(page.Sessions) != 3 {
					return fmt.Errorf("worker directory: %+v %v", page, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
