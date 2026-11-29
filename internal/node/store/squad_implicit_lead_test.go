package store

import (
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSquadImplicitLeadPreservesProjectExecution(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		for _, procedure := range []bool{false, true} {
			t.Run(fmt.Sprintf("explicit=%t/flow=%t", explicit, procedure), func(t *testing.T) {
				t.Parallel()
				withSquadWork(t, func(team *protocol.TeamProfile) {
					if !procedure {
						team.Flow = nil
					}
					team.Members[0], team.Members[1] = team.Members[1], team.Members[0]
					team.Lead = protocol.RoleID{}
					if explicit {
						team.Lead = team.Members[0]
					}
				}, func(f *squadWorkFixture) {
					inv, _, err := claimAgentInvocation(f.ctx, f.db, *f.work.Turn, f.now)
					if err != nil || inv == nil {
						t.Fatalf("cannot claim project work: %v", err)
					}
					if inv.Turn.Roles.Profiles[0].ReadOnly != true {
						t.Fatal("fixture must have a read-only first member")
					}
					check := func(turn protocol.QueuedTurn) {
						t.Helper()
						if got := turn.Config.Mode == protocol.WorkModePlan; got != explicit {
							t.Errorf("mode %v with explicit lead %v", turn.Config.Mode, explicit)
						}
						if !explicit && !procedure && !DelegationAvailable(inv.Session, turn) {
							t.Errorf("legacy squad cannot delegate from %v", turn.ID)
						}
					}
					check(inv.Turn)
					if procedure {
						return
					}
					if err := queueFixtureInput(f.ctx, f.db, inv.Session.ID, inv.Turn.ID, f.now); err != nil {
						t.Fatal(err)
					}
					if _, _, err := FinishTurn(f.ctx, f.db, inv.Turn.ID, protocol.ConversationStatusCompleted, nil, f.now); err != nil {
						t.Fatal(err)
					}
					page, err := ListProjectTaskWork(f.ctx, f.db, protocol.ListProjectTaskWorkInput{Task: &f.work.ID}, nil)
					if err != nil || len(page.Tasks) != 1 || page.Tasks[0].Session == nil || *page.Tasks[0].Session != inv.Session.ID {
						t.Fatalf("missing project execution: %+v %v", page, err)
					}
					second := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: inv.Session.ID, ExpectedRevision: inv.Session.Revision, Message: protocol.ConversationInput{Text: "Continue the change."}})
					check(second.Data.(protocol.QueuedTurn))
				})
			})
		}
	}
}
