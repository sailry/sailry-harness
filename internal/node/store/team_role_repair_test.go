package store

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRemoveRoleRepairsAllDanglingReferencesInAffectedSquads(t *testing.T) {
	t.Parallel()
	withSquadWork(t, nil, func(f *squadWorkFixture) {
		removed, first, second := f.team.Members[0], f.team.Members[1], f.team.Members[2]
		missing := protocol.NewRoleID()
		for _, tc := range []struct {
			key     string
			members []protocol.RoleID
			lead    protocol.RoleID
			actor   protocol.RoleID
		}{
			{"member", []protocol.RoleID{missing, first, removed, second}, missing, missing},
			{"lead-only", []protocol.RoleID{first, missing, second}, removed, missing},
			{"step-only", []protocol.RoleID{first, second, missing}, missing, removed},
			{"unrelated", []protocol.RoleID{first, missing, second}, missing, missing},
		} {
			team := protocol.DefaultTeamProfile()
			team.ID, team.Key, team.Name, team.Revision = protocol.NewTeamID(), tc.key, tc.key, 9
			team.Members, team.Lead = tc.members, tc.lead
			team.Flow = &protocol.TeamFlow{Steps: []protocol.TeamFlowStep{
				{Kind: protocol.TeamFlowImplement, Role: tc.actor},
				{Kind: protocol.TeamFlowReview, Role: second},
				{Kind: protocol.TeamFlowTest, Role: missing},
			}, MaxRounds: 2}
			if err := writeTeam(f.ctx, f.db, team); err != nil {
				t.Fatal(err)
			}
		}
		role, err := readUserConfiguration[protocol.RoleProfile](f.ctx, f.db, "roles", removed.String())
		if err != nil || role == nil {
			t.Fatalf("read role: %v, %v", role, err)
		}
		_, events, err := ExecuteTeamCommand(f.ctx, f.db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: removed, ExpectedRevision: role.Revision}})
		if err != nil {
			t.Fatal(err)
		}
		changed := events[0].Data.(protocol.EventRoleRemovedPayload).Teams
		if len(changed) != 4 {
			t.Fatalf("expected the original squad and three affected legacy squads, got %+v", changed)
		}
		teams, err := ReadTeams(f.ctx, f.db)
		if err != nil {
			t.Fatal(err)
		}
		for _, team := range teams {
			switch team.Key {
			case f.team.Key:
				continue
			case "unrelated":
				if team.Revision != 9 || team.Lead != missing || !slices.Contains(team.Members, missing) {
					t.Fatalf("rewrote unrelated legacy squad: %+v", team)
				}
			default:
				if team.Revision != 10 || !slices.Equal(team.Members, []protocol.RoleID{first, second}) || team.EffectiveLead() != first {
					t.Fatalf("unrepaired roster: %+v", team)
				}
				if team.Flow == nil || team.Flow.MaxRounds != 2 || !slices.Equal(team.Flow.Steps, []protocol.TeamFlowStep{
					{Kind: protocol.TeamFlowImplement, Role: first},
					{Kind: protocol.TeamFlowReview, Role: second},
					{Kind: protocol.TeamFlowTest, Role: first},
				}) {
					t.Fatalf("unrepaired procedure: %+v", team.Flow)
				}
				if _, err := putTeam(f.ctx, f.db, team, team.Revision); err != nil {
					t.Fatalf("saving repaired squad: %v", err)
				}
			}
		}
	})
}
