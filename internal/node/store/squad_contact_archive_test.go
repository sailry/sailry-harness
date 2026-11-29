package store

import (
	"database/sql"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRemovingSquadSettlesArchivedDiscussionFlowsAndPreservesProjectWork(t *testing.T) {
	t.Parallel()
	withSquadWork(t, nil, func(f *squadWorkFixture) {
		projectFlow := f.flow()
		projectSession, err := ReadSession(f.ctx, f.db, projectFlow.Session)
		if err != nil {
			t.Fatal(err)
		}
		draft := protocol.DefaultConversationStart()
		draft.Config, draft.UseExplicitConfig = &projectSession.Config, true
		draft.Execution, draft.Team = protocol.ConversationExecutionTeam, &protocol.TeamSelection{ID: f.team.ID}
		draft.Message.Text = "Plan the next release."
		first := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
		lead, _, err := claimAgentInvocation(f.ctx, f.db, first.ID, f.now)
		if err != nil || lead == nil {
			t.Fatalf("claim squad lead: %+v, %v", lead, err)
		}
		if err = queueFixtureInput(f.ctx, f.db, first.Session, first.ID, f.now); err != nil {
			t.Fatal(err)
		}
		f.finish(lead, true)
		next, err := ReadTeamFlow(f.ctx, f.db, first.Session, &first.ID)
		if err != nil {
			t.Fatal(err)
		}
		member := next.Attempts[len(next.Attempts)-1].Turn
		s, err := ReadSession(f.ctx, f.db, first.Session)
		if err != nil {
			t.Fatal(err)
		}
		second := f.command("queue_turn", &protocol.CommandQueueTurnPayload{Session: s.ID, ExpectedRevision: s.Revision, AutoStart: true, Message: protocol.ConversationInput{Text: "Prepare another release."}}).Data.(protocol.QueuedTurn)

		// Existing discussions can contain a previously admitted procedure.
		// Bind the historical session after its real turns have been queued.
		association := protocol.ConversationAssociation{Namespace: "fixture-module", Kind: "delivery", Directory: DirectoryTeam, ID: f.team.ID.String()}
		if err := insertSessionAssociation(f.ctx, f.db, first.Session, association); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(37 * time.Hour)
		command := protocol.Command{Kind: "remove_team", Data: &protocol.CommandRemoveTeamPayload{Team: f.team.ID, ExpectedRevision: f.team.Revision}}
		if _, _, err = ExecuteTeamCommandAt(f.ctx, f.db, command, f.now); err != nil {
			t.Fatal(err)
		}
		archived, err := ReadSession(f.ctx, f.db, first.Session)
		if err != nil || !archived.Archived {
			t.Fatalf("discussion was not archived: %+v, %v", archived, err)
		}
		for _, pair := range []struct{ root, turn protocol.TurnID }{{first.ID, member}, {second.ID, second.ID}} {
			flow, err := ReadTeamFlow(f.ctx, f.db, first.Session, &pair.root)
			if err != nil {
				t.Fatal(err)
			}
			last := flow.Attempts[len(flow.Attempts)-1]
			var active sql.NullString
			if err = f.db.QueryRowContext(f.ctx, "SELECT active_turn FROM team_flow_runs WHERE root=?1", pair.root.String()).Scan(&active); err != nil {
				t.Fatal(err)
			}
			if flow.Status != protocol.TeamFlowAwaitingDecision || last.Status != "failed" || last.Turn != pair.turn || active.Valid {
				t.Fatalf("archived flow still owns an active turn: %+v, %v", flow, active)
			}
			run, err := ReadAgentRun(f.ctx, f.db, pair.turn)
			if err != nil || run.Status != protocol.ConversationStatusCancelled || run.FinishedMs == nil || *run.FinishedMs != f.now.UnixMilli() {
				t.Fatalf("turn was not cancelled at archive time: %+v, %v", run, err)
			}
			_, err = queueFixtureCommand(f.ctx, f.db, f.storage, f.node, protocol.ControlTeamFlow, &protocol.CommandControlTeamFlowPayload{Session: first.Session, Turn: flow.Turn, ExpectedRevision: flow.Revision, Step: flow.Current, Action: "retry"}, f.now)
			if !contactAdmissionDenied(err) {
				t.Fatalf("control on archived history: %v", err)
			}
		}
		if after := f.flow(); after.Status != protocol.TeamFlowRunning || after.Revision != projectFlow.Revision {
			t.Fatalf("independent project execution changed: %+v", after)
		}
		f.finish(f.claim(), true)
		if after := f.flow(); after.Current != 0 || after.Status != protocol.TeamFlowRunning {
			t.Fatalf("independent project failed to continue: %+v", after)
		}
	})
}
