package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTeamLeadModelInheritanceAndMemberModelIsolation(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := context.Background()

	leadRole := protocol.DefaultRoleProfile()
	leadRole.ID, leadRole.Key, leadRole.Name = protocol.NewRoleID(), "lead", "Lead"
	leadRole.Model = &protocol.RoleModel{Provider: base.Config.Provider, Model: base.Config.Model}

	unsetMember := protocol.DefaultRoleProfile()
	unsetMember.ID, unsetMember.Key, unsetMember.Name = protocol.NewRoleID(), "worker", "Worker"
	unsetMember.Model = nil

	customMember := protocol.DefaultRoleProfile()
	customMember.ID, customMember.Key, customMember.Name = protocol.NewRoleID(), "reviewer", "Reviewer"
	customMember.Model = nil

	var secondProvider protocol.ProviderID
	var team protocol.TeamProfile
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		second := protocol.DefaultConversationProvider()
		second.ID = protocol.NewProviderID()
		second.Name = "Second"
		second.Endpoint = "https://second.example.test/v1"
		second.Api = protocol.ConversationModelApiResponses
		second.Authentication = protocol.AuthenticationApiKey
		second.Enabled = true
		model := protocol.DefaultConversationModel()
		model.ID, model.Context, model.Output, model.Tools = "lead-override", 128000, 16384, true
		second.Models = []protocol.ConversationModel{model}
		second.DefaultModel = model.ID
		secret := protocol.NewSecret("second-key")
		out, _, err := ExecuteProviderCommand(ctx, db, node, protocol.Request{Command: protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{
			Provider: second, Secret: &secret,
		}}}, nil)
		if err != nil {
			return err
		}
		secondProvider = out.Data.(protocol.ConversationProvider).ID

		if leadRole, err = putRole(ctx, db, leadRole, 0); err != nil {
			return err
		}
		if unsetMember, err = putRole(ctx, db, unsetMember, 0); err != nil {
			return err
		}
		if customMember, err = putRole(ctx, db, customMember, 0); err != nil {
			return err
		}
		team = protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "squad", "Squad"
		team.Members = []protocol.RoleID{leadRole.ID, unsetMember.ID, customMember.ID}
		team.Lead = &leadRole.ID
		team.MemberModels = map[protocol.RoleID]protocol.RoleModel{
			leadRole.ID:     {Provider: secondProvider, Model: "lead-override"},
			customMember.ID: {Provider: base.Config.Provider, Model: base.Config.Model},
		}
		team, err = putTeam(ctx, db, team, 0)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	err = storage.Node.Read(ctx, func(db *sql.Conn) error {
		sel := &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}
		roles, err := CaptureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, sel, nil)
		if err != nil {
			return err
		}
		// Lead uses team's MemberModels override.
		if got := roles.Models[leadRole.ID]; got.Provider != secondProvider || got.Model != "lead-override" {
			t.Fatalf("lead model = %+v, want lead-override", got)
		}
		// Unset member inherits Lead's effective model.
		if got := roles.Models[unsetMember.ID]; got.Provider != secondProvider || got.Model != "lead-override" {
			t.Fatalf("unset member model = %+v, want lead's model lead-override", got)
		}
		// Explicitly configured member keeps its team-scoped override.
		if got := roles.Models[customMember.ID]; got.Provider != base.Config.Provider || got.Model != base.Config.Model {
			t.Fatalf("custom member model = %+v, want %s", got, base.Config.Model)
		}
		// Single-chat role profile must remain unpolluted by team MemberModels.
		storedLead, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", leadRole.ID.String())
		if err != nil || storedLead == nil || storedLead.Model == nil || storedLead.Model.Model != base.Config.Model {
			t.Fatalf("team MemberModels polluted standalone Bot role: %+v, err=%v", storedLead, err)
		}
		// configureSessionTeam applies Lead's model to the session config.
		cfg, err := configureSessionTeam(ctx, db, base.Config, sel)
		if err != nil {
			return err
		}
		if cfg.Provider != secondProvider || cfg.Model != "lead-override" {
			t.Fatalf("configureSessionTeam = %s/%s, want %s/lead-override", cfg.Provider, cfg.Model, secondProvider)
		}
		// Unified resolveTeamMemberModel precedence: Team.MemberModels > Role.Model > Team Lead.
		if got, err := resolveTeamMemberModel(ctx, db, &team, customMember.ID, nil); err != nil || got == nil || got.Model != base.Config.Model {
			t.Fatalf("team member override = %+v, err=%v, want %s", got, err, base.Config.Model)
		}
		if got, err := resolveTeamMemberModel(ctx, db, &team, unsetMember.ID, nil); err != nil || got == nil || got.Model != "lead-override" {
			t.Fatalf("unset team member = %+v, err=%v, want lead-override", got, err)
		}
		// Standalone Bot (team == nil) uses Role.Model only.
		if got, err := resolveTeamMemberModel(ctx, db, nil, leadRole.ID, nil); err != nil || got == nil || got.Model != base.Config.Model {
			t.Fatalf("standalone bot with Role.Model = %+v, err=%v, want %s", got, err, base.Config.Model)
		}
		if got, err := resolveTeamMemberModel(ctx, db, nil, unsetMember.ID, nil); err != nil || got != nil {
			t.Fatalf("standalone bot without Role.Model = %+v, err=%v, want nil", got, err)
		}

		// CaptureGroupSpeakerRoles must capture ALL members' effective models and
		// local providers so Group Lead can spawn_agent(role: "<member>") across providers.
		speakerSnap, err := CaptureGroupSpeakerRoles(ctx, db, node, sel, team.MemberModels, leadRole.ID)
		if err != nil {
			return err
		}
		if got := speakerSnap.Models[customMember.ID]; got.Provider != base.Config.Provider || got.Model != base.Config.Model {
			t.Fatalf("CaptureGroupSpeakerRoles customMember model = %+v, want %s", got, base.Config.Model)
		}
		if got := speakerSnap.Models[unsetMember.ID]; got.Provider != secondProvider || got.Model != "lead-override" {
			t.Fatalf("CaptureGroupSpeakerRoles unsetMember model = %+v, want lead-override", got)
		}
		if len(speakerSnap.Providers) != 2 {
			t.Fatalf("CaptureGroupSpeakerRoles providers len = %d, want 2 (both lead and member providers)", len(speakerSnap.Providers))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// StartModuleSession with draft.Role != nil and credentialed providers must
	// honor draft.Models[role] > role.Model > defaults (regression for zero NodeID bug).
	err = storage.Node.Write(ctx, func(db *sql.Conn) error {
		draft := protocol.DefaultConversationStart()
		draft.Execution = protocol.ConversationExecutionTeam
		draft.Role = &protocol.RoleReference{ID: customMember.ID, Revision: customMember.Revision}
		draft.Models = map[protocol.RoleID]protocol.RoleModel{
			customMember.ID: {Provider: secondProvider, Model: "lead-override"},
		}
		sid, _, err := StartModuleSession(ctx, db, node, storage.Profile, "mod/test", draft, "", now)
		if err != nil {
			return err
		}
		sess, err := ReadSession(ctx, db, sid)
		if err != nil {
			return err
		}
		if sess.Config.Provider != secondProvider || sess.Config.Model != "lead-override" {
			t.Fatalf("StartModuleSession role+Models = %s/%s, want %s/lead-override", sess.Config.Provider, sess.Config.Model, secondProvider)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTeamOverridesReplaceStaleRoleModels(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		second, name, err := addFixtureProviderModel(ctx, db, base.Config, "worker")
		if err != nil {
			return err
		}
		// Simulate standalone selections whose providers or models disappeared after saving.
		saveStaleRole := func(role protocol.RoleProfile) (protocol.RoleProfile, error) {
			model := role.Model
			role.Model = nil
			role, err := putRole(ctx, db, role, 0)
			if err != nil {
				return role, err
			}
			role.Model = model
			body, err := encode(role)
			if err != nil {
				return role, err
			}
			_, err = db.ExecContext(ctx, "UPDATE roles SET body=?1 WHERE id=?2", body, role.ID.String())
			return role, err
		}
		lead := protocol.DefaultRoleProfile()
		lead.ID, lead.Name, lead.Key = protocol.NewRoleID(), "Lead", "lead"
		lead.Model = &protocol.RoleModel{Provider: base.Config.Provider, Model: "retired"}
		lead, err = saveStaleRole(lead)
		if err != nil {
			return err
		}
		worker := protocol.DefaultRoleProfile()
		worker.ID, worker.Name, worker.Key = protocol.NewRoleID(), "Worker", "worker"
		worker.Model = &protocol.RoleModel{Provider: protocol.NewProviderID(), Model: "missing"}
		worker, err = saveStaleRole(worker)
		if err != nil {
			return err
		}
		team := protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "mixed", "Mixed"
		team.Lead, team.Members = &lead.ID, []protocol.RoleID{lead.ID, worker.ID}
		team.MemberModels = map[protocol.RoleID]protocol.RoleModel{
			lead.ID:   {Provider: base.Config.Provider, Model: base.Config.Model},
			worker.ID: {Provider: second, Model: name},
		}
		team, err = putTeam(ctx, db, team, 0)
		if err != nil {
			return err
		}
		sel := &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}
		_, err = queueFixtureCommand(ctx, db, storage, node, "set_session_team", &protocol.CommandSetSessionExecutionPayload{
			Session: base.ID, ExpectedRevision: base.Revision, Execution: protocol.ConversationExecutionTeam, Team: sel,
		}, now)
		if err != nil {
			t.Errorf("switch team: %v", err)
		}
		draft := protocol.DefaultConversationStart()
		draft.Execution, draft.Team = protocol.ConversationExecutionTeam, sel
		draft.Config, draft.UseExplicitConfig = &base.Config, true
		draft.Message.Text = "Review"
		if _, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now); err != nil {
			t.Errorf("start with team: %v", err)
		}
		roles, err := CaptureGroupSpeakerRoles(ctx, db, node, sel, nil, worker.ID)
		if err != nil {
			return err
		}
		cfg, _, err := groupRoleConfig(base.Config, roles, worker)
		if err != nil || cfg.Provider != second || cfg.Model != name || len(roles.Providers) != 2 {
			t.Fatalf("worker did not use its team channel: %v", err)
		}
		if _, err := AssignSessionMemberModel(ctx, db, node, roles, worker.ID, nil); !isFault(err, protocol.ErrorCodeNotConfigured) {
			t.Fatalf("removing the override should expose the missing channel: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
