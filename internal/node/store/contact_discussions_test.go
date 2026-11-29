package store

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNativeContactAdmissionUsesItsCatalogAndOnlyOwnerInput(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		team, role, err := putGroupRecipient(ctx, db, "design", base.Config)
		if err != nil {
			return err
		}
		a := protocol.ConversationAssociation{Namespace: "native-product", Kind: protocol.BotDeskAssociation, ID: role.ID.String()}
		draft := protocol.DefaultConversationStart()
		draft.Association = &a
		draft.Message = groupRecipientInput("team", team.Name, &protocol.TeamReference{ID: team.ID, Revision: team.Revision})
		provider, err := StartSessionProvider(ctx, db, draft)
		if err != nil || provider != base.Config.Provider {
			return fmt.Errorf("contact provider without Node defaults: %v, %v", provider, err)
		}
		first, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		started := first.Data.(protocol.QueuedTurn)
		if started.Roles.SelectedRole != role.ID || started.Roles.Team != nil || started.Roles.ReplySpeaker != role.Name {
			return fmt.Errorf("another member mention changed the contact: %+v", started.Roles)
		}
		draft.Message = protocol.ConversationInput{Text: "Another owner message"}
		again, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		reused := again.Data.(protocol.QueuedTurn)
		if reused.Session != started.Session || reused.ID == started.ID {
			return fmt.Errorf("two drafts did not produce two turns in one contact: %+v, %+v", started, reused)
		}
		if _, _, err := StartModuleSession(ctx, db, node, storage.Profile, "calendar", draft, "schedule", now); !contactAdmissionDenied(err) {
			return fmt.Errorf("module started a contact: %v", err)
		}
		if _, _, err := QueueModuleTurn(ctx, db, node, "calendar", started.Session, draft.Message, protocol.TurnOrigin{}, "queue", true, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("module woke the contact: %v", err)
		}
		if _, _, err = ExecuteTeamCommand(ctx, db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: role.ID, ExpectedRevision: role.Revision}}); err != nil {
			return err
		}
		for _, turn := range []protocol.TurnID{started.ID, reused.ID} {
			run, err := ReadAgentRun(ctx, db, turn)
			if err != nil || run.Status != protocol.ConversationStatusCancelled {
				return fmt.Errorf("deleted contact retained a queued message: %+v %v", run, err)
			}
		}
		if _, err := contactApprovalOwner(ctx, db, started.Session, protocol.ProjectTaskOwnerSelection{}); !contactAdmissionDenied(err) {
			return fmt.Errorf("removed contact retained approval authority: %v", err)
		}
		if _, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("removed contact could reopen: %v", err)
		}
		session, err := ReadSession(ctx, db, started.Session)
		if err != nil || !session.Archived {
			return fmt.Errorf("removed contact history: %+v %v", session, err)
		}
		if _, _, err := archiveSession(ctx, db, protocol.CommandSetSessionArchivedPayload{Session: session.ID, ExpectedRevision: session.Revision}); !contactAdmissionDenied(err) {
			return fmt.Errorf("removed contact could restore the archived chat: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func contactAdmissionDenied(err error) bool {
	fault, ok := errors.AsType[*protocol.Fault](err)
	return ok && fault.Code == protocol.ErrorCodePermissionDenied
}
