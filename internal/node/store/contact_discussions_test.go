package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNativeContactAdmissionUsesItsCatalogAndOnlyOwnerInput(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{DirectoryDiscussion: DirectoryDiscussion{Namespace: "native-product", Kind: "designer", Directory: DirectoryRole}, Module: "fixture"}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		team, role, err := putGroupRecipient(ctx, db, "design", base.Config)
		if err != nil {
			return err
		}
		a := protocol.ConversationAssociation{Namespace: "native-product", Kind: rule.Kind, ID: role.ID.String()}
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
		second := again.Data.(protocol.QueuedTurn)
		if second.Session == started.Session || second.ID == started.ID || second.Roles.SelectedRole != role.ID || second.Roles.Team != nil {
			return fmt.Errorf("second user start did not create a fresh contact session: %+v, %+v", started, second)
		}
		if firstSess, err := ReadSession(ctx, db, started.Session); err != nil || !firstSess.Archived {
			return fmt.Errorf("previous contact session was not auto-archived: %+v (%v)", firstSess, err)
		}
		if secondSess, err := ReadSession(ctx, db, second.Session); err != nil || secondSess.Archived {
			return fmt.Errorf("new contact session should remain active: %+v (%v)", secondSess, err)
		}
		if latest, err := LatestDirectorySession(ctx, db, a.Namespace, a.Kind, a.ID); err != nil || latest != second.Session {
			return fmt.Errorf("LatestDirectorySession = (%v, %v), want %v", latest, err, second.Session)
		}
		if firstRun, err := ReadAgentRun(ctx, db, started.ID); err != nil || firstRun.Status == protocol.ConversationStatusCancelled {
			return fmt.Errorf("creating new contact session must not cancel previous work: %+v (%v)", firstRun, err)
		}
		emptyDraft := protocol.DefaultConversationStart()
		emptyDraft.Association = &a
		reusedModule, _, err := StartModuleSession(ctx, db, node, storage.Profile, "fixture", emptyDraft, "module-reuse", now)
		if err != nil || reusedModule != second.Session {
			return fmt.Errorf("module start did not reuse newest active contact session: %v (want %v), %v", reusedModule, second.Session, err)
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
		for _, turn := range []protocol.TurnID{started.ID, second.ID} {
			run, err := ReadAgentRun(ctx, db, turn)
			if err != nil || run.Status != protocol.ConversationStatusCancelled {
				return fmt.Errorf("deleted contact retained a queued message: %+v %v", run, err)
			}
		}
		if _, err := contactApprovalOwner(ctx, db, started.Session, protocol.TurnID{}, protocol.ProjectTaskOwnerSelection{}); !contactAdmissionDenied(err) {
			return fmt.Errorf("removed contact retained approval authority: %v", err)
		}
		if _, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("removed contact could reopen: %v", err)
		}
		for _, sid := range []protocol.SessionID{started.Session, second.Session} {
			session, err := ReadSession(ctx, db, sid)
			if err != nil || !session.Archived {
				return fmt.Errorf("removed contact history %s: %+v %v", sid, session, err)
			}
			if _, _, err := archiveSession(ctx, db, protocol.CommandSetSessionArchivedPayload{Session: session.ID, ExpectedRevision: session.Revision}); !contactAdmissionDenied(err) {
				return fmt.Errorf("removed contact could restore the archived chat %s: %v", sid, err)
			}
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

func TestDirectoryDiscussionsRequireTheirRegisteredModule(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{
		Module: "studio",
		DirectoryDiscussion: DirectoryDiscussion{
			Namespace: "studio", Kind: "member", Directory: DirectoryRole,
			// A different product may select a different recipient.
			ResolveTaskOwner: func(_, requested protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error) {
				return requested, nil
			},
		},
	}
	active := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	var draft protocol.ConversationStart
	var admitted protocol.QueuedTurn
	if err := storage.Node.Write(active, func(db *sql.Conn) error {
		_, role, err := putGroupRecipient(active, db, "review", base.Config)
		if err != nil {
			return err
		}
		draft = protocol.DefaultConversationStart()
		draft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: role.ID.String()}
		draft.Message.Text = "A message queued on the original host."
		out, err := queueFixtureCommand(active, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		admitted = out.Data.(protocol.QueuedTurn)
		session, err := ReadSession(active, db, admitted.Session)
		if err != nil {
			return err
		}
		human := protocol.ProjectTaskOwnerSelection{Human: true}
		selection, err := DiscussionTaskOwner(active, db, session.Association, human)
		if err != nil || !selection.Human {
			return fmt.Errorf("the declaring module did not control its policy: %+v, %v", selection, err)
		}
		wrong := draft
		wrong.Association = &protocol.ConversationAssociation{Namespace: "different-product", Kind: rule.Kind, ID: role.ID.String(), RequestedDirectory: DirectoryRole}
		_, err = queueFixtureCommand(active, db, storage, node, "start_session", &wrong, now)
		if !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			return fmt.Errorf("foreign namespace acquired discussion: %v", err)
		}
		for _, a := range []protocol.ConversationAssociation{
			{Namespace: "different-product", Kind: rule.Kind, ID: role.ID.String()},
			{Namespace: rule.Namespace, Kind: "issue", ID: role.ID.String()},
		} {
			ordinary := draft
			ordinary.Association = &a
			ordinary.Config, ordinary.UseExplicitConfig = &base.Config, true
			out, err := queueFixtureCommand(active, db, storage, node, "start_session", &ordinary, now)
			if err != nil {
				return fmt.Errorf("ordinary association %s/%s: %w", a.Namespace, a.Kind, err)
			}
			restricted, err := IsDiscussionTurn(active, db, out.Data.(protocol.QueuedTurn).ID)
			if err != nil || restricted {
				return fmt.Errorf("unrelated turn acquired private scope: %t, %v", restricted, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Reopen a pre-extension profile using its original roster, without a
	// declaring product in the new assembly.
	schemaExecute(t, storage.Node, "ALTER TABLE session_associations DROP COLUMN directory")
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := reopenSchemaFixture(t, storage.Profile, node)
	ctx := t.Context()
	if err := reopened.Node.Write(ctx, func(db *sql.Conn) error {
		session, err := ReadSession(ctx, db, admitted.Session)
		if err != nil || session.Association.Directory != DirectoryRole || !session.Association.SameIdentity(*draft.Association) || !DiscussionOnly(session) {
			return fmt.Errorf("legacy private session lost scope after reopening: %+v, %v", session, err)
		}
		if restricted, err := IsDiscussionTurn(ctx, db, admitted.ID); err != nil || !restricted {
			return fmt.Errorf("queued capture lost discussion restrictions: %v %v", restricted, err)
		}
		if restricted, err := IsRestrictedDiscussionTurn(ctx, db, admitted.ID); err != nil || !restricted {
			return fmt.Errorf("restricted discussion without full tools = (%v, %v), want (true, nil)", restricted, err)
		}
		fullRule := rule
		fullRule.FullConversationTools = true
		fullCtx := WithDirectoryDiscussions(ctx, DirectoryDiscussions{{fullRule.Namespace, fullRule.Kind}: fullRule})
		if restricted, err := IsRestrictedDiscussionTurn(fullCtx, db, admitted.ID); err != nil || restricted {
			return fmt.Errorf("restricted discussion with FullConversationTools = (%v, %v), want (false, nil)", restricted, err)
		}
		if _, err := queueFixtureCommand(ctx, db, reopened, node, "start_session", &draft, now); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			return fmt.Errorf("module-free first send: %v", err)
		}
		if _, err := queueFixtureCommand(ctx, db, reopened, node, "submit_task", &protocol.CommandSubmitTaskPayload{Session: session.ID, Message: draft.Message}, now); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			return fmt.Errorf("module-free resend: %v", err)
		}
		if _, err := queueFixtureCommand(ctx, db, reopened, node, "queue_turn", &protocol.CommandQueueTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: draft.Message}, now); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			return fmt.Errorf("module-free queue admission: %v", err)
		}
		if _, err := contactApprovalOwner(ctx, db, session.ID, protocol.TurnID{}, protocol.ProjectTaskOwnerSelection{}); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			return fmt.Errorf("module-free approval: %v", err)
		}
		inv, _, err := claimAgentInvocation(ctx, db, admitted.ID, now)
		if err != nil || inv != nil {
			return fmt.Errorf("module-free recovery admitted a turn: %+v %v", inv, err)
		}
		run, err := ReadAgentRun(ctx, db, admitted.ID)
		if err != nil || run.Status != protocol.ConversationStatusFailed || run.Error == nil || run.Error.Code != protocol.ErrorCodeNotConfigured {
			return fmt.Errorf("recovery did not record the unavailable provider: %+v %v", run, err)
		}
		_, err = queueFixtureCommand(active, db, reopened, node, "start_session", &draft, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestChannelCanRecordGroupMessagesWithoutStartingWork(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{DirectoryDiscussion: DirectoryDiscussion{Namespace: "example-product", Kind: "team_contact", Directory: DirectoryTeam}, Module: "assistant"}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		team, _, err := putGroupRecipient(ctx, db, "external", base.Config)
		if err != nil {
			return err
		}
		draft := protocol.DefaultConversationStart()
		draft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: team.ID.String()}
		draft.Config = &base.Config
		session, _, err := StartModuleSession(ctx, db, node, storage.Profile, rule.Module, draft, "channel", now)
		if err != nil {
			return err
		}
		sender := &protocol.ConversationExternalSender{Channel: "Channel", ExternalID: "member", Name: "Maya"}
		post := TaskDeliveryPost{Session: session, DedupKey: "event", Text: "Please review", ExternalSender: sender}
		added, run, _, _, err := PostTaskDelivery(ctx, db, node, post, now)
		if err != nil || !added || run.Status != protocol.ConversationStatusCompleted {
			return fmt.Errorf("post status %v, %v: %w", added, run.Status, err)
		}
		var pending int
		if err = db.QueryRowContext(ctx, "SELECT count(*) FROM agent_pending WHERE turn=?1", run.Turn.String()).Scan(&pending); err != nil || pending != 0 {
			return fmt.Errorf("unexpected pending work %d: %v", pending, err)
		}
		var visible bool
		if err = db.QueryRowContext(ctx, "SELECT json_extract(body,'$.metadata.runtime.agent_visible') FROM agent_events WHERE turn=?1", run.Turn.String()).Scan(&visible); err != nil || visible {
			return fmt.Errorf("unexpected agent visibility %t: %v", visible, err)
		}
		again, _, _, _, err := PostTaskDelivery(ctx, db, node, post, now)
		if err != nil || again {
			return fmt.Errorf("replayed post: %v, %v", again, err)
		}
		_, original, _, _, err := PostTaskDelivery(ctx, db, node, TaskDeliveryPost{Session: session, DedupKey: "task-result", Text: "Original reply"}, now)
		if err != nil {
			return err
		}
		for i := range 12 {
			post.DedupKey = fmt.Sprintf("later-%d", i)
			if _, _, _, _, err := PostTaskDelivery(ctx, db, node, post, now); err != nil {
				return err
			}
		}
		if reply, err := ReadTurnReply(ctx, db, session, original.Turn); err != nil || reply != "Original reply" {
			return fmt.Errorf("reply was displaced by newer group messages: %q, %v", reply, err)
		}
		message := protocol.DefaultConversationInput()
		message.Text = "Check status"
		message.ExternalSender = sender
		if _, _, err = QueueModuleTurn(ctx, db, node, "another-module", session, message, protocol.TurnOrigin{Label: "Channel"}, "foreign", true, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("foreign module queued a turn: %v", err)
		}
		emptySender := protocol.DefaultConversationInput()
		emptySender.Text = "Check status"
		emptySender.ExternalSender = &protocol.ConversationExternalSender{Channel: "Channel"}
		if _, _, err = QueueModuleTurn(ctx, db, node, rule.Module, session, emptySender, protocol.TurnOrigin{Label: "Channel"}, "empty-sender", true, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("empty external sender queued a turn: %v", err)
		}
		localHandoff := protocol.DefaultConversationInput()
		localHandoff.Text = "Triage feedback from Inbox"
		if _, _, err = QueueModuleTurn(ctx, db, node, "another-module", session, localHandoff, protocol.TurnOrigin{Label: "Inbox"}, "foreign-handoff", true, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("foreign module queued a local handoff turn: %v", err)
		}
		active, err := ReadSession(ctx, db, session)
		if err != nil {
			return err
		}
		user, err := queueFixtureCommand(ctx, db, storage, node, "queue_turn", &protocol.CommandQueueTurnPayload{
			Session: session, ExpectedRevision: active.Revision, Message: protocol.ConversationInput{Text: "User request"}, AutoStart: true,
		}, now)
		if err != nil {
			return err
		}
		local, _, err := QueueModuleTurn(ctx, db, node, rule.Module, session, localHandoff, protocol.TurnOrigin{Label: "Inbox"}, "owner-handoff", true, now)
		if err != nil {
			return fmt.Errorf("registered module local handoff failed: %w", err)
		}
		expected := []protocol.TurnID{local}
		for _, key := range []string{"handoff-a", "handoff-b"} {
			localHandoff.ExternalSender = &protocol.ConversationExternalSender{ExternalID: key}
			turn, _, err := QueueModuleTurn(ctx, db, node, rule.Module, session, localHandoff, protocol.TurnOrigin{Label: "Inbox"}, key, true, now)
			if err != nil {
				return fmt.Errorf("registered module local handoff failed: %w", err)
			}
			expected = append(expected, turn)
			if again, changes, err := QueueModuleTurn(ctx, db, node, rule.Module, session, localHandoff, protocol.TurnOrigin{Label: "Inbox"}, key, true, now); err != nil || again != turn || len(changes) != 0 {
				return fmt.Errorf("handoff retry: %v, %v", again, err)
			}
		}
		channel, _, err := QueueModuleTurn(ctx, db, node, rule.Module, session, message, protocol.TurnOrigin{Label: "Channel"}, "owner-event", true, now)
		if err != nil {
			return err
		}
		expected = append(expected, channel)
		turns, err := QueuedModuleTurns(ctx, db, session, rule.Module)
		if err != nil || !slices.Equal(turns, expected) {
			return fmt.Errorf("contact queue = %v, want %v: %v", turns, expected, err)
		}
		q, err := ReadQueue(ctx, db, session)
		if err != nil || len(q.Items) != len(expected)+1 || q.Items[0].Turn != user.Data.(protocol.QueuedTurn).ID {
			return fmt.Errorf("owner message displaced: %+v, %v", q.Items, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPostTaskDeliveryRefreshesDirectoryGroupRoster(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{DirectoryDiscussion: DirectoryDiscussion{Namespace: "example-product", Kind: "team_contact", Directory: DirectoryTeam}, Module: "assistant"}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		team, _, err := putGroupRecipient(ctx, db, "roster-refresh", base.Config)
		if err != nil {
			return err
		}
		draft := protocol.DefaultConversationStart()
		draft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: team.ID.String()}
		draft.Config = &base.Config
		session, _, err := StartModuleSession(ctx, db, node, storage.Profile, rule.Module, draft, "group", now)
		if err != nil {
			return err
		}
		extra := protocol.DefaultRoleProfile()
		extra.ID = protocol.NewRoleID()
		extra.Key = "roster-extra"
		extra.Name = "Extra Member"
		extra.Model = &protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}
		extraOut, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: extra}}, now)
		if err != nil {
			return err
		}
		savedExtra := extraOut.Data.(protocol.RoleProfile)
		team.Members = append(team.Members, savedExtra.ID)
		if _, _, err := ExecuteTeamCommandAt(ctx, db, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: team, ExpectedRevision: team.Revision}}, now); err != nil {
			return err
		}
		added, run, _, _, err := PostTaskDelivery(ctx, db, node, TaskDeliveryPost{
			Session:  session,
			DedupKey: "after-member-add",
			Text:     "Delivery after roster update",
		}, now)
		if err != nil || !added {
			return fmt.Errorf("PostTaskDelivery: added=%v err=%w", added, err)
		}
		var rolesRaw []byte
		if err := db.QueryRowContext(ctx, "SELECT roles FROM turns WHERE id=?1", run.Turn.String()).Scan(&rolesRaw); err != nil {
			return err
		}
		var captured protocol.RoleSnapshot
		if err := json.Unmarshal(rolesRaw, &captured); err != nil {
			return err
		}
		if len(captured.Profiles) != len(team.Members) {
			return fmt.Errorf("delivery turn captured %d profiles, want %d", len(captured.Profiles), len(team.Members))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMultiSessionDirectoryDefaultLifecycle(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{DirectoryDiscussion: DirectoryDiscussion{Namespace: "native-product", Kind: "designer", Directory: DirectoryRole, MultiSession: true}, Module: "fixture"}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		_, role, err := putGroupRecipient(ctx, db, "design", base.Config)
		if err != nil {
			return err
		}
		a := protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: role.ID.String()}
		ensure := func() (protocol.SessionID, error) {
			draft := protocol.DefaultConversationStart()
			draft.Association = &a
			id, _, err := StartModuleSession(ctx, db, node, storage.Profile, rule.Module, draft, "same-key", now)
			return id, err
		}
		first, err := ensure()
		if err != nil {
			return err
		}
		draft := protocol.DefaultConversationStart()
		draft.Association = &a
		draft.Message.Text = "A different topic"
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		second := out.Data.(protocol.QueuedTurn).Session
		if first == second {
			return errors.New("user start reused the first session")
		}
		if latest, err := LatestDirectorySession(ctx, db, a.Namespace, a.Kind, a.ID); err != nil || latest != second {
			return fmt.Errorf("latest: %v %v", latest, err)
		}
		for _, archived := range []bool{true, false} {
			session, err := ReadSession(ctx, db, first)
			if err != nil || session.Archived == archived {
				return fmt.Errorf("unexpected archive state: %v %v", session.Archived, err)
			}
			if _, _, err := archiveSession(ctx, db, protocol.CommandSetSessionArchivedPayload{Session: first, ExpectedRevision: session.Revision, Archived: archived}); err != nil {
				return err
			}
			want := first
			if archived {
				post := TaskDeliveryPost{Session: first, DedupKey: "late", Text: "Report", RequireActive: true}
				var f *protocol.Fault
				if _, _, _, _, err := PostTaskDelivery(ctx, db, node, post, now); !errors.As(err, &f) || f.Code != protocol.ErrorCodeNotFound {
					return fmt.Errorf("stale delivery did not signal a missing target: %v", err)
				}
				want = second
			}
			if got, err := ensure(); err != nil || got != want {
				return fmt.Errorf("archived=%v default=%v want %v: %v", archived, got, want, err)
			}
		}
		for _, id := range []protocol.SessionID{first, second} {
			session, err := ReadSession(ctx, db, id)
			if err != nil {
				return err
			}
			if _, _, err := removeSession(ctx, db, id, session.Revision); err != nil {
				return err
			}
			if id == first {
				if got, err := ensure(); err != nil || got != second {
					return fmt.Errorf("after deletion: %v %v", got, err)
				}
			}
		}
		if got, err := DefaultDirectorySession(ctx, db, a.Namespace, a.Kind, a.ID); err != nil || got != (protocol.SessionID{}) {
			return fmt.Errorf("no default expected: %v %v", got, err)
		}
		fresh, err := ensure()
		if err != nil || fresh == first || fresh == second || fresh == (protocol.SessionID{}) {
			return fmt.Errorf("expected fresh default: %v %v", fresh, err)
		}
		if again, err := ensure(); err != nil || again != fresh {
			return fmt.Errorf("duplicate default: %v %v", again, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultGroupUsesLiveRosterAndAddressedProviders(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{DirectoryDiscussion: DirectoryDiscussion{Namespace: "example-product", Kind: "team_contact", Directory: DirectoryTeam}, Module: "assistant"}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		_, first, err := putGroupRecipient(ctx, db, "first", base.Config)
		if err != nil {
			return err
		}
		draft := protocol.DefaultConversationStart()
		draft.Association = &protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: DefaultTeamContactID}
		draft.Message.Text = "Start a discussion"
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		start := out.Data.(protocol.QueuedTurn)
		if start.Roles.Team != nil || start.Roles.SelectedRole != (protocol.RoleID{}) || start.Config.Provider != base.Config.Provider || start.Roles.ReplySpeaker != "Default group" {
			return fmt.Errorf("unexpected default group routing: %+v", start.Roles)
		}
		cfg := base.Config
		cfg.Provider, cfg.Model, err = addFixtureProviderModel(ctx, db, base.Config, "second")
		if err != nil {
			return err
		}
		_, second, err := putGroupRecipient(ctx, db, "second", cfg)
		if err != nil {
			return err
		}
		session, err := ReadSession(ctx, db, start.Session)
		if err != nil {
			return err
		}
		msg := protocol.ConversationInput{Text: "Compare options"}
		for _, member := range []protocol.RoleProfile{second, first} {
			ref := groupRecipientInput("agent", member.Name, protocol.RoleReference{ID: member.ID, Revision: member.Revision})
			msg.References = append(msg.References, ref.References...)
		}
		if p, err := TaskInputProvider(ctx, db, session, msg); err != nil || p != cfg.Provider {
			return fmt.Errorf("preflight provider = %v, want %v (%v)", p, cfg.Provider, err)
		}
		out, err = queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{Session: session.ID, ExpectedRevision: session.Revision, Message: msg}, now)
		if err != nil {
			return err
		}
		turn := out.Data.(protocol.QueuedTurn)
		ids, err := pendingTurns(ctx, db, "SELECT id FROM turns WHERE session=?1 AND request=?2 ORDER BY rowid", session.ID.String(), turn.Request.String())
		if err != nil || len(ids) != 2 {
			return fmt.Errorf("expected two replies, got %v (%v)", ids, err)
		}
		for i, member := range []protocol.RoleProfile{second, first} {
			queued, err := readQueuedMessage(ctx, db, ids[i])
			if err != nil {
				return err
			}
			roles := queued.Turn.Roles
			if roles.Team != nil || roles.SelectedRole != member.ID || roles.ReplySpeaker != member.Name || queued.Turn.Config.Provider != member.Model.Provider || roles.GroupReplyTo == nil || *roles.GroupReplyTo != turn.ID {
				return fmt.Errorf("unexpected member %d routing: %+v", i, roles)
			}
		}
		out, err = queueFixtureCommand(ctx, db, storage, node, "submit_turn", &protocol.CommandSubmitTurnPayload{
			Session: session.ID, ExpectedRevision: turn.Revision, Message: protocol.ConversationInput{Text: "General follow-up"},
		}, now)
		if err != nil {
			return err
		}
		follow := out.Data.(protocol.QueuedTurn)
		if follow.Roles.SelectedRole != (protocol.RoleID{}) || follow.Config.Provider != start.Config.Provider || follow.Roles.ReplySpeaker != start.Roles.ReplySpeaker {
			return errors.New("addressed reply changed the default group's speaker or provider")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestReadOnlyDirectoryHistory(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{DirectoryDiscussion: DirectoryDiscussion{Namespace: "native-product", Kind: "designer", Directory: DirectoryRole, ReadOnlyHistory: true}, Module: "fixture"}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	draft := protocol.DefaultConversationStart()
	var current protocol.SessionID
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		_, role, err := putGroupRecipient(ctx, db, "design", base.Config)
		if err != nil {
			return err
		}
		a := protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: role.ID.String()}
		draft.Association = &a
		first, _, err := StartModuleSession(ctx, db, node, storage.Profile, rule.Module, draft, "seed", now)
		if err != nil {
			return err
		}
		post := TaskDeliveryPost{Session: first, RequireActive: true, DedupKey: "delivery:1", Text: "Delivered"}
		if added, _, _, _, err := PostTaskDelivery(ctx, db, node, post, now); err != nil || !added {
			return fmt.Errorf("initial delivery: %v", err)
		}
		draft.Message.Text = "New topic"
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		current = out.Data.(protocol.QueuedTurn).Session
		old, err := ReadSession(ctx, db, first)
		if err != nil || !old.Archived || first == current {
			return fmt.Errorf("previous conversation was not archived: %v", err)
		}
		var f *protocol.Fault
		if _, _, err := archiveSession(ctx, db, protocol.CommandSetSessionArchivedPayload{Session: first, ExpectedRevision: old.Revision, Archived: false}); !errors.As(err, &f) || f.Code != protocol.ErrorCodePermissionDenied {
			return fmt.Errorf("restore should be refused: %v", err)
		}
		if _, _, _, _, err := PostTaskDelivery(ctx, db, node, post, now); !errors.As(err, &f) || f.Code != protocol.ErrorCodeNotFound {
			return fmt.Errorf("history accepted delivery: %v", err)
		}
		post.Session = current
		if added, _, _, _, err := PostTaskDelivery(ctx, db, node, post, now); err != nil || added {
			return fmt.Errorf("receipt replayed across rotation: %v", err)
		}
		// Simulate an older directory with multiple active conversations.
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET state='active' WHERE id=?1", first.String()); err != nil {
			return err
		}
		post.Session, post.DedupKey = first, "delivery:2"
		if _, _, _, _, err := PostTaskDelivery(ctx, db, node, post, now); !errors.As(err, &f) || f.Code != protocol.ErrorCodeNotFound {
			return fmt.Errorf("stale target accepted delivery: %v", err)
		}
		if _, _, err := QueueModuleTurn(ctx, db, node, rule.Module, first, draft.Message, protocol.TurnOrigin{Label: "Report"}, "report", true, now); !errors.As(err, &f) || f.Code != protocol.ErrorCodeExpired {
			return fmt.Errorf("stale target accepted report: %v", err)
		}
		// A device with an old snapshot can still submit a user turn by ID.
		send := &protocol.CommandSubmitTurnPayload{Session: first, ExpectedRevision: old.Revision, Message: draft.Message}
		if _, err := queueFixtureCommand(ctx, db, storage, node, "submit_turn", send, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("stale target should reject user input: %v", err)
		}
		queued := &protocol.CommandQueueTurnPayload{Session: first, ExpectedRevision: old.Revision, Message: draft.Message}
		if _, err := queueFixtureCommand(ctx, db, storage, node, "queue_turn", queued, now); !contactAdmissionDenied(err) {
			return fmt.Errorf("stale target should reject queued input: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		draft.Message.Text = "Cannot replace busy session"
		_, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		return err
	})
	var f *protocol.Fault
	if !errors.As(err, &f) || f.Code != protocol.ErrorCodeBusy {
		t.Fatalf("expected busy: %v", err)
	}
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		a := draft.Association
		got, err := DefaultDirectorySession(ctx, db, a.Namespace, a.Kind, a.ID)
		if err != nil || got != current {
			return fmt.Errorf("busy current session changed: %v %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestContactHistoryResumesOnlyOnAcceptedUserMessage(t *testing.T) {
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	rule := DirectoryDiscussionRegistration{DirectoryDiscussion: DirectoryDiscussion{
		Namespace: "native-product", Kind: "designer", Directory: DirectoryRole, ReadOnlyHistory: true, ResumeHistoryOnSend: true,
	}, Module: "fixture"}
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{{rule.Namespace, rule.Kind}: rule})
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		_, role, err := putGroupRecipient(ctx, db, "design", base.Config)
		if err != nil {
			return err
		}
		a := protocol.ConversationAssociation{Namespace: rule.Namespace, Kind: rule.Kind, ID: role.ID.String()}
		draft := protocol.DefaultConversationStart()
		draft.Association = &a
		first, _, err := StartModuleSession(ctx, db, node, storage.Profile, rule.Module, draft, "seed", now)
		if err != nil {
			return err
		}
		cmd := func(kind string, data any) (protocol.Output, error) {
			return queueFixtureCommand(ctx, db, storage, node, kind, data, now)
		}
		draft.Message.Text = "New topic"
		out, err := cmd("start_session", &draft)
		if err != nil {
			return err
		}
		second := out.Data.(protocol.QueuedTurn)
		check := func(current, history protocol.SessionID) error {
			got, err := DefaultDirectorySession(ctx, db, a.Namespace, a.Kind, a.ID)
			if err != nil || got != current {
				return fmt.Errorf("default recipient = %v, want %v: %v", got, current, err)
			}
			old, err := ReadSession(ctx, db, history)
			if err != nil || !old.Archived {
				return fmt.Errorf("previous session %v still active: %v", history, err)
			}
			return nil
		}
		old, err := ReadSession(ctx, db, first)
		if err != nil {
			return err
		}
		msg := protocol.ConversationInput{Text: "Continue the original topic"}
		send := &protocol.CommandSubmitTurnPayload{Session: first, ExpectedRevision: old.Revision, Message: msg}
		if _, _, err := QueueModuleTurn(ctx, db, node, rule.Module, first, msg, protocol.TurnOrigin{Label: "Update"}, "wake", true, now); err == nil {
			return errors.New("a module wake resumed history")
		}
		var f *protocol.Fault
		if _, err := cmd("submit_turn", send); !errors.As(err, &f) || f.Code != protocol.ErrorCodeBusy {
			return fmt.Errorf("replaced busy session: %v", err)
		}
		if _, err := cmd("stop_turn", &protocol.CommandStopTurnPayload{Turn: second.ID}); err != nil {
			return err
		}
		// Binding fails after the rotation and turn insertion. Neither change
		// may survive the rejected command.
		send.Message.Attachments = []protocol.AttachmentID{protocol.NewAttachmentID()}
		if _, err := cmd("submit_turn", send); err == nil {
			return errors.New("missing attachment admitted")
		}
		if err := check(second.Session, first); err != nil {
			return err
		}
		send.Message = msg
		req := protocol.NewRequest(node, protocol.Command{Kind: "submit_turn", Data: send})
		body, err := encode(req)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'admitted')", node[:], req.ID.String(), body); err != nil {
			return err
		}
		out, events, err := ExecuteAgentCommand(ctx, db, node, storage.Profile, node, req, now)
		if err != nil {
			return err
		}
		turn := out.Data.(protocol.QueuedTurn)
		if turn.Session != first || turn.Revision != old.Revision+1 || turn.Roles.SelectedRole != role.ID {
			return errors.New("turn did not use the original contact and restored revision")
		}
		if len(events) != 3 || events[0].Kind != "session_changed" || events[1].Kind != "session_changed" || events[2].Kind != "turn_queued" {
			return fmt.Errorf("expected both session changes before queued turn, got %d events", len(events))
		}
		prev, next := events[0].Data.(*protocol.Session), events[1].Data.(*protocol.Session)
		if !prev.Archived || prev.ID != second.Session || next.Archived || next.ID != first || next.Revision != turn.Revision {
			return errors.New("rotation published inconsistent sessions")
		}
		if err := check(first, second.Session); err != nil {
			return err
		}
		if _, err := cmd("stop_turn", &protocol.CommandStopTurnPayload{Turn: turn.ID}); err != nil {
			return err
		}
		if _, err := cmd("submit_turn", send); err == nil {
			return errors.New("stale revision admitted")
		}
		other, err := ReadSession(ctx, db, second.Session)
		if err != nil {
			return err
		}
		out, err = cmd("queue_turn", &protocol.CommandQueueTurnPayload{Session: other.ID, ExpectedRevision: other.Revision, Message: msg, AutoStart: true})
		if err != nil {
			return err
		}
		if err := check(other.ID, first); err != nil {
			return err
		}
		if _, err := cmd("stop_turn", &protocol.CommandStopTurnPayload{Turn: out.Data.(protocol.QueuedTurn).ID}); err != nil {
			return err
		}
		// Older hosts could leave both rows active. Selecting the older one
		// must retire the newer row even in that case.
		if _, err := db.ExecContext(ctx, "UPDATE sessions SET state='active' WHERE id=?1", first.String()); err != nil {
			return err
		}
		if _, err := cmd("submit_task", &protocol.CommandSubmitTaskPayload{Session: first, Message: msg}); err != nil {
			return err
		}
		return check(first, other.ID)
	}); err != nil {
		t.Fatal(err)
	}
}
