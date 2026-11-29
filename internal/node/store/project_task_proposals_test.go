package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPendingProjectTaskProposalsRespectBothScopesAndResolution(t *testing.T) {
	storage, _, source, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owned := WithUser(ctx, owner)
		other, err := CreateUser(ctx, db, "Another owner")
		if err != nil {
			return err
		}
		project, err := projectTaskFixtureProject(t, owned, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		draft := protocol.StartProjectTaskInput{Message: "Full owner instructions", Title: "Inspect release", Project: project.ID}
		args, err := json.Marshal(draft)
		if err != nil {
			return err
		}
		call := canonical.ToolRequest{ID: "task-call", Name: "fixture_dispatch", Arguments: args}
		record := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
		record.Provenance.Author = "assistant"
		if _, _, err = AppendCanonical(owned, db, source.ID, record); err != nil {
			return err
		}
		op := protocol.ToolOperationStartProjectTask
		pending, _, err := BeginApproval(owned, db, turn, canonical.ToolIdentity{ID: &call.ID, Name: call.Name, Arguments: args}, &ApprovalBinding{Module: "desk", Tool: call.Name, Operation: &op, DiscussionProject: true}, now)
		if err != nil {
			return err
		}
		if err = PrepareProjectTaskApproval(owned, db, pending, draft); err != nil {
			return err
		}
		for _, tc := range []struct {
			user    protocol.User
			module  string
			project protocol.ProjectID
			count   int
		}{
			{owner, "desk", protocol.ProjectID{}, 1}, {owner, "desk", project.ID, 1}, {owner, "another", project.ID, 0},
			{owner, "desk", protocol.NewProjectID(), 0}, {other, "desk", project.ID, 0},
		} {
			got, err := ListProjectTaskProposals(WithUser(ctx, tc.user), db, tc.module, tc.project)
			if err != nil || len(got) != tc.count {
				return fmt.Errorf("module %s scope %s: %+v, %v", tc.module, tc.project, got, err)
			}
			if tc.count > 0 && (got[0].Title != draft.Title || got[0].Project != project.ID || got[0].Session != source.ID || got[0].Approval != pending.ID || got[0].CreatedAt != now.UnixMilli()) {
				return fmt.Errorf("unexpected proposal: %+v", got[0])
			}
		}
		_, _, err = resolveApproval(owned, db, protocol.CommandResolveApprovalPayload{Session: source.ID, Approval: pending.ID, Decision: protocol.ConversationDecision{Kind: "deny"}})
		if err != nil {
			return err
		}
		got, err := ListProjectTaskProposals(owned, db, "desk", project.ID)
		if err != nil || len(got) != 0 {
			return fmt.Errorf("resolved approval still pending: %+v, %v", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
