package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	teamsdesktop "github.com/sailry/sailry-harness/modules/teams/desktop"
)

func TestProjectTeamSwitchToModelSurvivesProjection(t *testing.T) {
	for _, model := range []string{"shared", "different"} {
		t.Run(model, func(t *testing.T) { checkProjectTeamSwitchToModel(t, model) })
	}
}

func checkProjectTeamSwitchToModel(t *testing.T, model string) {
	project, provider, team := protocol.NewProjectID(), protocol.NewProviderID(), protocol.NewTeamID()
	session := protocol.Session{
		ID: protocol.NewSessionID(), Revision: 3, Project: &project, Config: protocol.DefaultSessionConfig(),
		Roles: protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Team: &protocol.TeamReference{ID: team, Revision: 1}},
	}
	session.Config.Provider, session.Config.Model, session.Config.Permission = provider, "shared", protocol.PermissionProject
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	snap.Sessions = []protocol.Session{session}
	snap.Teams = []protocol.TeamProfile{{ID: team, Name: "Squad", Revision: 1}}
	shared, different := protocol.DefaultConversationModel(), protocol.DefaultConversationModel()
	shared.ID, different.ID = "shared", "different"
	snap.Providers = []protocol.ConversationProvider{{ID: provider, Name: "Local", Enabled: true, DefaultModel: shared.ID, Models: []protocol.ConversationModel{shared, different}}}
	current := session
	var writes []protocol.CommandSetSessionExecutionPayload
	transport := &conversationTestTransport{snapshot: snap, handle: func(req protocol.Request) (link.Response, bool) {
		switch payload := req.Command.Data.(type) {
		case protocol.CommandSetSessionExecutionPayload:
			if payload.ExpectedRevision != current.Revision {
				t.Errorf("team selection expected revision %d, current %d", payload.ExpectedRevision, current.Revision)
			}
			writes = append(writes, payload)
			current.Roles = protocol.RoleSnapshot{Execution: payload.Execution}
		case protocol.CommandSetSessionConfigPayload:
			current.Config = payload.Config
		default:
			return link.Response{}, false
		}
		current.Revision++
		return link.Response{Output: protocol.Output{Kind: "session", Data: current}}, true
	}}
	local := client.New(transport)
	if err := local.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.initTeams()
	cv := &viewmodel.Conversation{ID: session.ID.String(), Node: snap.Node.String()}
	comp := r.App.Composer(cv.ID)
	run := windowActions(t, 720, 480)
	projectComposer := func(c *ui.Context) {
		ctx, _ := r.conversation(c, cv, comp)
		if len(ctx.Models) != 2 {
			t.Fatalf("expected both models to be available, got %+v", ctx.Models)
		}
	}
	run(projectComposer)
	// Picking the same underlying model still changes execution.
	if comp.Team != team.String() || !comp.SelectTeam("") {
		t.Fatalf("could not leave project team %q", comp.Team)
	}
	comp.Model = modelKey(provider, model)
	// Allow the config write and the execution write to settle separately.
	for range 3 {
		run(projectComposer)
		settle()
	}
	if len(writes) != 1 || writes[0].Session != session.ID || writes[0].Execution != protocol.ConversationExecutionModel || writes[0].Team != nil || writes[0].Role != nil || len(writes[0].Models) != 0 {
		t.Fatalf("expected a model execution write on the original session, got %+v", writes)
	}
	if current.Config.Model != model || comp.Team != "" || comp.Role != "" || len(comp.MemberModels) != 0 || comp.Project != project.String() || comp.Model != modelKey(provider, model) {
		t.Fatalf("project=%q model=%q team=%q role=%q members=%d persisted=%q", comp.Project, comp.Model, comp.Team, comp.Role, len(comp.MemberModels), current.Config.Model)
	}
}

func TestTeamCatalogPreservesLiveGroupRoster(t *testing.T) {
	leadID := protocol.NewRoleID()
	newMemberID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	snapshot := protocol.Snapshot{
		Roles: []protocol.RoleProfile{
			{ID: leadID, Key: "lead", Name: "Lead Bot", Revision: 1},
			{ID: newMemberID, Key: "qa", Name: "QA Bot", Revision: 1},
		},
		Teams: []protocol.TeamProfile{{
			ID:      teamID,
			Key:     "dev-group",
			Name:    "Dev Group",
			Lead:    &leadID,
			Members: []protocol.RoleID{leadID, newMemberID},
		}},
	}
	// Simulate an older group session whose captured snapshot only had Lead Bot.
	staleRoles := protocol.RoleSnapshot{
		Execution: protocol.ConversationExecutionTeam,
		Team:      &protocol.TeamReference{ID: teamID, Revision: 1},
		Profiles:  []protocol.RoleProfile{{ID: leadID, Key: "lead", Name: "Lead Bot", Revision: 1}},
	}
	teams := teamCatalog(snapshot, staleRoles, nil)
	var found *composer.Team
	for i := range teams {
		if teams[i].ID == teamID.String() {
			found = &teams[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected group %s in catalog", teamID)
	}
	if len(found.Members) != 2 {
		t.Fatalf("expected live 2-member roster, got %+v", found.Members)
	}
}

func TestIsDirectoryTeamSessionMatchesOnlyGroupChats(t *testing.T) {
	teamID := protocol.NewTeamID()
	projectID := protocol.NewProjectID()
	dirSession := protocol.Session{
		Association: &protocol.ConversationAssociation{
			Namespace: "example-product",
			Kind:      protocol.GroupChatAssociationKind,
			ID:        teamID.String(),
		},
		Roles: protocol.RoleSnapshot{
			Team: &protocol.TeamReference{ID: teamID, Revision: 1},
		},
	}
	if !isDirectoryTeamSession(dirSession) {
		t.Fatal("expected group_chat session to be detected as directory team session")
	}
	projSession := dirSession
	projSession.Project = &projectID
	if isDirectoryTeamSession(projSession) {
		t.Fatal("project-scoped session must not match directory team session")
	}
	namedGroup := protocol.Session{
		Association: &protocol.ConversationAssociation{
			Namespace: "example-product",
			Kind:      protocol.NamedGroupChatAssociationKind,
			ID:        teamID.String(),
		},
	}
	if !isFixedRosterSession(namedGroup) {
		t.Fatal("named group chat must be treated as fixed-roster session")
	}
	dirRole := protocol.Session{
		Association: &protocol.ConversationAssociation{
			Namespace: "example-product",
			Kind:      "bot",
			ID:        protocol.NewRoleID().String(),
			Directory: "role",
		},
	}
	if isFixedRosterSession(dirRole) {
		t.Fatal("directory role session allows member model updates and must not skip withComposerTeam completely")
	}
	dirTeam := protocol.Session{
		Association: &protocol.ConversationAssociation{
			Namespace: "example-product",
			Kind:      "team_contact",
			ID:        teamID.String(),
			Directory: "team",
		},
	}
	if !isFixedRosterSession(dirTeam) {
		t.Fatal("directory team session must be treated as fixed-roster session")
	}
}

func TestApplyTeamOutputRemovesTeamImmediately(t *testing.T) {
	local, _, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.App.Navigate(shell.SettingsPage)
	r.App.Settings.Open(settings.Teams)
	settle()

	keepID := protocol.NewTeamID()
	dropID := protocol.NewTeamID()
	r.App.Settings.Model.Teams = []viewmodel.Team{
		{ID: keepID.String(), Key: "keep", Name: "Keep"},
		{ID: dropID.String(), Key: "drop", Name: "Drop"},
	}

	// Apply remove_team output before any event stream update arrives.
	r.applyTeamOutput(protocol.Output{
		Kind: "teams",
		Data: []protocol.TeamProfile{{ID: keepID, Key: "keep", Name: "Keep", Revision: 2}},
	})
	if len(r.App.Settings.Model.Teams) != 1 || r.App.Settings.Model.Teams[0].ID != keepID.String() {
		t.Fatalf("expected removed team to disappear immediately, got %+v", r.App.Settings.Model.Teams)
	}
}

func TestGroupDraftComposerLoadsSettingsMemberModels(t *testing.T) {
	provider := protocol.NewProviderID()
	roleID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	defaultModelID := modelKey(provider, "default-model")
	teamModelID := modelKey(provider, "team-model")

	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	snap.Roles = []protocol.RoleProfile{{ID: roleID, Key: "assistant", Name: "Assistant", Revision: 1}}
	snap.Teams = []protocol.TeamProfile{{
		ID:       teamID,
		Key:      "dev-squad",
		Name:     "Dev Squad",
		Lead:     &roleID,
		Members:  []protocol.RoleID{roleID},
		Revision: 1,
		MemberModels: map[protocol.RoleID]protocol.RoleModel{
			roleID: {Provider: provider, Model: "team-model"},
		},
	}}
	local := client.New(&conversationTestTransport{snapshot: snap})
	if err := local.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	r, _ := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.initTeams()

	cv := &viewmodel.Conversation{ID: "draft-group"}
	comp := composer.New(defaultModelID)
	comp.Team = teamID.String()
	ctx := &composer.Context{
		Models: []composer.Model{
			{ID: defaultModelID, Name: "Default Model"},
			{ID: teamModelID, Name: "Team Model"},
		},
	}

	r.projectTeamComposer(cv, comp, ctx, "en")
	choice := comp.MemberModels[roleID.String()]
	if choice == nil || choice.Model != teamModelID || !choice.Overridden {
		t.Fatalf("expected group draft member model %q (overridden=true), got %+v", teamModelID, choice)
	}
}

func TestDirectoryGroupComposerSyncsSettingsModelEdits(t *testing.T) {
	provider := protocol.NewProviderID()
	roleID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	sessionID := protocol.NewSessionID()
	defaultModelID := modelKey(provider, "default-model")
	firstModelID := modelKey(provider, "first-model")
	updatedModelID := modelKey(provider, "updated-model")

	local, source, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	publish := func(modelName string, teamRev uint64) {
		snap := local.Snapshot()
		snap.Roles = []protocol.RoleProfile{{ID: roleID, Key: "assistant", Name: "Assistant", Revision: 1}}
		snap.Teams = []protocol.TeamProfile{{
			ID:       teamID,
			Key:      "dev-squad",
			Name:     "Dev Squad",
			Lead:     &roleID,
			Members:  []protocol.RoleID{roleID},
			Revision: teamRev,
			MemberModels: map[protocol.RoleID]protocol.RoleModel{
				roleID: {Provider: provider, Model: modelName},
			},
		}}
		snap.Sessions = []protocol.Session{{
			ID:       sessionID,
			Revision: 1,
			Association: &protocol.ConversationAssociation{
				Namespace: "example-product",
				Kind:      protocol.GroupChatAssociationKind,
				ID:        teamID.String(),
			},
			Roles: protocol.RoleSnapshot{
				Execution: protocol.ConversationExecutionTeam,
				Team:      &protocol.TeamReference{ID: teamID, Revision: 1},
				Profiles:  []protocol.RoleProfile{{ID: roleID, Key: "assistant", Name: "Assistant", Revision: 1}},
				Models: map[protocol.RoleID]protocol.RoleModel{
					roleID: {Provider: provider, Model: "first-model"},
				},
			},
		}}
		publishSettingsPageSnapshot(t, local, source, snap)
	}
	publish("first-model", 1)
	r, _ := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.initTeams()

	cv := &viewmodel.Conversation{ID: sessionID.String()}
	comp := composer.New(defaultModelID)
	ctx := &composer.Context{
		Models: []composer.Model{
			{ID: defaultModelID, Name: "Default Model"},
			{ID: firstModelID, Name: "First Model"},
			{ID: updatedModelID, Name: "Updated Model"},
		},
	}

	r.projectTeamComposer(cv, comp, ctx, "en")
	if got := comp.MemberModels[roleID.String()]; got == nil || got.Model != firstModelID {
		t.Fatalf("expected initial directory group model %q, got %+v", firstModelID, got)
	}

	// Simulate editing the group's member model in Settings -> Groups.
	publish("updated-model", 2)
	r.snapshotRead = false
	r.projectTeamComposer(cv, comp, ctx, "en")
	if got := comp.MemberModels[roleID.String()]; got == nil || got.Model != updatedModelID {
		t.Fatalf("expected updated directory group model %q after Settings edit, got %+v", updatedModelID, got)
	}
}

func TestOrdinaryComposerBlocksUnsetBotAndUnsetTeamLeadModel(t *testing.T) {
	provider := protocol.NewProviderID()
	unsetBotID := protocol.NewRoleID()
	setBotID := protocol.NewRoleID()
	unsetTeamID := protocol.NewTeamID()
	setTeamID := protocol.NewTeamID()
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	snap.Providers = []protocol.ConversationProvider{{
		ID:           provider,
		Enabled:      true,
		DefaultModel: "claude-sonnet",
		Models:       []protocol.ConversationModel{{ID: "claude-sonnet"}},
	}}
	snap.Roles = []protocol.RoleProfile{
		{ID: unsetBotID, Key: "unset-bot", Name: "Unset Bot", Revision: 1},
		{ID: setBotID, Key: "set-bot", Name: "Set Bot", Revision: 1, Model: &protocol.RoleModel{Provider: provider, Model: "claude-sonnet"}},
	}
	snap.Teams = []protocol.TeamProfile{
		{ID: unsetTeamID, Key: "unset-team", Name: "Unset Team", Lead: &unsetBotID, Members: []protocol.RoleID{unsetBotID}, Revision: 1},
		{ID: setTeamID, Key: "set-team", Name: "Set Team", Lead: &setBotID, Members: []protocol.RoleID{setBotID, unsetBotID}, Revision: 1},
	}

	local := client.New(&conversationTestTransport{snapshot: snap})
	if err := local.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	r, _ := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.initTeams()

	comp := composer.New(modelKey(provider, "claude-sonnet"))
	ctx := &composer.Context{Models: []composer.Model{{ID: modelKey(provider, "claude-sonnet"), Name: "Claude Sonnet"}}}

	run := windowActions(t, 720, 480)
	run(func(c *ui.Context) {
		// Unset Bot must block sending on a fresh draft.
		comp.Role, comp.Team = unsetBotID.String(), ""
		if blocked, notice := r.composerRecipientModelIssue(c, nil, comp, ctx); !blocked || notice == nil || !notice.Warning {
			t.Fatalf("expected unset Bot to block sending with warning notice, got blocked=%v notice=%+v", blocked, notice)
		}
		// Configured Bot must allow sending.
		comp.Role, comp.Team = setBotID.String(), ""
		if blocked, notice := r.composerRecipientModelIssue(c, nil, comp, ctx); blocked || notice != nil {
			t.Fatalf("expected configured Bot to allow sending, got blocked=%v notice=%+v", blocked, notice)
		}
		// Team whose Lead has no model must block sending on a fresh draft.
		comp.Role, comp.Team = "", unsetTeamID.String()
		if blocked, notice := r.composerRecipientModelIssue(c, nil, comp, ctx); !blocked || notice == nil || !notice.Warning {
			t.Fatalf("expected team with unset lead model to block sending, got blocked=%v notice=%+v", blocked, notice)
		}
		// Team whose Lead has a model must allow sending (even when another member is unset).
		comp.Role, comp.Team = "", setTeamID.String()
		if blocked, notice := r.composerRecipientModelIssue(c, nil, comp, ctx); blocked || notice != nil {
			t.Fatalf("expected team with configured lead model to allow sending, got blocked=%v notice=%+v", blocked, notice)
		}
	})

	// Persisted single-role task session whose role inherited a working model
	// onto session.Config (or session.Roles.Models) must NOT block sending or
	// show a missing-model notice even when the catalog role has no model.
	taskSessID := protocol.NewSessionID()
	overrideSessID := protocol.NewSessionID()
	snap2 := snap
	snap2.Sessions = []protocol.Session{
		{
			ID: taskSessID,
			Config: protocol.SessionConfig{
				Provider: provider,
				Model:    "claude-sonnet",
			},
			Roles: protocol.RoleSnapshot{
				Execution:    protocol.ConversationExecutionTeam,
				SelectedRole: unsetBotID,
				Profiles:     []protocol.RoleProfile{{ID: unsetBotID, Key: "unset-bot", Name: "Unset Bot", Revision: 1}},
			},
		},
		{
			ID: overrideSessID,
			Roles: protocol.RoleSnapshot{
				Execution:    protocol.ConversationExecutionTeam,
				SelectedRole: unsetBotID,
				Profiles:     []protocol.RoleProfile{{ID: unsetBotID, Key: "unset-bot", Name: "Unset Bot", Revision: 1}},
				Models:       map[protocol.RoleID]protocol.RoleModel{unsetBotID: {Provider: provider, Model: "claude-sonnet"}},
			},
		},
	}
	local2 := client.New(&conversationTestTransport{snapshot: snap2})
	if err := local2.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local2.Close() })
	r2, _ := mountSettingsPageFixture(t, local2, shell.Assemble(teamsdesktop.Register))
	r2.initTeams()

	run(func(c *ui.Context) {
		comp.Role, comp.Team = unsetBotID.String(), ""
		if blocked, notice := r2.composerRecipientModelIssue(c, &viewmodel.Conversation{ID: taskSessID.String()}, comp, ctx); blocked || notice != nil {
			t.Fatalf("expected persisted task session with session.Config model to allow sending, got blocked=%v notice=%+v", blocked, notice)
		}
		if blocked, notice := r2.composerRecipientModelIssue(c, &viewmodel.Conversation{ID: overrideSessID.String()}, comp, ctx); blocked || notice != nil {
			t.Fatalf("expected persisted session with session.Roles.Models override to allow sending, got blocked=%v notice=%+v", blocked, notice)
		}
	})
}

func TestSingleRoleSessionSnapshotDropsStaleOverride(t *testing.T) {
	roleID := protocol.NewRoleID()
	provider := protocol.NewProviderID()
	oldModel := protocol.RoleModel{Provider: provider, Model: "claude-opus-5-5"}
	newModel := protocol.RoleModel{Provider: provider, Model: "gemini-3-pro"}
	explicitModel := protocol.RoleModel{Provider: provider, Model: "gpt-5"}

	frozen := protocol.RoleProfile{ID: roleID, Revision: 1, Model: &oldModel}
	updated := protocol.RoleProfile{ID: roleID, Revision: 2, Model: &newModel}

	staleSession := protocol.Session{
		Roles: protocol.RoleSnapshot{
			Execution:    protocol.ConversationExecutionTeam,
			SelectedRole: roleID,
			Profiles:     []protocol.RoleProfile{frozen},
			Models:       map[protocol.RoleID]protocol.RoleModel{roleID: oldModel},
		},
	}
	cleaned := singleRoleSessionSnapshot(staleSession, updated)
	if _, stillHas := cleaned.Models[roleID]; stillHas {
		t.Fatalf("expected stale override matching old role default to be dropped, got %+v", cleaned.Models)
	}

	explicitSession := protocol.Session{
		Roles: protocol.RoleSnapshot{
			Execution:    protocol.ConversationExecutionTeam,
			SelectedRole: roleID,
			Profiles:     []protocol.RoleProfile{frozen},
			Models:       map[protocol.RoleID]protocol.RoleModel{roleID: explicitModel},
		},
	}
	kept := singleRoleSessionSnapshot(explicitSession, updated)
	if got, ok := kept.Models[roleID]; !ok || got.Model != explicitModel.Model {
		t.Fatalf("expected explicit session override to be preserved, got %+v", kept.Models)
	}
}

func TestTeamComposerStaleModelBlocksAndRecovers(t *testing.T) {
	provider := protocol.NewProviderID()
	staleProvider := protocol.NewProviderID()
	staleLeadID := protocol.NewRoleID()
	validLeadID := protocol.NewRoleID()
	staleTeamID := protocol.NewTeamID()
	validTeamID := protocol.NewTeamID()

	snap := protocol.Snapshot{
		Node: protocol.NodeID{1},
		Providers: []protocol.ConversationProvider{{
			ID:           provider,
			Enabled:      true,
			DefaultModel: "new-model",
			Models:       []protocol.ConversationModel{{ID: "new-model"}},
		}},
		Roles: []protocol.RoleProfile{
			{ID: staleLeadID, Key: "stale-lead", Name: "Stale Lead", Revision: 1, Model: &protocol.RoleModel{Provider: staleProvider, Model: "deleted-model"}},
			{ID: validLeadID, Key: "valid-lead", Name: "Valid Lead", Revision: 1, Model: &protocol.RoleModel{Provider: provider, Model: "new-model"}},
		},
		Teams: []protocol.TeamProfile{
			{ID: staleTeamID, Key: "stale-team", Name: "Stale Team", Lead: &staleLeadID, Members: []protocol.RoleID{staleLeadID}, Revision: 1},
			{ID: validTeamID, Key: "valid-team", Name: "Valid Team", Lead: &validLeadID, Members: []protocol.RoleID{validLeadID}, Revision: 1},
		},
	}

	local := client.New(&conversationTestTransport{snapshot: snap})
	if err := local.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	r, _ := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.initTeams()

	windowActions(t, 720, 480)(func(c *ui.Context) {
		// 1. Named Team whose Lead references a deleted/disabled model must be blocked with a notice.
		comp := composer.New(modelKey(provider, "new-model"))
		comp.Team = staleTeamID.String()
		ctx := &composer.Context{Models: []composer.Model{{ID: modelKey(provider, "new-model"), Name: "New Model"}}}
		if blocked, notice := r.composerRecipientModelIssue(c, nil, comp, ctx); !blocked || notice == nil || !notice.Warning {
			t.Fatalf("expected team with deleted lead model to block sending, got blocked=%v notice=%+v", blocked, notice)
		}
	})

	// 2. Ordinary unsent draft in Default Team with stale comp.Model auto-recovers to valid default model.
	cv := &viewmodel.Conversation{ID: "draft/stale-team", Node: snap.Node.String()}
	staleComp := composer.New(modelKey(staleProvider, "deleted-model"))
	staleComp.Team = defaultTeamID
	r.composerInitialized[cv.ID] = true
	var gotCtx *composer.Context
	tester := mountRuntimeTest(t, func(c *ui.Context) {
		gotCtx, _ = r.conversation(c, cv, staleComp)
	}, 720, 480, 1, "", ui.TesterOptions{})
	tester.Frame()
	if staleComp.Model != modelKey(provider, "new-model") {
		t.Fatalf("expected stale default-team draft model to recover to %q, got %q", modelKey(provider, "new-model"), staleComp.Model)
	}
	if gotCtx == nil || gotCtx.SendBlocked {
		t.Fatalf("expected recovered default-team draft to be sendable, got ctx=%+v", gotCtx)
	}

	// 3. Ordinary unsent draft with valid named Team and stale comp.Model is sendable (includeTeamLead parity)
	//    WITHOUT overwriting namedComp.Model to the global default model.
	cv2 := &viewmodel.Conversation{ID: "draft/named-team", Node: snap.Node.String()}
	staleKey := modelKey(staleProvider, "deleted-model")
	namedComp := composer.New(staleKey)
	namedComp.Team = validTeamID.String()
	r.composerInitialized[cv2.ID] = true
	tester2 := mountRuntimeTest(t, func(c *ui.Context) {
		gotCtx, _ = r.conversation(c, cv2, namedComp)
	}, 720, 480, 1, "", ui.TesterOptions{})
	tester2.Frame()
	if namedComp.Model != staleKey {
		t.Fatalf("named-team draft should not overwrite comp.Model with global default: got %q, want %q", namedComp.Model, staleKey)
	}
	if gotCtx == nil || gotCtx.SendBlocked {
		t.Fatalf("expected named team with valid lead model to be sendable, got ctx=%+v", gotCtx)
	}

	// 4. Ordinary unsent single-model draft with stale comp.Model also auto-recovers.
	cv3 := &viewmodel.Conversation{ID: "draft/single-model-stale", Node: snap.Node.String()}
	singleComp := composer.New(staleKey)
	r.composerInitialized[cv3.ID] = true
	tester3 := mountRuntimeTest(t, func(c *ui.Context) {
		gotCtx, _ = r.conversation(c, cv3, singleComp)
	}, 720, 480, 1, "", ui.TesterOptions{})
	tester3.Frame()
	if singleComp.Model != modelKey(provider, "new-model") {
		t.Fatalf("expected stale single-model draft to recover to %q, got %q", modelKey(provider, "new-model"), singleComp.Model)
	}
	if gotCtx == nil || gotCtx.SendBlocked {
		t.Fatalf("expected recovered single-model draft to be sendable, got ctx=%+v", gotCtx)
	}
}

func TestSetSessionTeamRevisionConflictRetriesAndClearsStaleSelection(t *testing.T) {
	provider := protocol.NewProviderID()
	leadID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	sessID := protocol.NewSessionID()
	baseConfig := protocol.DefaultSessionConfig()
	baseConfig.Provider, baseConfig.Model = provider, "model-a"

	initialSession := protocol.Session{
		ID:       sessID,
		Revision: 2,
		Config:   baseConfig,
		Roles:    protocol.DefaultRoleSnapshot(),
	}
	fresherSession := initialSession
	fresherSession.Revision = 3

	attempts := 0
	transport := &conversationTestTransport{
		snapshot: protocol.Snapshot{
			Node: protocol.NodeID{1},
			Providers: []protocol.ConversationProvider{{
				ID:           provider,
				Enabled:      true,
				DefaultModel: "model-a",
				Models:       []protocol.ConversationModel{{ID: "model-a"}},
			}},
			Roles: []protocol.RoleProfile{{
				ID: leadID, Key: "lead", Name: "Lead", Revision: 1,
				Model: &protocol.RoleModel{Provider: provider, Model: "model-a"},
			}},
			Teams: []protocol.TeamProfile{{
				ID: teamID, Key: "team-a", Name: "Team A", Lead: &leadID, Members: []protocol.RoleID{leadID}, Revision: 5,
			}},
			Sessions: []protocol.Session{initialSession},
		},
	}
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "set_session_team" {
			return link.Response{}, false
		}
		attempts++
		payload := req.Command.Data.(protocol.CommandSetSessionExecutionPayload)
		if payload.ExpectedRevision == 2 {
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "session revision changed"}}, true
		}
		updated := fresherSession
		updated.Revision = 4
		updated.Roles = protocol.RoleSnapshot{
			Execution: protocol.ConversationExecutionTeam,
			Team:      &protocol.TeamReference{ID: teamID, Revision: 5},
			Profiles:  []protocol.RoleProfile{{ID: leadID, Key: "lead", Name: "Lead", Revision: 1}},
		}
		return link.Response{Output: protocol.Output{Kind: "session", Data: updated}}, true
	}

	local := client.New(transport)
	if err := local.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	r, _ := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.initTeams()

	drain := func() {
		tester := mountRuntimeTest(t, func(c *ui.Context) {
			runtimeTestFrame(func() {
				for {
					r.mu.Lock()
					if len(r.queue) == 0 {
						r.mu.Unlock()
						break
					}
					pending := r.queue
					r.queue = nil
					r.mu.Unlock()
					for _, fn := range pending {
						fn(c)
					}
				}
			})
		}, 120, 120, 1, "", ui.TesterOptions{})
		r.workers.Wait()
		tester.Frame()
		r.workers.Wait()
		tester.Frame()
	}

	// Case 1: session revision advances while set_session_team is in flight -> retries once and succeeds.
	comp := composer.New(modelKey(provider, "model-a"))
	comp.Team = teamID.String()
	staleTeamRev := uint64(4)
	r.teams.composers[sessID.String()] = &teamComposer{
		composer:  comp,
		revision:  2,
		selecting: true,
		selection: &protocol.TeamSelection{ID: teamID, Revision: &staleTeamRev},
	}
	r.admittedSessions[sessID.String()] = fresherSession

	succeeded := false
	failed := false
	r.withComposerTeam(initialSession, comp, func(protocol.Session) { succeeded = true }, func() { failed = true })
	drain()
	if !succeeded || failed || attempts != 2 {
		t.Fatalf("expected single retry to succeed: succeeded=%v failed=%v attempts=%d", succeeded, failed, attempts)
	}

	// Case 2: persistent revision_conflict with no fresher revision clears selecting/selection instead of looping.
	attempts = 0
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "set_session_team" {
			return link.Response{}, false
		}
		attempts++
		return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "conflict"}}, true
	}
	delete(r.admittedSessions, sessID.String())
	teamRev := uint64(5)
	state := &teamComposer{
		composer:  comp,
		revision:  2,
		selecting: true,
		selection: &protocol.TeamSelection{ID: teamID, Revision: &teamRev},
	}
	r.teams.composers[sessID.String()] = state
	succeeded, failed = false, false
	r.withComposerTeam(initialSession, comp, func(protocol.Session) { succeeded = true }, func() { failed = true })
	drain()
	if succeeded || !failed || attempts != 1 {
		t.Fatalf("expected definite failure without loop: succeeded=%v failed=%v attempts=%d", succeeded, failed, attempts)
	}
	if state.selecting || state.selection != nil {
		t.Fatalf("expected stale selecting/selection cleared on failure, got selecting=%v selection=%+v", state.selecting, state.selection)
	}

	// Case 3: set_session_team returning not_found from server reconciles stale team selection so next send does not loop.
	attempts = 0
	comp.Team = teamID.String()
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "set_session_team" {
			return link.Response{}, false
		}
		attempts++
		return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "team does not exist"}}, true
	}
	r.teams.composers[sessID.String()] = &teamComposer{
		composer:  comp,
		revision:  2,
		selecting: true,
		selection: &protocol.TeamSelection{ID: teamID, Revision: &teamRev},
	}
	succeeded, failed = false, false
	r.withComposerTeam(initialSession, comp, func(protocol.Session) { succeeded = true }, func() { failed = true })
	drain()
	if succeeded || !failed || attempts != 1 {
		t.Fatalf("expected not_found failure without loop: succeeded=%v failed=%v attempts=%d", succeeded, failed, attempts)
	}
	if comp.Team == teamID.String() {
		t.Fatalf("expected deleted team %s to be cleared from composer after server not_found, got %q", teamID, comp.Team)
	}

	// Case 4: local snapshot missing the selected team clears stale composer team/selecting state without looping.
	attempts = 0
	deletedTeamID := protocol.NewTeamID()
	comp.Team = deletedTeamID.String()
	missingState := &teamComposer{
		composer:  comp,
		revision:  2,
		selecting: true,
		selection: &protocol.TeamSelection{ID: deletedTeamID, Revision: &teamRev},
	}
	r.teams.composers[sessID.String()] = missingState
	succeeded, failed = false, false
	r.withComposerTeam(initialSession, comp, func(protocol.Session) { succeeded = true }, func() { failed = true })
	drain()
	if succeeded || !failed || attempts != 0 {
		t.Fatalf("expected local not_found failure without server call: succeeded=%v failed=%v attempts=%d", succeeded, failed, attempts)
	}
	if comp.Team == deletedTeamID.String() {
		t.Fatalf("expected deleted team %s to be cleared from composer after local not_found, got %q", deletedTeamID, comp.Team)
	}
	if missingState.selecting || missingState.selection != nil {
		t.Fatalf("expected stale selecting/selection cleared on local not_found, got selecting=%v selection=%+v", missingState.selecting, missingState.selection)
	}
}

func TestJSONRoundTrippedDirectoryRoleAndDefaultGroupNeverSendSetSessionTeam(t *testing.T) {
	roleID := protocol.NewRoleID()
	roleProfile := protocol.RoleProfile{ID: roleID, Key: "general-assistant", Name: "通用助手", Revision: 1}

	// Simulate wire JSON deserialization where ConversationAssociation.Directory (json:"-") is empty.
	roleSession := protocol.Session{
		ID:       protocol.NewSessionID(),
		Revision: 2,
		Association: &protocol.ConversationAssociation{
			Namespace: "sailry",
			Kind:      "bot_desk",
			ID:        roleID.String(),
		},
		Roles: protocol.RoleSnapshot{
			Profiles: []protocol.RoleProfile{roleProfile},
		},
	}
	if !isDirectoryRoleSession(roleSession) {
		t.Fatal("expected JSON-deserialized directory role session (Directory==\"\") to match isDirectoryRoleSession")
	}
	if isFixedRosterSession(roleSession) {
		t.Fatal("directory role session allows member model updates and must not be marked fixed-roster")
	}

	defaultGroupSession := protocol.Session{
		ID:       protocol.NewSessionID(),
		Revision: 1,
		Association: &protocol.ConversationAssociation{
			Namespace: "sailry",
			Kind:      "squad_desk",
			ID:        "default",
		},
		Roles: protocol.RoleSnapshot{
			Execution: protocol.ConversationExecutionTeam,
		},
	}
	if !isDefaultDirectoryTeamSession(defaultGroupSession) || !isFixedRosterSession(defaultGroupSession) {
		t.Fatal("expected JSON-deserialized default group session (Directory==\"\") to match isDefaultDirectoryTeamSession and isFixedRosterSession")
	}
	ordinaryModelSession := protocol.Session{
		ID:       protocol.NewSessionID(),
		Revision: 1,
		Association: &protocol.ConversationAssociation{
			Namespace: "studio",
			Kind:      "docs",
			ID:        "default",
		},
		Roles: protocol.RoleSnapshot{
			Execution: protocol.ConversationExecutionModel,
		},
	}
	if isDefaultDirectoryTeamSession(ordinaryModelSession) || isFixedRosterSession(ordinaryModelSession) {
		t.Fatal("ordinary model-mode session with ID=\"default\" must not match default directory team session")
	}

	// Verify withComposerTeam never emits set_session_team for the JSON-deserialized role session,
	// even when selecting=true or comp.Role differs.
	var sentTeamCalls int
	transport := &conversationTestTransport{
		snapshot: protocol.Snapshot{
			Node:     protocol.NodeID{1},
			Roles:    []protocol.RoleProfile{roleProfile},
			Sessions: []protocol.Session{roleSession},
		},
		handle: func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind == "set_session_team" {
				sentTeamCalls++
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "the contact determines its own conversation roster"}}, true
			}
			return link.Response{}, false
		},
	}
	local := client.New(transport)
	if err := local.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	r, _ := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.initTeams()
	comp := composer.New(roleSession.ID.String())
	comp.Role = roleID.String()
	r.teams.composers[roleSession.ID.String()] = &teamComposer{
		composer:  comp,
		revision:  2,
		selecting: true,
	}
	succeeded, failed := false, false
	r.withComposerTeam(roleSession, comp, func(protocol.Session) { succeeded = true }, func() { failed = true })
	if sentTeamCalls != 0 || !succeeded || failed {
		t.Fatalf("directory role session must not send set_session_team: sent=%d succeeded=%v failed=%v", sentTeamCalls, succeeded, failed)
	}
}
