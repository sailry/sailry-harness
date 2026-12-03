package store

import (
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLegacyGroupChatEnforcesScopedProjectTasksAtNode(t *testing.T) {
	t.Parallel()
	t.Run("generic group", func(t *testing.T) {
		checkLegacyDiscussionPolicy(t, protocol.ConversationAssociation{Namespace: "fixture", Kind: protocol.GroupChatAssociationKind, ID: "legacy"}, protocol.WorkModeFlagship)
	})
	t.Run("Sailry Bot named group", func(t *testing.T) {
		checkLegacyDiscussionPolicy(t, protocol.ConversationAssociation{Namespace: "example-product", Kind: protocol.NamedGroupChatAssociationKind,
			ID: "group:00112233445566778899aabbccddeeff", Members: &protocol.GroupChatMembers{}}, protocol.WorkModeCode)
	})
	t.Run("Sailry Bot legacy direct association", func(t *testing.T) {
		checkLegacyDiscussionPolicy(t, protocol.ConversationAssociation{Namespace: "example-product", Kind: "assistant", ID: "sailry"}, protocol.WorkModeCode)
	})
}

func checkLegacyDiscussionPolicy(t *testing.T, association protocol.ConversationAssociation, mode protocol.WorkMode) {
	t.Helper()
	storage, node, session, turn, now := agentHistoryFixture(t, protocol.WorkModeFlagship)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// A legacy group may already have a permissive config and a claimed
		// approval. Neither can authorize a shell once discussion policy applies.
		config := session.Config
		config.Permission = protocol.PermissionFull
		body, err := encode(config)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "UPDATE session_revisions SET config=?2 WHERE session=?1", session.ID.String(), body); err != nil {
			return err
		}
		const tool = "run_command"
		operation := protocol.ToolOperationRunCommand
		begin := func(id string) (protocol.ConversationApproval, error) {
			call := canonical.ToolRequest{ID: id, Name: tool, Arguments: []byte(`{"command":"echo fixture"}`)}
			record := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
			record.Provenance.Author = "assistant"
			if _, _, err := AppendCanonical(ctx, db, session.ID, record); err != nil {
				return protocol.ConversationApproval{}, err
			}
			value, _, err := BeginApproval(ctx, db, turn, canonical.ToolIdentity{ID: &id, Name: tool, Arguments: call.Arguments}, &ApprovalBinding{Tool: tool, Operation: &operation}, now)
			return value, err
		}
		old, err := begin("old-call")
		if err != nil || old.State != protocol.ConversationApprovalStateApproved {
			return fmt.Errorf("expected pre-policy Full approval: %+v, %v", old, err)
		}
		var id string
		if err = db.QueryRowContext(ctx, "UPDATE agent_approvals SET claimed=1 WHERE id=?1 RETURNING request", old.ID.String()).Scan(&id); err != nil {
			return err
		}
		if err = insertSessionAssociation(ctx, db, session.ID, association); err != nil {
			return err
		}
		capture, err := readTurnCapture(ctx, db, turn)
		if err != nil || capture.Config.Permission != protocol.PermissionAsk || capture.Config.Mode != mode || len(capture.Plugins) != 0 {
			return fmt.Errorf("legacy turn retained unrestricted settings: %+v, %v", capture, err)
		}
		if _, err = queueFixtureCommand(ctx, db, storage, node, "set_session_config", &protocol.CommandSetSessionConfigPayload{Session: session.ID, ExpectedRevision: session.Revision, Config: config}, now); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("native command raised group permission: %v", err)
		}
		if _, err = begin("new-call"); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("group turn acquired a workspace approval: %v", err)
		}
		command := protocol.DefaultCommandRunCommandPayload()
		command.Turn, command.Command = turn, "echo fixture"
		request := protocol.NewRequest(node, protocol.Command{Kind: tool, Data: &command})
		if request.ID, err = protocol.ParseRequestID(id); err != nil {
			return err
		}
		if err = ApprovedWorkspaceRequest(ctx, db, turn, old.ID, request); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("legacy group reused a claimed approval: %v", err)
		}
		request.Plugin = &protocol.PluginContext{Turn: &turn, Session: &session.ID, Worktree: &session.Worktree, Surface: protocol.PluginDesktopSurface{Kind: "workspace"}}
		if _, err = AuthorizePluginRequest(ctx, db, node, node, request, nil); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("native scoped plugin request escaped group policy: %v", err)
		}
		if _, _, err = DelegateAgent(ctx, db, node, turn, canonical.ToolIdentity{Name: "spawn_agent"}, nil, true, now); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("group turn acquired a delegated child: %v", err)
		}
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		project, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		ownerCtx := WithUser(ctx, owner)
		draft := protocol.StartProjectTaskInput{Project: project.ID, Message: "Review this project"}
		approval, requestID, err := projectTaskFixtureApproval(ownerCtx, db, session.ID, turn, draft, "project-call", now)
		if err != nil {
			return err
		}
		progress, _, err := StartProjectTask(ownerCtx, db, node, storage.Profile, session.ID, turn, approval, requestID, draft)
		if err != nil || progress.Session == session.ID || progress.Project != project.ID {
			return fmt.Errorf("approved task did not start independently: %+v, %v", progress, err)
		}
		task, err := ReadSession(ctx, db, progress.Session)
		if err != nil || task.Association != nil || task.Delegation != nil || task.Config.Permission != protocol.PermissionAsk {
			return fmt.Errorf("project task inherited the group scope or escalated permissions: %+v, %v", task, err)
		}
		taskCapture, err := readTurnCapture(ctx, db, progress.Turn)
		if err != nil || taskCapture.Config.Mode != protocol.WorkModeFlagship || !DelegationAvailable(task, taskCapture) {
			return fmt.Errorf("project task lost its own delegation capabilities: %+v, %v", taskCapture, err)
		}
		var unchanged string
		if err := db.QueryRowContext(ctx, `SELECT json_extract(config,'$.permission') FROM session_revisions WHERE session=?1 AND revision=?2`,
			session.ID.String(), session.Revision).Scan(&unchanged); err != nil || unchanged != string(protocol.PermissionFull) {
			return fmt.Errorf("discussion policy rewrote historical settings: %q, %v", unchanged, err)
		}
		status, err := ReadProjectTask(ownerCtx, db, session.ID, turn, task.ID)
		if err != nil || status.Turn != progress.Turn {
			return fmt.Errorf("group could not check its task: %+v, %v", status, err)
		}
		if association.IsSailryBotDiscussion() {
			if _, _, err = FinishTurn(ctx, db, turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
				return err
			}
			history, err := readTurnCapture(ctx, db, turn)
			if err != nil || history.Config.Mode != protocol.WorkModeFlagship || history.Config.Permission != protocol.PermissionFull {
				return fmt.Errorf("finished turn lost its original capture: %+v, %v", history, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestNamedGroupChatStartRejectsInvalidMembers(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var team protocol.TeamProfile
	var role protocol.RoleProfile
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		team, role, err = putGroupRecipient(ctx, db, "review", base.Config)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	valid := &protocol.GroupChatMembers{Teams: []protocol.TeamID{team.ID}, Roles: []protocol.RoleID{role.ID}}
	invalidRequest := protocol.ErrorCodeInvalidRequest
	for _, tc := range []struct {
		name    string
		members *protocol.GroupChatMembers
		change  func(*protocol.ConversationStart)
		code    protocol.ErrorCode
	}{
		{name: "no list", code: invalidRequest},
		{name: "duplicate team", members: &protocol.GroupChatMembers{Teams: []protocol.TeamID{team.ID, team.ID}}, code: invalidRequest},
		{name: "duplicate role", members: &protocol.GroupChatMembers{Roles: []protocol.RoleID{role.ID, role.ID}}, code: invalidRequest},
		{name: "zero team", members: &protocol.GroupChatMembers{Teams: []protocol.TeamID{{}}}, code: invalidRequest},
		{name: "zero role", members: &protocol.GroupChatMembers{Roles: []protocol.RoleID{{}}}, code: invalidRequest},
		{name: "missing team", members: &protocol.GroupChatMembers{Teams: []protocol.TeamID{protocol.NewTeamID()}}, code: protocol.ErrorCodeNotFound},
		{name: "missing role", members: &protocol.GroupChatMembers{Roles: []protocol.RoleID{protocol.NewRoleID()}}, code: protocol.ErrorCodeNotFound},
		{name: "member list cannot overwrite an open group", members: valid, change: func(d *protocol.ConversationStart) { d.Association.Kind = protocol.GroupChatAssociationKind }, code: invalidRequest},
		{name: "not a group", members: valid, change: func(d *protocol.ConversationStart) { d.Association.Kind = "ticket" }, code: invalidRequest},
		{name: "group name and members alone", members: valid, change: func(d *protocol.ConversationStart) { d.Message.Text = "" }, code: invalidRequest},
		{name: "team outside the list", members: &protocol.GroupChatMembers{}, change: func(d *protocol.ConversationStart) {
			d.Message = groupRecipientInput("team", team.Name, protocol.TeamReference{ID: team.ID, Revision: team.Revision})
		}, code: protocol.ErrorCodePermissionDenied},
		{name: "standalone role is not implied by its team", members: &protocol.GroupChatMembers{Teams: []protocol.TeamID{team.ID}}, change: func(d *protocol.ConversationStart) {
			d.Message = groupRecipientInput("agent", role.Name, protocol.RoleReference{ID: role.ID, Revision: role.Revision})
		}, code: protocol.ErrorCodePermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := groupChatDraft(base.Config)
			draft.Association.Kind, draft.Association.Members = protocol.NamedGroupChatAssociationKind, tc.members
			draft.Title, draft.Message.Text = "Review", "Start the discussion"
			if tc.change != nil {
				tc.change(&draft)
			}
			before := schemaInteger(t, storage.Node, "SELECT count(*) FROM sessions")
			turns := schemaInteger(t, storage.Node, "SELECT count(*) FROM agent_runs")
			err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				_, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
				return err
			})
			if !providerFixtureFault(err, tc.code) {
				t.Fatalf("got %v, want %s", err, tc.code)
			}
			if after := schemaInteger(t, storage.Node, "SELECT count(*) FROM sessions"); after != before {
				t.Errorf("refused start created a session: %d -> %d", before, after)
			}
			if after := schemaInteger(t, storage.Node, "SELECT count(*) FROM agent_runs"); after != turns {
				t.Errorf("refused start created a run: %d -> %d", turns, after)
			}
		})
	}
}

func TestNamedGroupChatRoutesOnlyExplicitMembers(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		team, teamRole, err := putGroupRecipient(ctx, db, "review", base.Config)
		if err != nil {
			return err
		}
		otherTeam, standalone, err := putGroupRecipient(ctx, db, "research", base.Config)
		if err != nil {
			return err
		}
		draft := groupChatDraft(base.Config)
		draft.Association.Kind = protocol.NamedGroupChatAssociationKind
		draft.Association.Members = &protocol.GroupChatMembers{Teams: []protocol.TeamID{team.ID}, Roles: []protocol.RoleID{standalone.ID}}
		draft.Execution = protocol.ConversationExecutionTeam // The legacy wire default is not a group execution roster.
		draft.Title = "Sailry"
		draft.Message.Text = "@" + team.Name + " @" + standalone.Name
		command := func(kind string, payload any) (protocol.QueuedTurn, error) {
			out, err := queueFixtureCommand(ctx, db, storage, node, kind, payload, now)
			if err != nil {
				return protocol.QueuedTurn{}, err
			}
			return out.Data.(protocol.QueuedTurn), nil
		}
		openDraft := groupChatDraft(base.Config)
		openDraft.Message.Text = "Open group"
		openTurn, err := command("start_session", &openDraft)
		if err != nil {
			return err
		}
		first, err := command("start_session", &draft)
		if err != nil {
			return err
		}
		if first.Roles.Execution != protocol.ConversationExecutionModel || len(first.Roles.Profiles) != 0 || first.Roles.Team != nil {
			return fmt.Errorf("unaddressed start captured member work: %+v", first.Roles)
		}
		session, err := ReadSession(ctx, db, first.Session)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(session.Association, draft.Association) || session.Roles.Execution != protocol.ConversationExecutionModel {
			return fmt.Errorf("session lost its independent association: %+v", session)
		}
		all, err := ReadSessions(ctx, db)
		if err != nil || !slices.ContainsFunc(all, func(s protocol.Session) bool {
			return s.ID == session.ID && reflect.DeepEqual(s.Association, draft.Association)
		}) {
			return fmt.Errorf("session list lost group membership: %v", err)
		}
		second, err := command("start_session", &draft)
		if err != nil {
			return err
		}
		onlyIdentity := *draft.Association
		onlyIdentity.Members = nil
		page, err := ListAssociatedSessions(ctx, db, protocol.Request{Command: protocol.Command{Data: &protocol.CommandListAssociatedSessionsPayload{
			Association: onlyIdentity, Before: &second.Session, Limit: 1,
		}}})
		if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != first.Session || !reflect.DeepEqual(page.Sessions[0].Association, draft.Association) {
			return fmt.Errorf("association cursor incorrectly depended on members: %+v (%v)", page, err)
		}
		page, err = ListAssociatedSessions(ctx, db, protocol.Request{Command: protocol.Command{Data: &protocol.CommandListAssociatedSessionsPayload{
			Association: *openDraft.Association, Limit: 10,
		}}})
		if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != openTurn.Session {
			return fmt.Errorf("named group appeared in the open group history: %+v (%v)", page, err)
		}
		_, err = ListAssociatedSessions(ctx, db, protocol.Request{Command: protocol.Command{Data: &protocol.CommandListAssociatedSessionsPayload{
			Association: *openDraft.Association, Before: &second.Session, Limit: 1,
		}}})
		if !providerFixtureFault(err, protocol.ErrorCodeWrongTarget) {
			return fmt.Errorf("open group accepted a named group cursor: %v", err)
		}
		addressTeam := func(profile protocol.TeamProfile) protocol.ConversationInput {
			return groupRecipientInput("team", profile.Name, protocol.TeamReference{ID: profile.ID, Revision: profile.Revision})
		}
		addressRole := func(profile protocol.RoleProfile) protocol.ConversationInput {
			return groupRecipientInput("agent", profile.Name, protocol.RoleReference{ID: profile.ID, Revision: profile.Revision})
		}
		for _, message := range []protocol.ConversationInput{addressTeam(otherTeam), addressRole(teamRole)} {
			if _, err := TaskInputProvider(ctx, db, session, message); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
				return fmt.Errorf("provider preflight accepted a nonmember: %v", err)
			}
			if _, err := command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: message}); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
				return fmt.Errorf("submit accepted a nonmember: %v", err)
			}
			if _, err := command("queue_turn", &protocol.CommandQueueTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: message}); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
				return fmt.Errorf("queue accepted a nonmember: %v", err)
			}
		}
		teamTurn, err := command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: addressTeam(team)})
		if err != nil {
			return err
		}
		if teamTurn.Roles.Team == nil || teamTurn.Roles.Team.ID != team.ID || len(teamTurn.Roles.Profiles) != 1 || teamTurn.Roles.Profiles[0].ID != teamRole.ID {
			return fmt.Errorf("team turn lost its execution roster: %+v", teamTurn.Roles)
		}
		roleTurn, err := command("submit_task", &protocol.CommandSubmitTaskPayload{Session: session.ID, Message: addressRole(standalone)})
		if err != nil {
			return err
		}
		if roleTurn.Roles.Team != nil || len(roleTurn.Roles.Profiles) != 1 || roleTurn.Roles.Profiles[0].ID != standalone.ID ||
			roleTurn.Roles.ReplySpeaker != standalone.Name || DelegationAvailable(session, roleTurn) {
			return fmt.Errorf("standalone turn captured other members: %+v", roleTurn.Roles)
		}
		// Older Nodes that did not persist the list must not leave an open group
		// under a named association. The caller cannot supply a replacement list.
		if _, err := db.ExecContext(ctx, "UPDATE session_associations SET group_members=NULL WHERE session=?1", second.Session.String()); err != nil {
			return err
		}
		for _, message := range []protocol.ConversationInput{draft.Message, addressTeam(team)} {
			if _, err := command("submit_task", &protocol.CommandSubmitTaskPayload{Session: second.Session, Message: message}); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
				return fmt.Errorf("named group ran without its persisted list: %v", err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
