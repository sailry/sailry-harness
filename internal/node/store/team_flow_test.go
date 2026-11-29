package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSquadFlowCapsProjectWorkAndRecoversStepControls(t *testing.T) {
	t.Parallel()
	storage, node, source, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var actor protocol.User
	var task protocol.ProjectTaskWork
	var team protocol.TeamProfile
	workID := protocol.NewRequestID()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		actor, err = LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owned := WithUser(ctx, actor)
		proj, err := projectTaskFixtureProject(t, owned, db, actor, protocol.ProjectVisibilityShared)
		if err != nil {
			return err
		}
		team = protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "release", "Release"
		team.Model = &protocol.RoleModel{Provider: source.Config.Provider, Model: source.Config.Model}
		for _, key := range []string{"developer", "reviewer"} {
			role := protocol.DefaultRoleProfile()
			role.ID, role.Key, role.Name = protocol.NewRoleID(), key, key
			saved, err := putRole(owned, db, role, 0)
			if err != nil {
				return err
			}
			team.Members = append(team.Members, saved.ID)
		}
		team.Flow = &protocol.TeamFlow{Steps: []protocol.TeamFlowStep{
			{Kind: protocol.TeamFlowImplement, Role: team.Members[0]},
			{Kind: protocol.TeamFlowReview, Role: team.Members[1]},
			{Kind: protocol.TeamFlowTest, Role: team.Members[1]},
		}, MaxRounds: 1}
		team, err = putTeam(owned, db, team, 0)
		if err != nil {
			return err
		}
		request := protocol.NewRequest(node, protocol.Command{Kind: "start_project_task", Data: &protocol.StartProjectTaskInput{
			Task: &workID, Project: proj.ID, Team: &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}, Message: "Check the release."}})
		raw, err := json.Marshal(request)
		if err != nil {
			return err
		}
		if _, err = admission.Admit(owned, db, node, request, raw); err != nil {
			return err
		}
		out, _, err := ExecuteAgentCommand(owned, db, node, storage.Profile, node, request, now)
		if err == nil {
			task = out.Data.(protocol.ProjectTaskWork)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	owned := WithUser(ctx, actor)
	read := func() *protocol.TeamFlowRun {
		t.Helper()
		var flow *protocol.TeamFlowRun
		if err := storage.Node.Read(owned, func(db *sql.Conn) error {
			page, err := ListProjectTaskWork(owned, db, protocol.ListProjectTaskWorkInput{Task: &workID}, nil)
			if err != nil {
				return err
			}
			if len(page.Tasks) != 1 || page.Tasks[0].Flow == nil {
				t.Fatalf("flow missing from work: %+v", page)
			}
			task = page.Tasks[0]
			flow, err = ReadTeamFlow(owned, db, *task.Session, nil)
			if err == nil && (flow.Revision != task.Flow.Revision || flow.Turn != *task.Turn) {
				t.Fatalf("project flow and history diverge: %+v, %+v", flow, task)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return flow
	}
	settle := func(passed bool, result string) {
		t.Helper()
		flow := read()
		turn := flow.Attempts[len(flow.Attempts)-1].Turn
		now = now.Add(time.Second)
		if err := storage.Node.Write(owned, func(db *sql.Conn) error {
			inv, _, err := claimAgentInvocation(owned, db, turn, now)
			if err != nil {
				return err
			}
			if inv == nil || inv.Turn.Roles.FlowStep == nil {
				t.Fatalf("failed to claim captured squad actor for %s", turn)
			}
			if err := ReportTeamStep(owned, db, turn, passed, result); err != nil {
				return err
			}
			_, _, err = FinishTurn(owned, db, turn, protocol.ConversationStatusCompleted, nil, now.Add(time.Millisecond))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	control := func(flow *protocol.TeamFlowRun, act string, step int, role *protocol.RoleID) error {
		t.Helper()
		return storage.Node.Write(owned, func(db *sql.Conn) error {
			_, _, err := controlTeamFlow(owned, db, node, protocol.CommandControlTeamFlowPayload{
				Session: flow.Session, Turn: flow.Turn, ExpectedRevision: flow.Revision, Action: act, Step: step, Role: role,
			}, now)
			return err
		})
	}
	if task.Flow == nil || task.Flow.Current != -1 {
		t.Fatalf("task did not start with the squad lead: %+v", task)
	}
	settle(true, "Implement, review, test.")
	settle(true, "Implemented.")
	settle(false, "Missing regression case.")
	waiting := read()
	if waiting.Status != protocol.TeamFlowAwaitingDecision || waiting.Current != 1 || waiting.Round != 1 || task.State != protocol.ProjectTaskWorkSubmitted || task.Detail != "Missing regression case." {
		t.Fatalf("round cap lost decision: %+v, %+v", waiting, task)
	}
	outsider := protocol.NewRoleID()
	if err := control(waiting, "reassign", 1, &outsider); err == nil {
		t.Fatal("accepted nonmember as reviewer")
	}
	if err := control(waiting, "reassign", 1, &team.Members[0]); err != nil {
		t.Fatal(err)
	}
	if err := control(waiting, "skip", 1, nil); err == nil {
		t.Fatal("accepted a stale control")
	} else if f, ok := errors.AsType[*protocol.Fault](err); !ok || f.Code != protocol.ErrorCodeRevisionConflict {
		t.Fatalf("unexpected stale revision: %v", err)
	}
	settle(false, "Still missing.")
	if err := control(read(), "skip", 1, nil); err != nil {
		t.Fatal(err)
	}
	settle(true, "Tests passed.")
	finished := read()
	if finished.Status != protocol.TeamFlowCompleted || finished.Attempts[len(finished.Attempts)-2].Status != "skipped" {
		t.Fatalf("owner skip did not advance: %+v", finished)
	}
	if err := control(finished, "retry", 2, nil); err != nil {
		t.Fatal(err)
	}
	settle(true, "Tests passed on retry.")
	if flow := read(); flow.Status != protocol.TeamFlowCompleted || flow.Attempts[len(flow.Attempts)-1].Result != "Tests passed on retry." {
		t.Fatalf("retry: %+v", flow)
	}
	// A control selected before settlement takes precedence over automatic
	// failure routing. A second conflicting command cannot admit another turn.
	if err := control(read(), "retry", 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := control(read(), "retry", 0, nil); err != nil {
		t.Fatal(err)
	}
	if err := control(read(), "skip", 1, nil); err == nil {
		t.Fatal("two controls claimed the same active review")
	}
	settle(false, "Retry the earlier implementation.")
	build := read()
	if build.Pending != nil || build.Current != 0 || build.Status != protocol.TeamFlowRunning || build.Round != 1 {
		t.Fatalf("queued retry did not resume the selected implementation: %+v", build)
	}
	if err := control(build, "skip", 0, nil); err != nil {
		t.Fatal(err)
	}
	settle(false, "The implementer reported before the owner skipped.")
	review := read()
	if review.Current != 1 || review.Attempts[len(review.Attempts)-2].Status != "skipped" {
		t.Fatalf("queued skip did not advance to review: %+v", review)
	}
	settle(false, "Waiting for authorization.")
	if err := control(read(), "reassign", 2, &team.Members[0]); err != nil {
		t.Fatal(err)
	}
	if err := control(read(), "skip", 2, nil); err != nil {
		t.Fatal(err)
	}
	paused := read()
	if paused.Current != 1 || paused.Status != protocol.TeamFlowAwaitingDecision || paused.Steps[2].Role != team.Members[0] ||
		!slices.Equal(paused.SkipSteps, []int{2}) || !slices.Equal(task.Flow.SkipSteps, paused.SkipSteps) || task.Detail != "Waiting for authorization." {
		t.Fatalf("a future edit abandoned the review decision: %+v, %+v", paused, task)
	}
	if err := control(paused, "retry", 1, nil); err != nil {
		t.Fatal(err)
	}
	settle(true, "Review accepted by the owner.")
	final := read()
	last := final.Attempts[len(final.Attempts)-1]
	if final.Status != protocol.TeamFlowCompleted || len(final.SkipSteps) != 0 || last.Step != 2 || last.Status != "skipped" ||
		last.Role != team.Members[0] || last.Turn != (protocol.TurnID{}) || task.Detail != "Review accepted by the owner." {
		t.Fatalf("the preselected skip did not retain the last actual delivery: %+v, %+v", final, task)
	}

	if err := control(final, "retry", 0, nil); err != nil {
		t.Fatal(err)
	}
	active := read()
	if err := control(active, "retry", 0, nil); err != nil {
		t.Fatal(err)
	}
	turn := active.Attempts[len(active.Attempts)-1].Turn
	now = now.Add(time.Second)
	if err := storage.Node.Write(owned, func(db *sql.Conn) error {
		if _, _, err := claimAgentInvocation(owned, db, turn, now); err != nil {
			return err
		}
		_, _, err := FinishTurn(owned, db, turn, protocol.ConversationStatusCancelled, nil, now.Add(time.Millisecond))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stopped := read()
	if stopped.Status != protocol.TeamFlowAwaitingDecision || stopped.Pending == nil || stopped.Pending.Action != "retry" || len(stopped.Attempts) != len(active.Attempts) || stopped.Attempts[len(stopped.Attempts)-1].Status != "failed" {
		t.Fatalf("the cancelled turn restarted work: %+v", stopped)
	}
}
