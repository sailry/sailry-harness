package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/turso"
)

type squadWorkFixture struct {
	t       *testing.T
	ctx     context.Context
	db      *sql.Conn
	storage *Store
	node    protocol.NodeID
	now     time.Time
	team    protocol.TeamProfile
	work    protocol.ProjectTaskWork
}

func withSquadWork(t *testing.T, configure func(*protocol.TeamProfile), check func(*squadWorkFixture)) {
	t.Helper()
	storage, node, source, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	// The fixture is private to this test. Run assertions and commands on the
	// test goroutine so a failed assertion can return directly to testing.
	connector, err := turso.Connector(storage.Node.Path(), false)
	if err != nil {
		t.Fatal(err)
	}
	pool := sql.OpenDB(connector)
	defer pool.Close()
	db, err := pool.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, "ROLLBACK")
	if err := func() error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owned := WithUser(ctx, owner)
		proj, err := projectTaskFixtureProject(t, owned, db, owner, protocol.ProjectVisibilityShared)
		if err != nil {
			return err
		}
		template, _, err := installTeamTemplate(owned, db, "delivery-squad")
		if err != nil {
			return err
		}
		team := template.Data.(protocol.TeamProfile)
		team.Model = &protocol.RoleModel{Provider: source.Config.Provider, Model: source.Config.Model}
		if configure != nil {
			configure(&team)
		}
		team, err = putTeam(owned, db, team, team.Revision)
		if err != nil {
			return err
		}
		f := &squadWorkFixture{t: t, ctx: owned, db: db, storage: storage, node: node, now: now, team: team}
		work := protocol.NewRequestID()
		out := f.command("start_project_task", &protocol.StartProjectTaskInput{Task: &work, Project: proj.ID, Team: &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}, Message: "Check the release."})
		f.work = out.Data.(protocol.ProjectTaskWork)
		check(f)
		return nil
	}(); err != nil {
		t.Fatal(err)
	}
}

func (f *squadWorkFixture) command(kind string, data any) protocol.Output {
	f.t.Helper()
	out, err := queueFixtureCommand(f.ctx, f.db, f.storage, f.node, kind, data, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *squadWorkFixture) flow() *protocol.TeamFlowRun {
	f.t.Helper()
	flow, err := ReadTeamFlow(f.ctx, f.db, *f.work.Session, f.work.Turn)
	if err != nil {
		f.t.Fatal(err)
	}
	return flow
}

func (f *squadWorkFixture) claim() *AgentInvocation {
	f.t.Helper()
	flow := f.flow()
	turn := flow.Attempts[len(flow.Attempts)-1].Turn
	inv, _, err := claimAgentInvocation(f.ctx, f.db, turn, f.now)
	if err != nil || inv == nil {
		f.t.Fatalf("claim %v: %v, %v", turn, inv, err)
	}
	if err := queueFixtureInput(f.ctx, f.db, flow.Session, turn, f.now); err != nil {
		f.t.Fatal(err)
	}
	return inv
}

func (f *squadWorkFixture) finish(inv *AgentInvocation, passed bool) {
	f.t.Helper()
	if err := ReportTeamStep(f.ctx, f.db, inv.Turn.ID, passed, "Step evidence."); err != nil {
		f.t.Fatal(err)
	}
	f.now = f.now.Add(time.Second)
	if _, _, err := FinishTurn(f.ctx, f.db, inv.Turn.ID, protocol.ConversationStatusCompleted, nil, f.now); err != nil {
		f.t.Fatal(err)
	}
}

func TestRemovingSquadMembersRepairsProcedures(t *testing.T) {
	t.Parallel()
	withSquadWork(t, nil, func(f *squadWorkFixture) {
		team := f.team
		for _, id := range []protocol.RoleID{team.Members[2], team.Lead, team.Members[1]} {
			role, err := readUserConfiguration[protocol.RoleProfile](f.ctx, f.db, "roles", id.String())
			if err != nil {
				t.Fatal(err)
			}
			_, events, err := ExecuteTeamCommand(f.ctx, f.db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: id, ExpectedRevision: role.Revision}})
			if err != nil {
				t.Fatal(err)
			}
			updated := events[0].Data.(protocol.EventRoleRemovedPayload).Teams
			if len(updated) != 1 || slices.Contains(updated[0].Members, id) || updated[0].Lead == id {
				t.Fatalf("stale squad membership: %+v", updated)
			}
			team = updated[0]
			if len(team.Members) == 0 && team.Flow != nil {
				t.Fatalf("empty squad retains a flow: %+v", team)
			}
			if _, err := putTeam(f.ctx, f.db, team, team.Revision); err != nil {
				t.Fatalf("cannot save repaired squad: %v", err)
			}
		}
	})
}

func TestUnavailableFrozenStepAwaitsDecision(t *testing.T) {
	t.Parallel()
	withSquadWork(t, nil, func(f *squadWorkFixture) {
		lead := f.claim()
		flow := f.flow()
		// Older squad profiles could freeze a step whose Bot was removed.
		flow.Steps[0].Role = protocol.NewRoleID()
		body, err := encode(flow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.db.ExecContext(f.ctx, "UPDATE team_flow_runs SET body=?2 WHERE root=?1", flow.Turn.String(), body); err != nil {
			t.Fatal(err)
		}
		f.finish(lead, true)
		updated := f.flow()
		last := updated.Attempts[len(updated.Attempts)-1]
		if updated.Status != protocol.TeamFlowAwaitingDecision || updated.Current != 0 || last.Status != "failed" || !strings.Contains(last.Result, "roster") {
			t.Fatalf("unavailable step stranded the original turn: %+v", updated)
		}
		session, err := ReadSession(f.ctx, f.db, flow.Session)
		if err != nil {
			t.Fatal(err)
		}
		out := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{Session: flow.Session, ExpectedRevision: session.Revision, Message: protocol.ConversationInput{Text: "Discuss the missing member."}})
		if turn := out.Data.(protocol.QueuedTurn); turn.ID == (protocol.TurnID{}) {
			t.Fatal("session did not admit another turn")
		}
	})
}
