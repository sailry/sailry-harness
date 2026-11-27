package store

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectTaskOriginOnlyProjectsToDispatchOwner(t *testing.T) {
	t.Parallel()
	storage, node, source, parent, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		other, err := CreateUser(ctx, db, "Project collaborator")
		if err != nil {
			return err
		}
		owned := WithUser(ctx, owner)
		pd := protocol.DefaultProjectsDraft()
		pd.Name, pd.Path, pd.Visibility = "Shared work", t.TempDir(), protocol.ProjectVisibilityShared
		p, _, err := createProject(owned, db, owner.ID, pd, PreparedPaths{Path: pd.Path})
		if err != nil {
			return err
		}
		project := p.Data.(protocol.Project)
		draft := protocol.DefaultConversationStart()
		draft.Project, draft.Config, draft.Message.Text = &project.ID, &source.Config, "Execute"
		out, err := queueFixtureCommand(owned, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		work := out.Data.(protocol.QueuedTurn)
		if _, err = db.ExecContext(ctx, `INSERT INTO project_tasks(session,turn,source_turn) VALUES(?1,?2,?3)`, work.Session.String(), work.ID.String(), parent.String()); err != nil {
			return err
		}
		task, err := ReadSession(owned, db, work.Session)
		if err != nil {
			return err
		}
		events, err := RecordEvents(owned, db, node, []protocol.Event{{Kind: "task_started", Data: protocol.EventTaskStartedPayload{Session: &task, Turn: work}}})
		if err != nil {
			return err
		}
		for _, u := range []protocol.User{owner, other} {
			current := WithUser(ctx, u)
			sessions, err := ReadSessions(current, db)
			if err != nil {
				return err
			}
			found := false
			check := func(s protocol.Session) error {
				if u.ID != owner.ID {
					if s.ProjectTask != nil {
						return fmt.Errorf("private origin leaked to shared project collaborator")
					}
				} else if s.ProjectTask == nil || s.ProjectTask.Source != source.ID || s.ProjectTask.SourceTurn != parent || s.ProjectTask.Turn != work.ID {
					return fmt.Errorf("incorrect owned origin: %+v", s.ProjectTask)
				}
				return nil
			}
			for _, s := range sessions {
				if s.ID == work.Session {
					found = true
					if err := check(s); err != nil {
						return err
					}
				}
			}
			if !found {
				return fmt.Errorf("shared project task missing")
			}
			e, err := RefreshEventAccess(current, db, events[0])
			if err != nil {
				return err
			}
			v, ok := e.Event.Data.(*protocol.EventTaskStartedPayload)
			if !ok || v.Session == nil {
				return fmt.Errorf("unexpected event %s: %T", e.Event.Kind, e.Event.Data)
			}
			if err := check(*v.Session); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
