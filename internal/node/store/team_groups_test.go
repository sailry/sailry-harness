package store

import (
	"database/sql"
	"errors"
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
