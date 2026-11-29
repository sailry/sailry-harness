package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotRecipientRosterProjectLead(t *testing.T) {
	t.Parallel()
	projID := protocol.NewProjectID()
	assoc := &protocol.ConversationAssociation{
		Namespace: "sailry-code",
		Kind:      protocol.ProjectLeadAssociationKind,
		ID:        "project:" + projID.String(),
	}
	teamRef := &protocol.TeamReference{ID: protocol.NewTeamID(), Revision: 1}
	roleA := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 1, Key: "lead", Name: "Lead"}
	roleB := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 1, Key: "peer", Name: "Peer"}

	for _, tc := range []struct {
		name     string
		roles    protocol.RoleSnapshot
		wantOK   bool
		wantRole *protocol.RoleID
	}{
		{
			name:   "bot lead",
			roles:  protocol.RoleSnapshot{Execution: protocol.ConversationExecutionModel},
			wantOK: true,
		},
		{
			name:   "team lead",
			roles:  protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Team: teamRef, Profiles: []protocol.RoleProfile{roleA, roleB}},
			wantOK: true,
		},
		{
			name:     "role lead",
			roles:    protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Profiles: []protocol.RoleProfile{roleA}},
			wantOK:   true,
			wantRole: &roleA.ID,
		},
		{
			name:   "model execution with team invalid",
			roles:  protocol.RoleSnapshot{Execution: protocol.ConversationExecutionModel, Team: teamRef},
			wantOK: false,
		},
		{
			name:   "model execution with profiles invalid",
			roles:  protocol.RoleSnapshot{Execution: protocol.ConversationExecutionModel, Profiles: []protocol.RoleProfile{roleA}},
			wantOK: false,
		},
		{
			name:   "team execution with no team and no roles invalid",
			roles:  protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam},
			wantOK: false,
		},
		{
			name:   "team execution with no team and two roles invalid",
			roles:  protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Profiles: []protocol.RoleProfile{roleA, roleB}},
			wantOK: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			role, ok := BotRecipientRoster(assoc, tc.roles)
			if ok != tc.wantOK {
				t.Fatalf("BotRecipientRoster() ok = %v, want %v (role=%+v)", ok, tc.wantOK, role)
			}
			if tc.wantRole == nil && role != nil {
				t.Fatalf("BotRecipientRoster() role = %+v, want nil", role)
			}
			if tc.wantRole != nil && (role == nil || role.ID != *tc.wantRole) {
				t.Fatalf("BotRecipientRoster() role = %+v, want %s", role, *tc.wantRole)
			}
		})
	}
}

func TestProjectLeadApprovalBoardScopeAndDiscussionAllowedCustomTool(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		ctx = WithUser(ctx, owner)
		leadProject, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		otherProject, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}

		draft := protocol.DefaultConversationStart()
		draft.Config = &base.Config
		draft.Execution = protocol.ConversationExecutionModel
		draft.Association = &protocol.ConversationAssociation{
			Namespace: "sailry-code",
			Kind:      protocol.ProjectLeadAssociationKind,
			ID:        "project:" + leadProject.ID.String(),
		}
		draft.Message.Text = "Lead this project"
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		turn := out.Data.(protocol.QueuedTurn)
		// Mark turn running so BeginApproval / PrepareProjectTaskApproval / AuthorizeProjectTaskBoard accept it.
		run, err := ReadAgentRun(ctx, db, turn.ID)
		if err != nil {
			return err
		}
		run.Status = protocol.ConversationStatusRunning
		runBody, err := encode(run)
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "UPDATE agent_runs SET body=?2 WHERE turn=?1", turn.ID.String(), runBody); err != nil {
			return err
		}

		// AuthorizeProjectTaskBoard allows leadProject and rejects otherProject.
		if _, err := AuthorizeProjectTaskBoard(ctx, db, turn.Session, turn.ID, leadProject.ID, nil, false); err != nil {
			return fmt.Errorf("AuthorizeProjectTaskBoard rejected lead project: %w", err)
		}
		if _, err := AuthorizeProjectTaskBoard(ctx, db, turn.Session, turn.ID, otherProject.ID, nil, false); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("AuthorizeProjectTaskBoard allowed foreign project: %v", err)
		}

		// PrepareProjectTaskApproval allows leadProject and rejects otherProject.
		startLead := protocol.StartProjectTaskInput{Project: leadProject.ID, Message: "Work on lead project"}
		if _, _, err := projectTaskFixtureApproval(ctx, db, turn.Session, turn.ID, startLead, "call-lead", now); err != nil {
			return fmt.Errorf("PrepareProjectTaskApproval rejected lead project: %w", err)
		}
		startOther := protocol.StartProjectTaskInput{Project: otherProject.ID, Message: "Work on other project"}
		if _, _, err := projectTaskFixtureApproval(ctx, db, turn.Session, turn.ID, startOther, "call-other", now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("PrepareProjectTaskApproval allowed foreign project: %v", err)
		}

		// BeginApproval permits native DiscussionAllowed custom tools (one-time) and rejects non-opted-in or plugin-owned ones.
		appendCall := func(callID, name string) (canonical.ToolIdentity, error) {
			args := json.RawMessage(`{}`)
			call := canonical.ToolRequest{ID: callID, Name: name, Arguments: args}
			rec := canonical.NewRecord(turn.ID, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
			rec.Provenance.Author = "assistant"
			if _, _, err := AppendCanonical(ctx, db, turn.Session, rec); err != nil {
				return canonical.ToolIdentity{}, err
			}
			return canonical.ToolIdentity{ID: &callID, Name: name, Arguments: args}, nil
		}

		allowedID, err := appendCall("custom-ok", "post_lead_brief")
		if err != nil {
			return err
		}
		approval, _, err := BeginApproval(ctx, db, turn.ID, allowedID, &ApprovalBinding{Tool: "post_lead_brief", DiscussionAllowed: true}, now)
		if err != nil || approval.State != protocol.ConversationApprovalStatePending || approval.CanRemember {
			return fmt.Errorf("BeginApproval rejected DiscussionAllowed native custom tool: approval=%+v err=%v", approval, err)
		}

		blockedID, err := appendCall("custom-no", "ordinary_custom")
		if err != nil {
			return err
		}
		if _, _, err := BeginApproval(ctx, db, turn.ID, blockedID, &ApprovalBinding{Tool: "ordinary_custom"}, now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("BeginApproval allowed non-DiscussionAllowed custom tool: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
