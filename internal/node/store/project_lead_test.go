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
		Namespace: "example-product",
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

func TestSilentNativeDiscussionPolicyAndRoster(t *testing.T) {
	t.Parallel()
	teamID := protocol.NewTeamID()
	roleID := protocol.NewRoleID()
	assoc := &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      "module_hidden",
		ID:        "team:" + teamID.String(),
	}
	nonSilent := protocol.Session{Association: assoc}
	if DiscussionOnly(nonSilent) {
		t.Fatal("non-silent custom association should not be DiscussionOnly")
	}
	silent := protocol.Session{Association: assoc, Config: protocol.SessionConfig{Silent: true}}
	if !DiscussionOnly(silent) {
		t.Fatal("silent native module association should be DiscussionOnly")
	}
	roles := protocol.RoleSnapshot{
		Execution: protocol.ConversationExecutionTeam,
		Team:      &protocol.TeamReference{ID: teamID, Revision: 1},
		Profiles:  []protocol.RoleProfile{{ID: roleID, Revision: 1, Key: "lead", Name: "Lead"}},
	}
	if role, ok := BotRecipientRosterFor(assoc, true, roles); !ok || role != nil {
		t.Fatalf("BotRecipientRosterFor(silent=true) = (%+v, %v), want (nil, true)", role, ok)
	}
	roleAssoc := &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      "module_hidden",
		ID:        "role:" + roleID.String(),
	}
	singleRole := protocol.RoleSnapshot{
		Execution: protocol.ConversationExecutionTeam,
		Profiles:  []protocol.RoleProfile{{ID: roleID, Revision: 1, Key: "lead", Name: "Lead"}},
	}
	if role, ok := BotRecipientRosterFor(roleAssoc, true, singleRole); !ok || role == nil || role.ID != roleID {
		t.Fatalf("BotRecipientRosterFor(role, silent=true) = (%+v, %v), want (%s, true)", role, ok, roleID)
	}

	docAssoc := &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      "module_hidden",
		ID:        "document",
	}
	modelRoles := protocol.RoleSnapshot{Execution: protocol.ConversationExecutionModel}
	if role, ok := BotRecipientRosterFor(docAssoc, true, modelRoles); !ok || role != nil {
		t.Fatalf("BotRecipientRosterFor(document, model) = (%+v, %v), want (nil, true)", role, ok)
	}
	if _, ok := BotRecipientRosterFor(docAssoc, true, protocol.RoleSnapshot{
		Execution: protocol.ConversationExecutionModel,
		Profiles:  []protocol.RoleProfile{{ID: roleID, Revision: 1, Key: "lead", Name: "Lead"}},
	}); ok {
		t.Fatal("model execution with non-empty profiles should be rejected")
	}
	readOnlyRole := protocol.RoleSnapshot{
		Execution: protocol.ConversationExecutionTeam,
		Profiles:  []protocol.RoleProfile{{ID: roleID, Revision: 1, Key: "reviewer", Name: "Reviewer", ReadOnly: true}},
	}
	if role, ok := BotRecipientRosterFor(docAssoc, true, readOnlyRole); !ok || role == nil || role.ID != roleID {
		t.Fatalf("BotRecipientRosterFor(document, single-role) = (%+v, %v), want (%s, true)", role, ok, roleID)
	}
	if gotCfg := botTurnConfig(protocol.SessionConfig{Silent: true, Mode: protocol.WorkModeCode}, docAssoc, readOnlyRole); gotCfg.Mode != protocol.WorkModePlan {
		t.Fatalf("botTurnConfig(document, readOnly single-role).Mode = %q, want %q", gotCfg.Mode, protocol.WorkModePlan)
	}
	if gotCfg := botTurnConfig(protocol.SessionConfig{Silent: true, Mode: protocol.WorkModePlan}, docAssoc, singleRole); gotCfg.Mode != protocol.WorkModeCode {
		t.Fatalf("botTurnConfig(document, writable single-role).Mode = %q, want %q", gotCfg.Mode, protocol.WorkModeCode)
	}
	teamReadOnlySpeaker := protocol.RoleSnapshot{
		Execution:    protocol.ConversationExecutionTeam,
		Team:         &protocol.TeamReference{ID: teamID, Revision: 1},
		Profiles:     []protocol.RoleProfile{{ID: roleID, Revision: 1, Key: "reviewer", Name: "Reviewer", ReadOnly: true}},
		ReplySpeaker: "Reviewer",
	}
	if role, ok := BotRecipientRosterFor(docAssoc, true, teamReadOnlySpeaker); !ok || role != nil {
		t.Fatalf("BotRecipientRosterFor(document, team) = (%+v, %v), want (nil, true)", role, ok)
	}
	if gotCfg := botTurnConfig(protocol.SessionConfig{Silent: true, Mode: protocol.WorkModeCode}, docAssoc, teamReadOnlySpeaker); gotCfg.Mode != protocol.WorkModePlan {
		t.Fatalf("botTurnConfig(document, team readOnly speaker).Mode = %q, want %q", gotCfg.Mode, protocol.WorkModePlan)
	}

	// Persisted discussionScope SQL must honor a.channel IS NOT NULL identically to Session.IsSailryBotDiscussion().
	storage, node, base, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		silentCfg := base.Config
		silentCfg.Silent = true
		outPlain, _, err := createSession(ctx, db, node, storage.Profile, protocol.CommandCreateSessionPayload{Config: &silentCfg}, modelRoles)
		if err != nil {
			return err
		}
		plainSess := outPlain.Data.(protocol.Session)
		if err := insertSessionAssociation(ctx, db, plainSess.ID, *docAssoc); err != nil {
			return err
		}
		plainLoaded, err := ReadSession(ctx, db, plainSess.ID)
		if err != nil {
			return err
		}
		isDiscPlain, err := IsDiscussionSession(ctx, db, plainSess.ID)
		if err != nil || !isDiscPlain || isDiscPlain != plainLoaded.IsSailryBotDiscussion() {
			t.Fatalf("IsDiscussionSession(silent without channel) = %v (err %v), Session = %v", isDiscPlain, err, plainLoaded.IsSailryBotDiscussion())
		}

		channelAssoc := *docAssoc
		channelAssoc.Channel = &protocol.ExternalRef{Provider: "feishu", Kind: "chat", ID: "oc_123"}
		outChan, _, err := createSession(ctx, db, node, storage.Profile, protocol.CommandCreateSessionPayload{Config: &silentCfg}, modelRoles)
		if err != nil {
			return err
		}
		chanSess := outChan.Data.(protocol.Session)
		if err := insertSessionAssociation(ctx, db, chanSess.ID, channelAssoc); err != nil {
			return err
		}
		chanLoaded, err := ReadSession(ctx, db, chanSess.ID)
		if err != nil {
			return err
		}
		isDiscChan, err := IsDiscussionSession(ctx, db, chanSess.ID)
		if err != nil || isDiscChan || isDiscChan != chanLoaded.IsSailryBotDiscussion() {
			t.Fatalf("IsDiscussionSession(silent with channel) = %v (err %v), Session = %v", isDiscChan, err, chanLoaded.IsSailryBotDiscussion())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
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
			Namespace: "example-product",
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
