package store

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectReferenceAdmissionUsesNodeDirectory(t *testing.T) {
	t.Parallel()
	storage, node, session, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var accepted protocol.TurnID
	var selected protocol.ProjectID
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := CreateUser(ctx, db, "Other project owner")
		if err != nil {
			return err
		}
		ownerCtx := WithUser(ctx, owner)
		create := func(name string, visibility protocol.ProjectVisibility) (protocol.Project, error) {
			draft := protocol.DefaultProjectsDraft()
			draft.Name, draft.Path, draft.Visibility = name, t.TempDir(), visibility
			out, _, err := createProject(ownerCtx, db, owner.ID, draft, PreparedPaths{Path: draft.Path})
			if err != nil {
				return protocol.Project{}, err
			}
			return out.Data.(protocol.Project), nil
		}
		shared, err := create("Node project name", protocol.ProjectVisibilityShared)
		if err != nil {
			return err
		}
		private, err := create("Private project", protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		removed, err := create("Removed project", protocol.ProjectVisibilityShared)
		if err != nil {
			return err
		}
		if _, _, err = recordProjectRemoval(ownerCtx, db, removed); err != nil {
			return err
		}
		if name, err := ReadAgentProjectReferenceName(ctx, db, shared.ID); name != shared.Name || err != nil {
			return fmt.Errorf("reference reads %q, want %q: %v", name, shared.Name, err)
		}

		input := func(id protocol.ProjectID) *protocol.CommandQueueTurnPayload {
			return &protocol.CommandQueueTurnPayload{
				Session: session.ID, ExpectedRevision: session.Revision,
				Message: protocol.ConversationInput{Text: "Compare projects", References: []protocol.ConversationReference{
					{Target: protocol.ConversationReferenceTarget{Kind: "project"}, Label: "Current project"},
					{Target: protocol.ConversationReferenceTarget{Kind: "project_ref", Data: &id}, Label: "Client label"},
				}},
			}
		}
		for _, row := range []struct {
			id   protocol.ProjectID
			want protocol.ErrorCode
		}{
			{private.ID, protocol.ErrorCodePermissionDenied},
			{removed.ID, protocol.ErrorCodeNotFound},
			{protocol.NewProjectID(), protocol.ErrorCodeNotFound},
			{protocol.ProjectID{}, protocol.ErrorCodeInvalidRequest},
		} {
			_, err := queueFixtureCommand(ctx, db, storage, node, "queue_turn", input(row.id), now)
			fault, ok := errors.AsType[*protocol.Fault](err)
			if !ok || fault.Code != row.want {
				return fmt.Errorf("project %s: want %s, got %v", row.id, row.want, err)
			}
		}
		out, err := queueFixtureCommand(ctx, db, storage, node, "queue_turn", input(shared.ID), now)
		if err != nil {
			return err
		}
		accepted, selected = out.Data.(protocol.QueuedTurn).ID, shared.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		queued, err := readQueuedMessage(ctx, db, accepted)
		if err != nil {
			return err
		}
		refs := queued.Message.References
		if len(refs) != 2 || refs[0].Target.Kind != "project" || refs[0].Target.Data != nil || refs[0].Label != "Current project" {
			return fmt.Errorf("legacy reference changed in storage: %+v", refs)
		}
		id, ok := refs[1].Target.Data.(*protocol.ProjectID)
		if refs[1].Target.Kind != "project_ref" || !ok || *id != selected || refs[1].Label != "Client label" {
			return fmt.Errorf("selected reference changed in storage: %+v", refs[1])
		}
		run, err := ReadAgentRun(ctx, db, accepted)
		if err != nil {
			return err
		}
		if run.Session != session.ID || run.Worktree != session.Worktree {
			return fmt.Errorf("reference changed the admitted session or worktree: %+v", run)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
