package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func groupChatDraft(config protocol.SessionConfig) protocol.ConversationStart {
	draft := protocol.DefaultConversationStart()
	draft.Config, draft.Execution = &config, protocol.ConversationExecutionModel
	draft.Association = &protocol.ConversationAssociation{Namespace: "native", Kind: protocol.GroupChatAssociationKind, ID: "group"}
	return draft
}

func groupRecipientInput(kind, name string, target any) protocol.ConversationInput {
	return protocol.ConversationInput{Text: "Address " + name, References: []protocol.ConversationReference{{
		Label: "@" + name, Target: protocol.ConversationReferenceTarget{Kind: kind, Data: target},
	}}}
}

func putGroupRecipient(ctx context.Context, db *sql.Conn, name string, config protocol.SessionConfig) (protocol.TeamProfile, protocol.RoleProfile, error) {
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), name+"_member", name+" member"
	role.Model = &protocol.RoleModel{Provider: config.Provider, Model: config.Model}
	role, err := putRole(ctx, db, role, 0)
	if err != nil {
		return protocol.TeamProfile{}, role, err
	}
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), name, name
	team.Model, team.Members, team.Instructions = role.Model, []protocol.RoleID{role.ID}, name+" lead instructions"
	team, err = putTeam(ctx, db, team, 0)
	return team, role, err
}

func TestGroupChatTeamRecipientsAreFrozenPerTurn(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		defaults, err := encode(base.Config)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "INSERT INTO defaults(singleton,revision,config) VALUES(1,1,?1)", defaults); err != nil {
			return err
		}
		provider, err := readProviderConfiguration(ctx, db, base.Config.Provider)
		if err != nil {
			return err
		}
		makeTeam := func(name string) (protocol.TeamProfile, protocol.RoleProfile, error) {
			lead := *provider.Provider
			lead.ID, lead.Name, lead.DefaultModel = protocol.NewProviderID(), name, name+"-model"
			model := lead.Models[0]
			model.ID = lead.DefaultModel
			lead.Models = []protocol.ConversationModel{model}
			saved := providerConfiguration{ID: lead.ID, Provider: &lead, Listed: true, Authorizations: map[protocol.CredentialID]providerAuthorization{}}
			body, err := encode(saved)
			if err != nil {
				return protocol.TeamProfile{}, protocol.RoleProfile{}, err
			}
			if _, err = db.ExecContext(ctx, "INSERT INTO providers(id,body) VALUES(?1,?2)", lead.ID.String(), body); err != nil {
				return protocol.TeamProfile{}, protocol.RoleProfile{}, err
			}
			return putGroupRecipient(ctx, db, name, protocol.SessionConfig{Provider: lead.ID, Model: model.ID})
		}
		first, firstRole, err := makeTeam("alpha")
		if err != nil {
			return err
		}
		second, secondRole, err := makeTeam("beta")
		if err != nil {
			return err
		}
		draft := groupChatDraft(base.Config)
		draft.Config = nil // A solo draft inherits, but does not modify, the Node defaults.
		draft.Message = groupRecipientInput("team", first.Name, protocol.TeamReference{ID: first.ID, Revision: first.Revision})
		if provider, err := StartSessionProvider(ctx, db, draft); err != nil || provider != first.Model.Provider {
			return fmt.Errorf("draft login preflight did not select its team lead: %v (%v)", provider, err)
		}
		started, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		firstTurn := started.Data.(protocol.QueuedTurn)
		before, err := ReadSession(ctx, db, firstTurn.Session)
		if err != nil || !before.Association.IsGroupChat() || before.Roles.Execution != protocol.ConversationExecutionModel || !reflect.DeepEqual(before.Config, base.Config) {
			return fmt.Errorf("draft did not retain a solo group session: %+v (%v)", before, err)
		}
		revision := before.Revision
		submit := func(message protocol.ConversationInput) (protocol.QueuedTurn, error) {
			out, err := queueFixtureCommand(ctx, db, storage, node, "submit_task", &protocol.CommandSubmitTaskPayload{Session: before.ID, ExpectedRevision: &revision, Message: message}, now)
			if err != nil {
				return protocol.QueuedTurn{}, err
			}
			return out.Data.(protocol.QueuedTurn), nil
		}
		secondInput := groupRecipientInput("team", second.Name, &protocol.TeamReference{ID: second.ID, Revision: second.Revision})
		if provider, err := TaskInputProvider(ctx, db, before, secondInput); err != nil || provider != second.Model.Provider {
			return fmt.Errorf("task login preflight did not select its team lead: %v (%v)", provider, err)
		}
		secondTurn, err := submit(secondInput)
		if err != nil {
			return err
		}
		roleInput := groupRecipientInput("agent", secondRole.Name, protocol.RoleReference{ID: secondRole.ID, Revision: secondRole.Revision})
		if provider, err := TaskInputProvider(ctx, db, before, roleInput); err != nil || provider != secondRole.Model.Provider {
			return fmt.Errorf("task login preflight did not select its role provider: %v (%v)", provider, err)
		}
		if provider, err := TaskInputProvider(ctx, db, base, roleInput); err != nil || provider != base.Config.Provider {
			return fmt.Errorf("ordinary session preflight changed to the delegate's model: %v (%v)", provider, err)
		}
		roleDraft := groupChatDraft(base.Config)
		roleDraft.Message = roleInput
		if provider, err := StartSessionProvider(ctx, db, roleDraft); err != nil || provider != secondRole.Model.Provider {
			return fmt.Errorf("draft login preflight did not select its role provider: %v (%v)", provider, err)
		}
		roleTurn, err := submit(roleInput)
		if err != nil {
			return err
		}
		defaultTurn, err := submit(protocol.ConversationInput{Text: "Use the group defaults"})
		if err != nil {
			return err
		}
		updated := first
		updated.Instructions = "Changed after admission"
		if _, err = putTeam(ctx, db, updated, first.Revision); err != nil {
			return err
		}
		if _, err = submit(draft.Message); !providerFixtureFault(err, protocol.ErrorCodeRevisionConflict) {
			return fmt.Errorf("stale team recipient: %v", err)
		}
		for _, expected := range []struct {
			turn protocol.QueuedTurn
			team protocol.TeamProfile
			role protocol.RoleProfile
		}{{firstTurn, first, firstRole}, {secondTurn, second, secondRole}, {turn: roleTurn, role: secondRole}, {turn: defaultTurn}} {
			inv, _, err := ClaimNext(ctx, db, now)
			if err != nil || inv == nil || inv.Run.Turn != expected.turn.ID {
				return fmt.Errorf("did not claim %v: %v", expected.turn.ID, err)
			}
			if expected.team.Model != nil {
				roles := inv.Turn.Roles
				if inv.Provider == nil || inv.Provider.ID != expected.team.Model.Provider || inv.Session.Config.Model != expected.team.Model.Model ||
					inv.Turn.Config.Model != expected.team.Model.Model || roles.Instructions != expected.team.Instructions ||
					roles.Team == nil || *roles.Team != (protocol.TeamReference{ID: expected.team.ID, Revision: expected.team.Revision}) ||
					len(roles.Profiles) != 1 || roles.Profiles[0].ID != expected.role.ID {
					return fmt.Errorf("invocation lost its team lead or roster: %+v", inv.Turn)
				}
			} else if expected.role.Model != nil {
				if inv.Provider == nil || inv.Provider.ID != expected.role.Model.Provider || inv.Turn.Config.Model != expected.role.Model.Model ||
					inv.Turn.Roles.ReplySpeaker != expected.role.Name || DelegationAvailable(inv.Session, inv.Turn) {
					return fmt.Errorf("invocation lost its scoped role model or speaker: %+v", inv.Turn)
				}
			} else if !reflect.DeepEqual(inv.Turn.Config, before.Config) || !reflect.DeepEqual(inv.Turn.Roles, before.Roles) {
				return fmt.Errorf("unaddressed invocation inherited a team: %+v", inv.Turn)
			}
			if err = queueFixtureInput(ctx, db, before.ID, inv.Run.Turn, now); err != nil {
				return err
			}
			if _, _, err = FinishTurn(ctx, db, inv.Run.Turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
				return err
			}
		}
		after, err := ReadSession(ctx, db, before.ID)
		if err != nil || after.Revision != before.Revision || after.Project != nil || !reflect.DeepEqual(after.Config, before.Config) || !reflect.DeepEqual(after.Roles, before.Roles) {
			return fmt.Errorf("recipient changed group defaults: %+v (%v)", after, err)
		}
		current, err := ReadDefaults(ctx, db)
		if err != nil || current.Revision != 1 || current.Config == nil || !reflect.DeepEqual(*current.Config, base.Config) {
			return fmt.Errorf("recipient changed Node defaults: %+v (%v)", current, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGroupChatRecipientRejectionsLeaveNoTaskState(t *testing.T) {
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
	teamRef := groupRecipientInput("team", team.Name, &protocol.TeamReference{ID: team.ID, Revision: team.Revision})
	roleRef := groupRecipientInput("agent", role.Name, &protocol.RoleReference{ID: role.ID, Revision: role.Revision})
	otherRole := groupRecipientInput("agent", "other", &protocol.RoleReference{ID: protocol.NewRoleID(), Revision: 1})
	plugin := &protocol.PluginContext{Surface: protocol.PluginDesktopSurface{Kind: "workspace"}}
	for _, tc := range []struct {
		name   string
		input  protocol.ConversationInput
		draft  func(*protocol.ConversationStart)
		plugin *protocol.PluginContext
		code   protocol.ErrorCode
		fault  string
	}{
		{name: "unmarked chat", input: teamRef, draft: func(draft *protocol.ConversationStart) { draft.Association = nil }, code: protocol.ErrorCodePermissionDenied},
		{name: "unmarked role outside roster", input: roleRef, draft: func(draft *protocol.ConversationStart) { draft.Association = nil }, code: protocol.ErrorCodeInvalidRequest},
		{name: "plugin group", input: teamRef, plugin: plugin, code: protocol.ErrorCodePermissionDenied},
		{name: "stale team", input: groupRecipientInput("team", team.Name, &protocol.TeamReference{ID: team.ID, Revision: team.Revision + 1}), code: protocol.ErrorCodeRevisionConflict},
		{name: "unknown team", input: groupRecipientInput("team", team.Name, &protocol.TeamReference{ID: protocol.NewTeamID(), Revision: 1}), code: protocol.ErrorCodeNotFound},
		{name: "stale scoped role", input: groupRecipientInput("agent", role.Name, &protocol.RoleReference{ID: role.ID, Revision: role.Revision + 1}), code: protocol.ErrorCodeRevisionConflict},
		{name: "two agents keep the roster fault", input: protocol.ConversationInput{References: []protocol.ConversationReference{roleRef.References[0], otherRole.References[0]}}, draft: func(draft *protocol.ConversationStart) { draft.Association = nil }, code: protocol.ErrorCodeInvalidRequest, fault: "select one role from the frozen session roster"},
		{name: "mixed recipients", input: protocol.ConversationInput{References: []protocol.ConversationReference{roleRef.References[0], teamRef.References[0]}}, code: protocol.ErrorCodeInvalidRequest},
		{name: "missing attachment after capture", input: protocol.ConversationInput{References: teamRef.References, Attachments: []protocol.AttachmentID{protocol.NewAttachmentID()}}, code: protocol.ErrorCodeNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := groupChatDraft(base.Config)
			if tc.draft != nil {
				tc.draft(&draft)
			}
			draft.Message = tc.input
			request := protocol.NewRequest(node, protocol.Command{Kind: "start_session", Data: &draft})
			request.Plugin = tc.plugin
			counts := []string{"worktrees", "sessions", "session_revisions", "session_associations", "turns", "turn_attachments", "agent_runs", "agent_queues", "agent_pending"}
			before := make([]int64, len(counts))
			for i, table := range counts {
				before[i] = schemaInteger(t, storage.Node, "SELECT count(*) FROM "+table)
			}
			err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				body, err := encode(request)
				if err != nil {
					return err
				}
				if _, err = db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'admitted')", node[:], request.ID.String(), body); err != nil {
					return err
				}
				_, _, err = ExecuteAgentCommand(ctx, db, node, storage.Profile, node, request, now)
				return err
			})
			failure, ok := errors.AsType[*protocol.Fault](err)
			if !ok || failure.Code != tc.code {
				t.Fatalf("got %v, want %v", err, tc.code)
			}
			if tc.fault != "" && failure.Message != tc.fault {
				t.Fatalf("got %q, want %q", failure.Message, tc.fault)
			}
			for i, table := range counts {
				if after := schemaInteger(t, storage.Node, "SELECT count(*) FROM "+table); after != before[i] {
					t.Errorf("failed request changed %s: %d -> %d", table, before[i], after)
				}
			}
		})
	}
}

func TestGroupChatRecipientsCannotJoinRunningTurn(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		team, role, err := putGroupRecipient(ctx, db, "review", base.Config)
		if err != nil {
			return err
		}
		teamRef := groupRecipientInput("team", team.Name, &protocol.TeamReference{ID: team.ID, Revision: team.Revision})
		roleRef := groupRecipientInput("agent", role.Name, &protocol.RoleReference{ID: role.ID, Revision: role.Revision})
		command := func(kind string, data any) (protocol.Output, error) {
			return queueFixtureCommand(ctx, db, storage, node, kind, data, now)
		}
		draft := groupChatDraft(base.Config)
		draft.Message.Text = "Start a group turn"
		out, err := command("start_session", &draft)
		if err != nil {
			return err
		}
		first := out.Data.(protocol.QueuedTurn)
		out, err = command("queue_turn", &protocol.CommandQueueTurnPayload{Session: first.Session, ExpectedRevision: first.Revision, Message: teamRef})
		if err != nil {
			return err
		}
		waiting := out.Data.(protocol.QueuedTurn)
		inv, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv == nil || inv.Run.Turn != first.ID {
			return fmt.Errorf("group turn was not running: %v", err)
		}
		queue, err := ReadQueue(ctx, db, first.Session)
		if err != nil {
			return err
		}
		for _, input := range []protocol.ConversationInput{teamRef, roleRef} {
			if _, err = command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: first.ID, ExpectedRevision: first.Revision, Message: input}); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
				return fmt.Errorf("addressed guidance: %v", err)
			}
		}
		queued, err := readQueuedMessage(ctx, db, waiting.ID)
		if err != nil {
			return err
		}
		if _, err = command("guide_queued_turn", &protocol.CommandGuideQueuedTurnPayload{Turn: waiting.ID, Recipient: first.ID, ExpectedRevision: queued.Revision}); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("promoted addressed guidance: %v", err)
		}
		if _, err = command("edit_queued_turn", &protocol.CommandEditQueuedTurnPayload{Turn: waiting.ID, ExpectedRevision: queued.Revision, Message: roleRef}); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("changed queued recipient: %v", err)
		}
		after, err := ReadQueue(ctx, db, first.Session)
		if err != nil || !reflect.DeepEqual(queue, after) {
			return fmt.Errorf("refused commands changed the queue: %+v (%v)", after, err)
		}
		for _, input := range []protocol.ConversationInput{teamRef, roleRef} {
			out, err := command("queue_turn", &protocol.CommandQueueTurnPayload{Session: first.Session, ExpectedRevision: first.Revision, Message: input, AutoStart: true})
			if err != nil {
				return err
			}
			replied := out.Data.(protocol.QueuedTurn)
			if replied.ID == first.ID || "@"+replied.Roles.ReplySpeaker != input.References[0].Label {
				return fmt.Errorf("addressed queue lost its independent speaker: %+v", replied)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSingleRoleSessionRefreshesUpdatedRoleModel(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owned := WithUser(ctx, owner)
		project, err := projectTaskFixtureProject(t, owned, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		altProvider, altModel, err := addFixtureProviderModel(ctx, db, base.Config, "gemini-alt")
		if err != nil {
			return err
		}
		overrideProvider, overrideModel, err := addFixtureProviderModel(ctx, db, base.Config, "explicit-override")
		if err != nil {
			return err
		}
		role := protocol.DefaultRoleProfile()
		role.ID, role.Key, role.Name = protocol.NewRoleID(), "frontend", "Frontend"
		role.Model = &protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}
		role, err = putRole(owned, db, role, 0)
		if err != nil {
			return err
		}

		// Start a single-role project session bound to role v1.
		draft := protocol.DefaultConversationStart()
		draft.Project = &project.ID
		draft.Execution = protocol.ConversationExecutionTeam
		draft.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
		draft.Config = &base.Config
		draft.Message = protocol.ConversationInput{Text: "initial task"}
		startedOut, err := queueFixtureCommand(owned, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		firstTurn := startedOut.Data.(protocol.QueuedTurn)
		if firstTurn.Config.Provider != base.Config.Provider || firstTurn.Config.Model != base.Config.Model {
			return fmt.Errorf("initial turn config = %s/%s, want %s/%s", firstTurn.Config.Provider, firstTurn.Config.Model, base.Config.Provider, base.Config.Model)
		}
		session, err := ReadSession(owned, db, firstTurn.Session)
		if err != nil {
			return err
		}

		// Switch the Role's catalog model to altProvider/altModel (v2).
		role.Model = &protocol.RoleModel{Provider: altProvider, Model: altModel}
		role, err = putRole(owned, db, role, role.Revision)
		if err != nil {
			return err
		}

		// Already-admitted first turn must retain its frozen v1 model.
		firstFrozen, err := readTurnCapture(owned, db, firstTurn.ID)
		if err != nil {
			return err
		}
		if firstFrozen.Config.Model != base.Config.Model {
			return fmt.Errorf("already-admitted turn mutated to %s", firstFrozen.Config.Model)
		}

		// Login preflight must check the updated Role provider.
		preflightProvider, err := TaskInputProvider(owned, db, session, protocol.ConversationInput{Text: "resume"})
		if err != nil || preflightProvider != altProvider {
			return fmt.Errorf("TaskInputProvider = %s (%v), want %s", preflightProvider, err, altProvider)
		}

		// Idle session statistics budget must reflect the updated Role model.
		resolvedCfg := resolveStatisticsSessionConfig(owned, db, session)
		if resolvedCfg.Provider != altProvider || resolvedCfg.Model != altModel {
			return fmt.Errorf("resolveStatisticsSessionConfig = %s/%s, want %s/%s", resolvedCfg.Provider, resolvedCfg.Model, altProvider, altModel)
		}

		// Resuming via QueueModuleTurn (return_task_for_rework path) must use v2 model.
		moduleTurnID, _, err := QueueModuleTurn(owned, db, node, "code.assistant", session.ID, protocol.ConversationInput{Text: "rework"}, protocol.TurnOrigin{Label: "Rework"}, "rework-1", true, now)
		if err != nil {
			return err
		}
		moduleTurn, err := readTurnCapture(owned, db, moduleTurnID)
		if err != nil {
			return err
		}
		if moduleTurn.Config.Provider != altProvider || moduleTurn.Config.Model != altModel || len(moduleTurn.Roles.Profiles) != 1 || moduleTurn.Roles.Profiles[0].Revision != role.Revision {
			return fmt.Errorf("module turn did not refresh role model: config=%s/%s profiles=%+v", moduleTurn.Config.Provider, moduleTurn.Config.Model, moduleTurn.Roles.Profiles)
		}

		// Manual compact_context must also refresh to the updated Role model.
		compactOut, err := queueFixtureCommand(owned, db, storage, node, "compact_context", &protocol.CommandCompactContextPayload{
			Session:          session.ID,
			ExpectedRevision: session.Revision,
		}, now)
		if err != nil {
			return err
		}
		compactTurn := compactOut.Data.(protocol.QueuedTurn)
		if compactTurn.Config.Provider != altProvider || compactTurn.Config.Model != altModel {
			return fmt.Errorf("compact turn did not refresh role model: %s/%s", compactTurn.Config.Provider, compactTurn.Config.Model)
		}

		// Explicit per-session override distinct from v1 default must still win over v2.
		overrideOut, err := queueFixtureCommand(owned, db, storage, node, "set_session_member_model", &protocol.CommandSetSessionMemberModelPayload{
			Session:          session.ID,
			ExpectedRevision: session.Revision,
			Role:             role.ID,
			Model:            &protocol.RoleModel{Provider: overrideProvider, Model: overrideModel},
		}, now)
		if err != nil {
			return err
		}
		overriddenSession := overrideOut.Data.(protocol.Session)
		submitOut, err := queueFixtureCommand(owned, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session:          overriddenSession.ID,
			ExpectedRevision: overriddenSession.Revision,
			Message:          protocol.ConversationInput{Text: "explicit override turn"},
		}, now)
		if err != nil {
			return err
		}
		overrideTurn := submitOut.Data.(protocol.QueuedTurn)
		if overrideTurn.Config.Provider != overrideProvider || overrideTurn.Config.Model != overrideModel {
			return fmt.Errorf("explicit session override lost: %s/%s, want %s/%s", overrideTurn.Config.Provider, overrideTurn.Config.Model, overrideProvider, overrideModel)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
