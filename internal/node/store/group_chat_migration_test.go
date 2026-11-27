package store

import (
	"database/sql"
	"fmt"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestGroupChatMembersMigrationReopensLegacyStore(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	// Populate the actual on-disk legacy shape and reopen through Store.Open.
	schemaExecute(t, storage.Node, "ALTER TABLE session_associations DROP COLUMN group_members")
	open := protocol.ConversationAssociation{Namespace: "native", Kind: protocol.GroupChatAssociationKind, ID: "earlier-room"}
	schemaExecute(t, storage.Node, "INSERT INTO session_associations(session,namespace,kind,identity) VALUES(?1,?2,?3,?4)",
		base.ID.String(), open.Namespace, open.Kind, open.ID)
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded := reopenSchemaFixture(t, storage.Profile, node)
	if err := upgraded.Node.Write(ctx, func(db *sql.Conn) error {
		legacy, err := ReadSession(ctx, db, base.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(legacy.Association, &open) {
			return fmt.Errorf("migration changed the old group: %+v", legacy.Association)
		}
		team, _, err := putGroupRecipient(ctx, db, "review", base.Config)
		if err != nil {
			return err
		}
		message := groupRecipientInput("team", team.Name, protocol.TeamReference{ID: team.ID, Revision: team.Revision})
		out, err := queueFixtureCommand(ctx, db, upgraded, node, "submit_task", &protocol.CommandSubmitTaskPayload{Session: legacy.ID, Message: message}, now)
		if err != nil {
			return err
		}
		if turn := out.Data.(protocol.QueuedTurn); turn.Roles.Team == nil || turn.Roles.Team.ID != team.ID {
			return fmt.Errorf("old group no longer addresses available teams: %+v", turn.Roles)
		}

		draft := groupChatDraft(base.Config)
		draft.Association.Kind = protocol.NamedGroupChatAssociationKind
		draft.Association.Members = &protocol.GroupChatMembers{}
		draft.Message.Text = "Start an unaddressed turn"
		out, err = queueFixtureCommand(ctx, db, upgraded, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		named, err := ReadSession(ctx, db, out.Data.(protocol.QueuedTurn).Session)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(named.Association, draft.Association) {
			return fmt.Errorf("an explicit empty list was not persisted: %+v", named.Association)
		}
		_, err = queueFixtureCommand(ctx, db, upgraded, node, "submit_task", &protocol.CommandSubmitTaskPayload{Session: named.ID, Message: message}, now)
		if !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("the migrated empty roster accepted a team: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
