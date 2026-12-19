package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPutTeamGroupLeadAndMemberModels(t *testing.T) {
	t.Parallel()
	storage, _, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		member := protocol.DefaultRoleProfile()
		member.ID, member.Key, member.Name = protocol.NewRoleID(), "member", "Member"
		member, err := putRole(ctx, db, member, 0)
		if err != nil {
			return err
		}
		outsider := protocol.NewRoleID()
		validModel := protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}

		badLead := protocol.DefaultTeamProfile()
		badLead.ID, badLead.Key, badLead.Name = protocol.NewTeamID(), "bad-lead", "Bad Lead"
		badLead.Members = []protocol.RoleID{member.ID}
		badLead.Lead = &outsider
		if _, err := putTeam(ctx, db, badLead, 0); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("expected invalid request for outsider lead, got %v", err)
		}

		badOverrideKey := protocol.DefaultTeamProfile()
		badOverrideKey.ID, badOverrideKey.Key, badOverrideKey.Name = protocol.NewTeamID(), "bad-key", "Bad Key"
		badOverrideKey.Members = []protocol.RoleID{member.ID}
		badOverrideKey.MemberModels = map[protocol.RoleID]protocol.RoleModel{outsider: validModel}
		if _, err := putTeam(ctx, db, badOverrideKey, 0); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("expected invalid request for outsider member model, got %v", err)
		}

		badProvider := protocol.DefaultTeamProfile()
		badProvider.ID, badProvider.Key, badProvider.Name = protocol.NewTeamID(), "bad-provider", "Bad Provider"
		badProvider.Members = []protocol.RoleID{member.ID}
		badProvider.MemberModels = map[protocol.RoleID]protocol.RoleModel{
			member.ID: {Provider: protocol.NewProviderID(), Model: "missing"},
		}
		if _, err := putTeam(ctx, db, badProvider, 0); err == nil {
			t.Fatal("expected error for unknown member model provider")
		} else {
			var f *protocol.Fault
			if !errors.As(err, &f) || (f.Code != protocol.ErrorCodeNotFound && f.Code != protocol.ErrorCodeNotConfigured) {
				t.Fatalf("unexpected error for unknown provider: %v", err)
			}
		}

		valid := protocol.DefaultTeamProfile()
		valid.ID, valid.Key, valid.Name = protocol.NewTeamID(), "group", "Group"
		valid.Members = []protocol.RoleID{member.ID}
		valid.Lead = &member.ID
		valid.MemberModels = map[protocol.RoleID]protocol.RoleModel{member.ID: validModel}
		saved, err := putTeam(ctx, db, valid, 0)
		if err != nil {
			return err
		}
		readBack, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", saved.ID.String())
		if err != nil {
			return err
		}
		if readBack == nil || readBack.Lead == nil || *readBack.Lead != member.ID || readBack.MemberModels[member.ID].Model != validModel.Model {
			t.Fatalf("round-trip mismatch: %+v", readBack)
		}

		// Removing the coordinator role cleans up Lead and MemberModels cleanly.
		if _, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: member.ID, ExpectedRevision: member.Revision}}, now); err != nil {
			return err
		}
		afterDelete, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", saved.ID.String())
		if err != nil {
			return err
		}
		if afterDelete == nil || afterDelete.Lead != nil || len(afterDelete.MemberModels) != 0 || len(afterDelete.Members) != 0 {
			t.Fatalf("role removal left dangling lead/models: %+v", afterDelete)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func addFixtureProviderModel(ctx context.Context, db *sql.Conn, base protocol.SessionConfig, name string) (protocol.ProviderID, string, error) {
	provider, err := readProviderConfiguration(ctx, db, base.Provider)
	if err != nil {
		return protocol.ProviderID{}, "", err
	}
	copyProvider := *provider.Provider
	copyProvider.ID, copyProvider.Name, copyProvider.DefaultModel = protocol.NewProviderID(), name, name+"-model"
	model := copyProvider.Models[0]
	model.ID = copyProvider.DefaultModel
	copyProvider.Models = []protocol.ConversationModel{model}
	saved := providerConfiguration{ID: copyProvider.ID, Provider: &copyProvider, Listed: true, Authorizations: map[protocol.CredentialID]providerAuthorization{}}
	body, err := encode(saved)
	if err != nil {
		return protocol.ProviderID{}, "", err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO providers(id,body) VALUES(?1,?2)", copyProvider.ID.String(), body); err != nil {
		return protocol.ProviderID{}, "", err
	}
	return copyProvider.ID, model.ID, nil
}

func TestBotSingleChatSessionMemberModelOverrideAndClear(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{
		Module: "example",
		DirectoryDiscussion: DirectoryDiscussion{
			Namespace: "example-product", Kind: "role_contact", Directory: DirectoryRole,
			ResolveTaskOwner: func(participant, requested protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
				return participant, nil
			},
		},
	}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		overrideProv, overrideModel, err := addFixtureProviderModel(ctx, db, base.Config, "override")
		if err != nil {
			return err
		}
		roleProv, roleModelName, err := addFixtureProviderModel(ctx, db, base.Config, "profile")
		if err != nil {
			return err
		}
		role := protocol.DefaultRoleProfile()
		role.ID, role.Key, role.Name = protocol.NewRoleID(), "coder", "Coder"
		role.Model = &protocol.RoleModel{Provider: roleProv, Model: roleModelName}
		role, err = putRole(ctx, db, role, 0)
		if err != nil {
			return err
		}

		// Blank Bot single chat starts with an override in draft.Models.
		draft := protocol.DefaultConversationStart()
		draft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: role.ID.String()}
		draft.Config = &base.Config
		draft.Models = map[protocol.RoleID]protocol.RoleModel{role.ID: {Provider: overrideProv, Model: overrideModel}}
		draft.Message.Text = "First turn with override"
		prov, err := StartSessionProvider(ctx, db, draft)
		if err != nil || prov != overrideProv {
			return fmt.Errorf("blank start provider = %v (%v), want %v", prov, err, overrideProv)
		}
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		turn1 := out.Data.(protocol.QueuedTurn)
		if turn1.Config.Provider != overrideProv || turn1.Config.Model != overrideModel {
			return fmt.Errorf("turn 1 config = %s/%s, want %s/%s", turn1.Config.Provider, turn1.Config.Model, overrideProv, overrideModel)
		}

		// Clearing the override while turn 1 is queued keeps turn 1 frozen, and turn 2 restores role.Model.
		sess, err := ReadSession(ctx, db, turn1.Session)
		if err != nil {
			return err
		}
		if _, _, err := sessionTeamCommand(ctx, db, node, protocol.Command{
			Kind: "set_session_member_model",
			Data: &protocol.CommandSetSessionMemberModelPayload{Session: sess.ID, ExpectedRevision: sess.Revision, Role: role.ID, Model: nil},
		}); err != nil {
			return err
		}
		queued1, err := readTurnCapture(ctx, db, turn1.ID)
		if err != nil {
			return err
		}
		if queued1.Config.Provider != overrideProv {
			return fmt.Errorf("clearing override mutated queued turn 1: %+v", queued1.Config)
		}
		sess, err = ReadSession(ctx, db, turn1.Session)
		if err != nil {
			return err
		}
		out2, err := queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session: sess.ID, ExpectedRevision: sess.Revision, Message: protocol.ConversationInput{Text: "Second turn inherited"},
		}, now)
		if err != nil {
			return err
		}
		turn2 := out2.Data.(protocol.QueuedTurn)
		if turn2.Config.Provider != roleProv || turn2.Config.Model != roleModelName {
			return fmt.Errorf("turn 2 after clear = %s/%s, want %s/%s", turn2.Config.Provider, turn2.Config.Model, roleProv, roleModelName)
		}

		// Setting override again takes effect on turn 3.
		if _, _, err := sessionTeamCommand(ctx, db, node, protocol.Command{
			Kind: "set_session_member_model",
			Data: &protocol.CommandSetSessionMemberModelPayload{
				Session: sess.ID, ExpectedRevision: turn2.Revision, Role: role.ID,
				Model: &protocol.RoleModel{Provider: overrideProv, Model: overrideModel},
			},
		}); err != nil {
			return err
		}
		sess, err = ReadSession(ctx, db, turn1.Session)
		if err != nil {
			return err
		}
		out3, err := queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session: sess.ID, ExpectedRevision: sess.Revision, Message: protocol.ConversationInput{Text: "Third turn overridden"},
		}, now)
		if err != nil {
			return err
		}
		turn3 := out3.Data.(protocol.QueuedTurn)
		if turn3.Config.Provider != overrideProv || turn3.Config.Model != overrideModel {
			return fmt.Errorf("turn 3 after re-override = %s/%s, want %s/%s", turn3.Config.Provider, turn3.Config.Model, overrideProv, overrideModel)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCoordinatorGroupRoutingModelsAndTaskPolicy(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{
		Module: "example",
		DirectoryDiscussion: DirectoryDiscussion{
			Namespace: "example-product", Kind: "team_contact", Directory: DirectoryTeam,
			ResolveTaskOwner: func(participant, requested protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
				return participant, nil
			},
			ResolveGroupTaskOwner: func(a GroupTaskAssignment) (protocol.ProjectTaskOwnerSelection, error) {
				if a.Requested.Human || a.Requested.Team != nil {
					return protocol.ProjectTaskOwnerSelection{}, fault(protocol.ErrorCodePermissionDenied, "group must assign a member")
				}
				if a.Requested.Role == nil {
					target := a.Lead
					if a.Speaker != nil {
						target = a.Speaker.ID
					}
					for _, m := range a.Members {
						if m.ID == target {
							return protocol.ProjectTaskOwnerSelection{Role: &m}, nil
						}
					}
					return protocol.ProjectTaskOwnerSelection{}, fault(protocol.ErrorCodePermissionDenied, "speaker removed")
				}
				if a.Speaker != nil && a.Speaker.ID != a.Lead && a.Requested.Role.ID != a.Speaker.ID {
					return protocol.ProjectTaskOwnerSelection{}, fault(protocol.ErrorCodePermissionDenied, "member can only assign to self")
				}
				for _, m := range a.Members {
					if m.ID == a.Requested.Role.ID {
						return protocol.ProjectTaskOwnerSelection{Role: &m}, nil
					}
				}
				return protocol.ProjectTaskOwnerSelection{}, fault(protocol.ErrorCodePermissionDenied, "target is not a group member")
			},
		},
	}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		leadProv, leadModelName, err := addFixtureProviderModel(ctx, db, base.Config, "lead-override")
		if err != nil {
			return err
		}
		memberProv, memberModelName, err := addFixtureProviderModel(ctx, db, base.Config, "member-profile")
		if err != nil {
			return err
		}
		legacyProv, legacyModelName, err := addFixtureProviderModel(ctx, db, base.Config, "legacy-team")
		if err != nil {
			return err
		}
		lead := protocol.DefaultRoleProfile()
		lead.ID, lead.Key, lead.Name = protocol.NewRoleID(), "coord", "Coordinator"
		lead.Model = &protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}
		lead, err = putRole(ctx, db, lead, 0)
		if err != nil {
			return err
		}
		member := protocol.DefaultRoleProfile()
		member.ID, member.Key, member.Name = protocol.NewRoleID(), "dev", "Dev"
		member.Model = &protocol.RoleModel{Provider: memberProv, Model: memberModelName}
		member, err = putRole(ctx, db, member, 0)
		if err != nil {
			return err
		}
		outsider := protocol.DefaultRoleProfile()
		outsider.ID, outsider.Key, outsider.Name = protocol.NewRoleID(), "outsider", "Outsider"
		outsider, err = putRole(ctx, db, outsider, 0)
		if err != nil {
			return err
		}

		group := protocol.DefaultTeamProfile()
		group.ID, group.Key, group.Name = protocol.NewTeamID(), "eng-group", "Eng Group"
		group.Members = []protocol.RoleID{lead.ID, member.ID}
		group.Lead = &lead.ID
		group.MemberModels = map[protocol.RoleID]protocol.RoleModel{
			lead.ID: {Provider: leadProv, Model: leadModelName},
		}
		group, err = putTeam(ctx, db, group, 0)
		if err != nil {
			return err
		}

		assoc := &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: group.ID.String()}
		// 1. Unmentioned turn routes to coordinator with group MemberModels[lead].
		draft := protocol.DefaultConversationStart()
		draft.Association = assoc
		draft.Config = &base.Config
		draft.Message.Text = "Plan the sprint"
		if p, err := StartSessionProvider(ctx, db, draft); err != nil || p != leadProv {
			return fmt.Errorf("StartSessionProvider = %v (%v), want %v", p, err, leadProv)
		}
		out1, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		t1 := out1.Data.(protocol.QueuedTurn)
		if t1.Roles.SelectedRole != lead.ID || t1.Roles.ReplySpeaker != lead.Name || t1.Config.Provider != leadProv {
			return fmt.Errorf("unmentioned turn: roles=%+v provider=%v", t1.Roles, t1.Config.Provider)
		}

		// 2. Single in-group @member routes directly to that member with member's effective model.
		sess, err := ReadSession(ctx, db, t1.Session)
		if err != nil {
			return err
		}
		singleMsg := groupRecipientInput("agent", member.Name, protocol.RoleReference{ID: member.ID, Revision: member.Revision})
		if p, err := TaskInputProvider(ctx, db, sess, singleMsg); err != nil || p != memberProv {
			return fmt.Errorf("single mention TaskInputProvider = %v (%v), want %v", p, err, memberProv)
		}
		out2, err := queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session: sess.ID, ExpectedRevision: sess.Revision, Message: singleMsg,
		}, now)
		if err != nil {
			return err
		}
		t2 := out2.Data.(protocol.QueuedTurn)
		if t2.Roles.SelectedRole != member.ID || t2.Roles.ReplySpeaker != member.Name || t2.Config.Provider != memberProv {
			return fmt.Errorf("single mention turn: roles=%+v provider=%v", t2.Roles, t2.Config.Provider)
		}

		// 3. Multiple distinct group members reply in mention order. Each turn
		// keeps the same user input and the selected member's own model.
		multiMsg := protocol.ConversationInput{
			Text: "@Dev @Coordinator @Dev give your views",
			References: []protocol.ConversationReference{
				{Label: "@Dev", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: member.ID, Revision: member.Revision}}},
				{Label: "@Coordinator", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: lead.ID, Revision: lead.Revision}}},
				{Label: "@Dev", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: member.ID, Revision: member.Revision}}},
			},
		}
		if p, err := TaskInputProvider(ctx, db, sess, multiMsg); err != nil || p != memberProv {
			return fmt.Errorf("multi mention first provider = %v (%v), want %v", p, err, memberProv)
		}
		out3, err := queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session: sess.ID, ExpectedRevision: t2.Revision, Message: multiMsg,
		}, now)
		if err != nil {
			return err
		}
		t3 := out3.Data.(protocol.QueuedTurn)
		replies, err := pendingTurns(ctx, db, "SELECT id FROM turns WHERE session=?1 AND request=?2 ORDER BY rowid", sess.ID.String(), t3.Request.String())
		if err != nil || len(replies) != 2 || replies[0] != t3.ID {
			return fmt.Errorf("group reply turns = %v, %v", replies, err)
		}
		for i, id := range replies {
			queued, err := readQueuedMessage(ctx, db, id)
			if err != nil {
				return err
			}
			expected := []protocol.RoleProfile{member, lead}[i]
			capture := queued.Turn.Roles
			if capture.SelectedRole != expected.ID || capture.ReplySpeaker != expected.Name || capture.GroupReplyTo == nil || *capture.GroupReplyTo != t3.ID || capture.GroupObserver != (i == 0) ||
				queued.Message.Text != multiMsg.Text || len(queued.Message.References) != len(multiMsg.References) {
				return fmt.Errorf("group member %d got unexpected capture %v or shared input %v", i, capture, queued.Message)
			}
		}

		// The queue exposes one editable owner input. Move, edit and remove
		// operate on the whole group, even while later members are pending.
		queue, err := ReadQueue(ctx, db, sess.ID)
		if err != nil || len(queue.Items) != 3 || queue.Items[2].Turn != t3.ID {
			return fmt.Errorf("expected one pending item for the multi-mention: %+v, %v", queue.Items, err)
		}
		activity, err := readActivity(ctx, db, sess.ID)
		if err != nil {
			return err
		}
		keys := []string{sess.ID.String()}
		encoded, err := encode(keys)
		if err != nil {
			return err
		}
		batch, err := readActivitiesBatch(ctx, db, keys, string(encoded))
		if err != nil {
			return err
		}
		if int(activity.Queued) != len(queue.Items) || batch[keys[0]].Queued != activity.Queued {
			return fmt.Errorf("group queue count: single %d, batch %d, want %d", activity.Queued, batch[keys[0]].Queued, len(queue.Items))
		}
		if _, err := queueFixtureCommand(ctx, db, storage, node, "move_queued_turn", &protocol.CommandMoveQueuedTurnPayload{
			Session: sess.ID, Turn: t3.ID, Before: &t1.ID, ExpectedRevision: queue.Revision,
		}, now); err != nil {
			return err
		}
		edited := multiMsg
		edited.Text += " with examples"
		if _, err := queueFixtureCommand(ctx, db, storage, node, "edit_queued_turn", &protocol.CommandEditQueuedTurnPayload{
			Turn: t3.ID, ExpectedRevision: queue.Items[2].Revision, Message: edited,
		}, now); err != nil {
			return err
		}
		for _, id := range replies {
			updated, err := readQueuedMessage(ctx, db, id)
			if err != nil || updated.Message.Text != edited.Text {
				return fmt.Errorf("queued edit not shared by %s: %q, %v", id, updated.Message.Text, err)
			}
		}
		first, _, err := ClaimNext(ctx, db, now)
		if err != nil || first == nil || first.Turn.ID != t3.ID {
			return fmt.Errorf("moved reply group did not start first: %v, %v", first, err)
		}
		// An interruption before saving input retains the whole group; a retry
		// must complete its first input before any follower can start.
		if _, _, err := FinishTurn(ctx, db, t3.ID, protocol.ConversationStatusInterrupted, nil, now); err != nil {
			return err
		}
		if pending, _, err := ClaimNext(ctx, db, now); err != nil || pending != nil {
			return fmt.Errorf("interrupted group started a follower: %v, %v", pending, err)
		}
		if _, err := startQueued(ctx, db, t3.ID); err != nil {
			return err
		}
		first, _, err = ClaimNext(ctx, db, now)
		if err != nil || first == nil || first.Turn.ID != t3.ID {
			return fmt.Errorf("group did not resume at the original first speaker: %v, %v", first, err)
		}
		if err := queueFixtureInput(ctx, db, sess.ID, t3.ID, now); err != nil {
			return err
		}
		if _, _, err := FinishTurn(ctx, db, t3.ID, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		next, _, err := ClaimNext(ctx, db, now)
		if err != nil || next == nil || next.Turn.ID != replies[1] || next.Message.Text != edited.Text {
			return fmt.Errorf("second speaker did not follow the shared input: %v, %v", next, err)
		}
		// A new addressed message may arrive while the prior speaker is replying.
		cancelled, err := queueFixtureCommand(ctx, db, storage, node, "queue_turn", &protocol.CommandQueueTurnPayload{
			Session: sess.ID, ExpectedRevision: t3.Revision, Message: multiMsg, AutoStart: true,
		}, now)
		if err != nil {
			return err
		}
		toCancel := cancelled.Data.(protocol.QueuedTurn)
		if _, err := queueFixtureCommand(ctx, db, storage, node, "remove_queued_turn", &protocol.CommandRemoveQueuedTurnPayload{Turn: toCancel.ID, ExpectedRevision: 1}, now); err != nil {
			return err
		}
		remaining, err := pendingTurns(ctx, db, queuedInputTurnsSQL, toCancel.ID.String())
		if err != nil || len(remaining) != 0 {
			return fmt.Errorf("removed group still has queued replies %v, %v", remaining, err)
		}
		if _, _, err := FinishTurn(ctx, db, next.Turn.ID, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		history, err := ReadConversation(ctx, db, sess.ID, nil, 20)
		if err != nil {
			return err
		}
		for _, run := range history.Page.Runs {
			if run.Turn == next.Turn.ID && run.Input != nil {
				return fmt.Errorf("secondary group reply turn %s hydrated duplicate user input: %+v", run.Turn, run.Input)
			}
		}

		// 4. Outsider @mention is stripped and routes to coordinator.
		outsiderMsg := groupRecipientInput("agent", outsider.Name, protocol.RoleReference{ID: outsider.ID, Revision: outsider.Revision})
		out4, err := queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session: sess.ID, ExpectedRevision: t3.Revision, Message: outsiderMsg,
		}, now)
		if err != nil {
			return err
		}
		t4 := out4.Data.(protocol.QueuedTurn)
		if t4.Roles.SelectedRole != lead.ID || t4.Roles.ReplySpeaker != lead.Name {
			return fmt.Errorf("outsider mention turn: roles=%+v", t4.Roles)
		}

		// 5. Task assignment policy: coordinator -> member ok; member -> other denied; outsider denied; approval phase re-checks membership.
		sess, err = ReadSession(ctx, db, t1.Session)
		if err != nil {
			return err
		}
		leadRef := &protocol.RoleReference{ID: lead.ID, Revision: lead.Revision}
		memberRef := &protocol.RoleReference{ID: member.ID, Revision: member.Revision}
		if owner, err := DiscussionTurnTaskOwner(ctx, db, sess.Association, leadRef, protocol.ProjectTaskOwnerSelection{Role: memberRef}); err != nil || owner.Role == nil || owner.Role.ID != member.ID {
			return fmt.Errorf("coordinator assigning member failed: %+v, %v", owner, err)
		}
		if _, err := DiscussionTurnTaskOwner(ctx, db, sess.Association, memberRef, protocol.ProjectTaskOwnerSelection{Role: leadRef}); !contactAdmissionDenied(err) {
			return fmt.Errorf("member assigning coordinator should fail: %v", err)
		}
		if _, err := DiscussionTurnTaskOwner(ctx, db, sess.Association, leadRef, protocol.ProjectTaskOwnerSelection{Role: &protocol.RoleReference{ID: outsider.ID, Revision: outsider.Revision}}); !contactAdmissionDenied(err) {
			return fmt.Errorf("assigning outsider should fail: %v", err)
		}
		if owner, err := contactApprovalOwner(ctx, db, sess.ID, protocol.TurnID{}, protocol.ProjectTaskOwnerSelection{Role: memberRef}); err != nil || owner.Role == nil || owner.Role.ID != member.ID {
			return fmt.Errorf("approval re-check for member failed: %+v, %v", owner, err)
		}

		// 6. Legacy squad (Lead == nil) retains SelectedRole == zero and team.Name speaker.
		legacy := protocol.DefaultTeamProfile()
		legacy.ID, legacy.Key, legacy.Name = protocol.NewTeamID(), "legacy-sq", "Legacy Squad"
		legacy.Members = []protocol.RoleID{member.ID}
		legacy.Model = &protocol.RoleModel{Provider: legacyProv, Model: legacyModelName}
		legacy, err = putTeam(ctx, db, legacy, 0)
		if err != nil {
			return err
		}
		legDraft := protocol.DefaultConversationStart()
		legDraft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: legacy.ID.String()}
		legDraft.Config = &base.Config
		legDraft.Message.Text = "Legacy question"
		legOut, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &legDraft, now)
		if err != nil {
			return err
		}
		legTurn := legOut.Data.(protocol.QueuedTurn)
		if legTurn.Roles.SelectedRole != (protocol.RoleID{}) || legTurn.Roles.ReplySpeaker != legacy.Name || legTurn.Config.Provider != legacyProv {
			return fmt.Errorf("legacy squad changed: roles=%+v provider=%v", legTurn.Roles, legTurn.Config.Provider)
		}

		// 7. Deleting the group marks its session read-only and blocks approval.
		if _, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "remove_team", Data: &protocol.CommandRemoveTeamPayload{Team: group.ID, ExpectedRevision: group.Revision}}, now); err != nil {
			return err
		}
		if _, err := contactApprovalOwner(ctx, db, sess.ID, protocol.TurnID{}, protocol.ProjectTaskOwnerSelection{Role: memberRef}); !contactAdmissionDenied(err) {
			return fmt.Errorf("deleted group retained approval authority: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureDefaultRosterAndTemplateDefaultLead(t *testing.T) {
	t.Parallel()
	storage, _, _, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// Fresh profile seeds 1 default starter Bot and 0 starter Groups.
		if err := EnsureDefaultRoster(ctx, db); err != nil {
			return err
		}
		roles, err := ReadRoles(ctx, db)
		if err != nil {
			return err
		}
		teams, err := ReadTeams(ctx, db)
		if err != nil {
			return err
		}
		if len(roles) != 1 || len(teams) != 0 {
			return fmt.Errorf("expected 1 starter bot and 0 starter groups, got %d roles %d teams", len(roles), len(teams))
		}
		// Re-running is idempotent.
		if err := EnsureDefaultRoster(ctx, db); err != nil {
			return err
		}
		if roles2, err := ReadRoles(ctx, db); err != nil || len(roles2) != 1 {
			return fmt.Errorf("re-seeding duplicated roles: %d err=%v", len(roles2), err)
		}
		// Saving team_settings preserves DefaultRosterSeeded so deleted starters never respawn.
		settings, err := ReadTeamSettings(ctx, db)
		if err != nil {
			return err
		}
		if _, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "save_team_settings", Data: &protocol.TeamSettings{Revision: settings.Revision, ChildConcurrency: 4}}, now); err != nil {
			return err
		}
		if _, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: roles[0].ID, ExpectedRevision: roles[0].Revision}}, now); err != nil {
			return err
		}
		if err := EnsureDefaultRoster(ctx, db); err != nil {
			return err
		}
		if rAfter, err := ReadRoles(ctx, db); err != nil || len(rAfter) != 0 {
			return fmt.Errorf("deleted starter bot respawned: %d err=%v", len(rAfter), err)
		}
		// Installing a team template sets Lead to its first member.
		out, _, err := installTeamTemplate(ctx, db, "delivery-squad")
		if err != nil {
			return err
		}
		installed := out.Data.(protocol.TeamProfile)
		if len(installed.Members) == 0 || installed.Lead == nil || *installed.Lead != installed.Members[0] {
			return fmt.Errorf("installed template missing default lead: %+v", installed)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureDefaultRosterForLocaleAndUntouchedSync(t *testing.T) {
	t.Parallel()
	t.Run("fresh profile seeds starter bot in active locale", func(t *testing.T) {
		t.Parallel()
		storage, _, _, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
		ctx := t.Context()
		if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
			if err := EnsureDefaultRosterForLocale(ctx, db, "zh-CN"); err != nil {
				return err
			}
			roles, err := ReadRoles(ctx, db)
			if err != nil {
				return err
			}
			want := protocol.DefaultBotTemplateForLocale("zh-CN")
			if len(roles) != 1 || roles[0].Key != "assistant" || roles[0].Name != want.Name || roles[0].Description != want.Description || roles[0].Instructions != want.Instructions {
				return fmt.Errorf("seeded role = %+v, want %+v", roles, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("untouched starter bot syncs when app locale changes, edited or deleted bot is preserved", func(t *testing.T) {
		t.Parallel()
		storage, _, _, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
		ctx := t.Context()
		if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
			if err := EnsureDefaultRosterForLocale(ctx, db, "en"); err != nil {
				return err
			}
			roles, err := ReadRoles(ctx, db)
			if err != nil || len(roles) != 1 || roles[0].Name != "Assistant" {
				return fmt.Errorf("initial roles = %+v, err=%v", roles, err)
			}
			initialID := roles[0].ID

			// Re-opening in zh-CN updates the untouched English starter in place.
			if err := EnsureDefaultRosterForLocale(ctx, db, "zh-CN"); err != nil {
				return err
			}
			roles, err = ReadRoles(ctx, db)
			if err != nil || len(roles) != 1 || roles[0].ID != initialID || roles[0].Name != "助手" {
				return fmt.Errorf("synced zh-CN roles = %+v, err=%v", roles, err)
			}

			// Once the user customizes the Bot, later launches never overwrite it.
			custom := roles[0]
			custom.Name = "My Custom Bot"
			if _, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: custom, ExpectedRevision: custom.Revision}}, now); err != nil {
				return err
			}
			if err := EnsureDefaultRosterForLocale(ctx, db, "ja"); err != nil {
				return err
			}
			roles, err = ReadRoles(ctx, db)
			if err != nil || len(roles) != 1 || roles[0].Name != "My Custom Bot" {
				return fmt.Errorf("custom bot was overwritten: %+v, err=%v", roles, err)
			}

			// Deleting the Bot never respawns it on a subsequent locale launch.
			if _, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: roles[0].ID, ExpectedRevision: roles[0].Revision}}, now); err != nil {
				return err
			}
			if err := EnsureDefaultRosterForLocale(ctx, db, "zh-CN"); err != nil {
				return err
			}
			roles, err = ReadRoles(ctx, db)
			if err != nil || len(roles) != 0 {
				return fmt.Errorf("deleted starter bot respawned: %+v, err=%v", roles, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSetSessionExecutionSingleRole(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		bot := protocol.DefaultRoleProfile()
		bot.ID, bot.Key, bot.Name = protocol.NewRoleID(), "helper", "Helper"
		bot, err := putRole(ctx, db, bot, 0)
		if err != nil {
			return err
		}
		out, err := queueFixtureCommand(ctx, db, storage, node, "set_session_team", &protocol.CommandSetSessionExecutionPayload{
			Session:          base.ID,
			ExpectedRevision: base.Revision,
			Execution:        protocol.ConversationExecutionTeam,
			Role:             &protocol.RoleReference{ID: bot.ID, Revision: bot.Revision},
		}, now)
		if err != nil {
			return err
		}
		updated := out.Data.(protocol.Session)
		if updated.Roles.Execution != protocol.ConversationExecutionTeam || updated.Roles.Team != nil || updated.Roles.SelectedRole != bot.ID {
			return fmt.Errorf("unexpected single-role execution: %+v", updated.Roles)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGroupMemberApprovalReviewPreservesSpeakerIdentity(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{
		DirectoryDiscussion: DirectoryDiscussion{
			Namespace: "native-product",
			Kind:      "group",
			Directory: DirectoryTeam,
			ResolveGroupTaskOwner: func(a GroupTaskAssignment) (protocol.ProjectTaskOwnerSelection, error) {
				if a.Requested.Role != nil {
					for _, m := range a.Members {
						if m.ID == a.Requested.Role.ID {
							return protocol.ProjectTaskOwnerSelection{Role: &m}, nil
						}
					}
					return protocol.ProjectTaskOwnerSelection{}, fault(protocol.ErrorCodePermissionDenied, "outsider")
				}
				target := a.Lead
				if a.Speaker != nil {
					target = a.Speaker.ID
				}
				for _, m := range a.Members {
					if m.ID == target {
						return protocol.ProjectTaskOwnerSelection{Role: &m}, nil
					}
				}
				return protocol.ProjectTaskOwnerSelection{}, fault(protocol.ErrorCodePermissionDenied, "missing")
			},
		},
		Module: "fixture",
	}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		validModel := protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}
		lead := protocol.DefaultRoleProfile()
		lead.ID, lead.Key, lead.Name, lead.Model = protocol.NewRoleID(), "coord", "Coordinator", &validModel
		lead, err := putRole(ctx, db, lead, 0)
		if err != nil {
			return err
		}
		member := protocol.DefaultRoleProfile()
		member.ID, member.Key, member.Name, member.Model = protocol.NewRoleID(), "tester", "Tester", &validModel
		member, err = putRole(ctx, db, member, 0)
		if err != nil {
			return err
		}
		group := protocol.DefaultTeamProfile()
		group.ID, group.Key, group.Name = protocol.NewTeamID(), "qa-group", "QA Group"
		group.Members = []protocol.RoleID{lead.ID, member.ID}
		group.Lead = &lead.ID
		group, err = putTeam(ctx, db, group, 0)
		if err != nil {
			return err
		}
		assoc := &protocol.ConversationAssociation{
			Namespace:          rule.Namespace,
			Kind:               rule.Kind,
			ID:                 group.ID.String(),
			RequestedDirectory: DirectoryTeam,
		}
		memberRef := protocol.RoleReference{ID: member.ID, Revision: member.Revision}
		msg := protocol.DefaultConversationInput()
		msg.Text = "@Tester run checks"
		msg.References = []protocol.ConversationReference{{
			Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: memberRef},
			Label:  member.Name,
		}}
		draft := protocol.DefaultConversationStart()
		draft.Association = assoc
		draft.Message = msg
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		queued := out.Data.(protocol.QueuedTurn)
		owner, err := contactApprovalOwner(ctx, db, queued.Session, queued.ID, protocol.ProjectTaskOwnerSelection{})
		if err != nil {
			return err
		}
		if owner.Role == nil || owner.Role.ID != member.ID {
			return fmt.Errorf("expected member %s as approval owner, got %+v", member.ID, owner.Role)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGroupCoordinatorTurnIgnoresUnaddressedMemberBrokenProvider(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{
		DirectoryDiscussion: DirectoryDiscussion{
			Namespace: "native-product",
			Kind:      "group",
			Directory: DirectoryTeam,
		},
		Module: "fixture",
	}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		validModel := protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}
		brokenModel := protocol.RoleModel{Provider: protocol.NewProviderID(), Model: "deleted-model"}

		lead := protocol.DefaultRoleProfile()
		lead.ID, lead.Key, lead.Name, lead.Model = protocol.NewRoleID(), "coord", "Coordinator", &validModel
		lead, err := putRole(ctx, db, lead, 0)
		if err != nil {
			return err
		}
		member := protocol.DefaultRoleProfile()
		member.ID, member.Key, member.Name = protocol.NewRoleID(), "broken-bot", "Broken Bot"
		member, err = putRole(ctx, db, member, 0)
		if err != nil {
			return err
		}
		group := protocol.DefaultTeamProfile()
		group.ID, group.Key, group.Name = protocol.NewTeamID(), "resilient-group", "Resilient Group"
		group.Members = []protocol.RoleID{lead.ID, member.ID}
		group.Lead = &lead.ID
		group, err = putTeam(ctx, db, group, 0)
		if err != nil {
			return err
		}
		// Simulate a previously saved member override whose provider was later removed.
		group.MemberModels = map[protocol.RoleID]protocol.RoleModel{member.ID: brokenModel}
		if err := writeTeam(ctx, db, group); err != nil {
			return err
		}
		assoc := &protocol.ConversationAssociation{
			Namespace:          rule.Namespace,
			Kind:               rule.Kind,
			ID:                 group.ID.String(),
			RequestedDirectory: DirectoryTeam,
		}
		draft := protocol.DefaultConversationStart()
		draft.Association = assoc
		draft.Message.Text = "Coordinator please answer"
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return fmt.Errorf("coordinator start_session blocked by broken member: %v", err)
		}
		queued := out.Data.(protocol.QueuedTurn)
		// Addressing the broken member itself must still fail cleanly.
		sess, err := ReadSession(ctx, db, queued.Session)
		if err != nil {
			return err
		}
		msg := protocol.DefaultConversationInput()
		msg.Text = "@Broken Bot answer"
		msg.References = []protocol.ConversationReference{{
			Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: member.ID, Revision: member.Revision}},
			Label:  member.Name,
		}}
		if _, err := queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session:          sess.ID,
			ExpectedRevision: sess.Revision,
			Message:          msg,
		}, now); err == nil {
			return fmt.Errorf("expected broken member turn to fail")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStartSessionConfigAllowsTeamAndExplicitModelWithoutNodeDefaults(t *testing.T) {
	t.Parallel()
	storage, _, base, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// Clear Node model defaults to simulate a profile where only team/role models are configured.
		if _, err := db.ExecContext(ctx, `DELETE FROM defaults`); err != nil {
			return err
		}
		validModel := protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}

		// 1. Explicit draft.Model works without Node defaults.
		modelDraft := protocol.DefaultConversationStart()
		modelDraft.Execution = protocol.ConversationExecutionModel
		modelDraft.Model = &validModel
		gotModelCfg, err := startSessionConfig(ctx, db, modelDraft)
		if err != nil {
			return fmt.Errorf("explicit model start without defaults: %w", err)
		}
		if gotModelCfg.Provider != validModel.Provider || gotModelCfg.Model != validModel.Model {
			return fmt.Errorf("explicit model config = %+v, want %+v", gotModelCfg, validModel)
		}

		// 2. Team execution whose lead role has a model works without Node defaults.
		lead := protocol.DefaultRoleProfile()
		lead.ID, lead.Key, lead.Name = protocol.NewRoleID(), "lead", "Lead"
		lead.Model = &validModel
		lead, err = putRole(ctx, db, lead, 0)
		if err != nil {
			return err
		}
		team := protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "dev-group", "Dev Group"
		team.Members = []protocol.RoleID{lead.ID}
		team.Lead = &lead.ID
		team, err = putTeam(ctx, db, team, 0)
		if err != nil {
			return err
		}
		rev := team.Revision
		teamDraft := protocol.DefaultConversationStart()
		teamDraft.Execution = protocol.ConversationExecutionTeam
		teamDraft.Team = &protocol.TeamSelection{ID: team.ID, Revision: &rev}
		gotTeamCfg, err := startSessionConfig(ctx, db, teamDraft)
		if err != nil {
			return fmt.Errorf("team start without defaults: %w", err)
		}
		if gotTeamCfg.Provider != validModel.Provider || gotTeamCfg.Model != validModel.Model {
			return fmt.Errorf("team config = %+v, want %+v", gotTeamCfg, validModel)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestModuleSessionCoordinatorGroupCaptureAndMultiMentionQueue(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{
		Module:              "example",
		DirectoryDiscussion: DirectoryDiscussion{Namespace: "example-product", Kind: "team_contact", Directory: DirectoryTeam},
	}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		leadProv, leadModel, err := addFixtureProviderModel(ctx, db, base.Config, "lead-model")
		if err != nil {
			return err
		}
		memberProv, memberModel, err := addFixtureProviderModel(ctx, db, base.Config, "member-model")
		if err != nil {
			return err
		}
		lead := protocol.DefaultRoleProfile()
		lead.ID, lead.Key, lead.Name = protocol.NewRoleID(), "coord", "Coordinator"
		lead.Model = &protocol.RoleModel{Provider: leadProv, Model: leadModel}
		lead, err = putRole(ctx, db, lead, 0)
		if err != nil {
			return err
		}
		member := protocol.DefaultRoleProfile()
		member.ID, member.Key, member.Name = protocol.NewRoleID(), "dev", "Developer"
		member.Model = &protocol.RoleModel{Provider: memberProv, Model: memberModel}
		member, err = putRole(ctx, db, member, 0)
		if err != nil {
			return err
		}
		team := protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "squad", "Squad"
		team.Members = []protocol.RoleID{lead.ID, member.ID}
		team.Lead = &lead.ID
		team, err = putTeam(ctx, db, team, 0)
		if err != nil {
			return err
		}

		draft := protocol.DefaultConversationStart()
		draft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: team.ID.String()}
		draft.Config = &base.Config
		sessID, _, err := StartModuleSession(ctx, db, node, storage.Profile, rule.Module, draft, "group-start", now)
		if err != nil {
			return err
		}
		sess, err := ReadSession(ctx, db, sessID)
		if err != nil {
			return err
		}
		if sess.Roles.SelectedRole != lead.ID || len(sess.Roles.Profiles) != 2 || len(sess.Roles.Providers) != 2 ||
			!slices.ContainsFunc(sess.Roles.Providers, func(p protocol.ConversationProvider) bool { return p.ID == leadProv }) ||
			!slices.ContainsFunc(sess.Roles.Providers, func(p protocol.ConversationProvider) bool { return p.ID == memberProv }) {
			return fmt.Errorf("StartModuleSession did not capture coordinator group speaker roles: %+v", sess.Roles)
		}

		multiMsg := protocol.ConversationInput{
			Text:           "@Developer @Coordinator @Developer review this",
			ExternalSender: &protocol.ConversationExternalSender{Channel: "Room", ExternalID: "ext-1", Name: "Pat"},
			References: []protocol.ConversationReference{
				{Label: "@Developer", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: member.ID, Revision: member.Revision}}},
				{Label: "@Coordinator", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: lead.ID, Revision: lead.Revision}}},
				{Label: "@Developer", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: member.ID, Revision: member.Revision}}},
			},
		}
		firstTurn, events, err := QueueModuleTurn(ctx, db, node, rule.Module, sessID, multiMsg, protocol.TurnOrigin{Label: "Room"}, "msg-1", false, now)
		if err != nil {
			return err
		}
		if len(events) != 1 || events[0].Kind != "turn_queued" {
			return fmt.Errorf("unexpected QueueModuleTurn events: %+v", events)
		}
		var reqIDStr string
		if err := db.QueryRowContext(ctx, "SELECT request FROM turns WHERE id=?1", firstTurn.String()).Scan(&reqIDStr); err != nil {
			return err
		}
		replies, err := pendingTurns(ctx, db, "SELECT id FROM turns WHERE session=?1 AND request=?2 ORDER BY rowid", sessID.String(), reqIDStr)
		if err != nil || len(replies) != 2 || replies[0] != firstTurn {
			return fmt.Errorf("module multi-mention turns = %v, %v", replies, err)
		}
		for i, id := range replies {
			queued, err := readQueuedMessage(ctx, db, id)
			if err != nil {
				return err
			}
			expected := []protocol.RoleProfile{member, lead}[i]
			capture := queued.Turn.Roles
			if capture.SelectedRole != expected.ID || capture.ReplySpeaker != expected.Name || capture.GroupReplyTo == nil || *capture.GroupReplyTo != firstTurn || capture.GroupObserver != (i == 0) {
				return fmt.Errorf("module group member %d capture = %+v", i, capture)
			}
			run, err := ReadAgentRun(ctx, db, id)
			if err != nil || run.TurnOrigin == nil || run.TurnOrigin.Module != rule.Module || run.TurnOrigin.Label != "Room" {
				return fmt.Errorf("module group member %d run origin = %+v, %v", i, run, err)
			}
		}

		// Two non-lead members addressed without the coordinator route a single
		// orchestration turn directly to the coordinator while retaining both refs.
		peer := protocol.DefaultRoleProfile()
		peer.ID, peer.Key, peer.Name = protocol.NewRoleID(), "security", "Security"
		peer.Model = &protocol.RoleModel{Provider: leadProv, Model: leadModel}
		peer, err = putRole(ctx, db, peer, 0)
		if err != nil {
			return err
		}
		team.Members = []protocol.RoleID{lead.ID, member.ID, peer.ID}
		team, err = putTeam(ctx, db, team, team.Revision)
		if err != nil {
			return err
		}
		twoNonLead := protocol.ConversationInput{
			Text: "@Developer @Security review together and cross-check",
			References: []protocol.ConversationReference{
				{Label: "@Developer", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: member.ID, Revision: member.Revision}}},
				{Label: "@Security", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: peer.ID, Revision: peer.Revision}}},
			},
		}
		coordTurn, _, err := QueueModuleTurn(ctx, db, node, rule.Module, sessID, twoNonLead, protocol.TurnOrigin{Label: "Room"}, "msg-2", false, now)
		if err != nil {
			return err
		}
		var coordReqStr string
		if err := db.QueryRowContext(ctx, "SELECT request FROM turns WHERE id=?1", coordTurn.String()).Scan(&coordReqStr); err != nil {
			return err
		}
		coordReplies, err := pendingTurns(ctx, db, "SELECT id FROM turns WHERE session=?1 AND request=?2 ORDER BY rowid", sessID.String(), coordReqStr)
		if err != nil || len(coordReplies) != 1 || coordReplies[0] != coordTurn {
			return fmt.Errorf("expected single coordinator turn for two non-lead mentions, got %v (%v)", coordReplies, err)
		}
		coordQueued, err := readQueuedMessage(ctx, db, coordTurn)
		if err != nil {
			return err
		}
		if coordQueued.Turn.Roles.SelectedRole != lead.ID || coordQueued.Turn.Roles.GroupObserver || coordQueued.Turn.Roles.GroupReplyTo != nil || len(coordQueued.Message.References) != 2 {
			return fmt.Errorf("two non-lead mentions routed unexpectedly: roles=%+v refs=%d", coordQueued.Turn.Roles, len(coordQueued.Message.References))
		}

		// Interactive user message mentioning @Lead + 2 non-lead members collapses
		// into 1 coordinator orchestration turn; QueueModuleTurn (allowSequentialWithLead)
		// still queues 3 sequential turns for request_member_opinions.
		leadPlusTwo := protocol.ConversationInput{
			Text: "@Coordinator @Developer @Security audit this",
			References: []protocol.ConversationReference{
				{Label: "@Coordinator", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: lead.ID, Revision: lead.Revision}}},
				{Label: "@Developer", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: member.ID, Revision: member.Revision}}},
				{Label: "@Security", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: peer.ID, Revision: peer.Revision}}},
			},
		}
		interactiveInputs, _, err := contactReplyInputs(ctx, db, sess.Association, leadPlusTwo)
		if err != nil || len(interactiveInputs) != 1 {
			return fmt.Errorf("interactive @Lead @Member1 @Member2 = (%d, %v), want 1 coordinator turn", len(interactiveInputs), err)
		}
		moduleInputs, _, err := contactReplyInputsWithMode(ctx, db, sess.Association, leadPlusTwo, true)
		if err != nil || len(moduleInputs) != 3 {
			return fmt.Errorf("module [member1, member2, lead] = (%d, %v), want 3 sequential turns", len(moduleInputs), err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
