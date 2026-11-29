package node

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"charm.land/fantasy"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type observedFlowWork struct {
	work protocol.ProjectTaskWork
	err  error
}

type flowObserverFixture struct {
	nativeServiceFixture
	seen chan observedFlowWork
}

func (f *flowObserverFixture) OnProjectTaskWorkReported(ctx context.Context, work protocol.ProjectTaskWork) bool {
	host, _, _ := moduleapi.ModuleCallEnvironment(ctx)
	node := host.(nodeModuleHost).node
	// Read the committed state under the same lock another Node operation takes.
	// Either calling back inside a write transaction or holding publication would
	// prevent the observer from completing.
	unlock := node.agent.LockPublication()
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		user, ok := store.UserFromContext(ctx)
		origin, captured := store.CapturedUserFromContext(ctx)
		if !ok || !captured || work.Turn == nil || work.Flow == nil {
			return errors.New("flow work was delivered without its owner or captured identity")
		}
		original, err := store.OriginalTurnUser(ctx, db, *work.Turn)
		if err != nil {
			return err
		}
		owner, err := store.ResolveUser(ctx, db, original.ID)
		if err != nil {
			return err
		}
		if original.ID != origin || owner.ID != user.ID {
			return errors.New("incorrect flow owner")
		}
		page, err := store.ListProjectTaskWork(ctx, db, protocol.ListProjectTaskWorkInput{Task: &work.ID}, nil)
		if err != nil {
			return err
		}
		if len(page.Tasks) != 1 || page.Tasks[0].Revision < work.Revision {
			return errors.New("reported work revision has not committed for this owner")
		}
		return nil
	})
	unlock()
	f.seen <- observedFlowWork{work, err}
	return true
}

func openFlowObserverFixture(t *testing.T, profile string, language fantasy.LanguageModel) (*Node, *flowObserverFixture) {
	t.Helper()
	f := &flowObserverFixture{seen: make(chan observedFlowWork, 64)}
	f.serviceTestModule = "test/flow-observer"
	f.open = func(context.Context, string) (moduleapi.ModuleService, error) { return f, nil }
	f.close = func() error { return nil }
	n, err := StartWithOptions(t.Context(), profile, Options{
		Headless: true, MCP: fixtureMCPOptions(),
		Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{f}, DisableManagementRoutes: true},
		Model:    func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return language, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := n.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return n, f
}

func startObservedSquad(t *testing.T, n *Node) protocol.ProjectTaskWork {
	t.Helper()
	cmd := func(kind string, data any) protocol.Output {
		t.Helper()
		return commandFixture(t, n, protocol.Command{Kind: kind, Data: data})
	}
	provider := seedFixtureModelProvider(t, n)
	project := protocol.DefaultProjectsDraft()
	project.Name, project.Path = "Private project", t.TempDir()
	project.Source = protocol.ProjectsSource{Kind: "local"}
	project.Visibility = protocol.ProjectVisibilityPrivate
	target := cmd("create_project", project).Data.(protocol.Project)
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "squad", "Squad"
	team.Model = &protocol.RoleModel{Provider: provider.ID, Model: provider.DefaultModel}
	for _, name := range []string{"builder", "reviewer"} {
		role := protocol.DefaultRoleProfile()
		role.ID, role.Key, role.Name = protocol.NewRoleID(), name, name
		cmd("put_role", protocol.CommandPutRolePayload{Role: role})
		team.Members = append(team.Members, role.ID)
	}
	team.Flow = &protocol.TeamFlow{MaxRounds: 1, Steps: []protocol.TeamFlowStep{
		{Kind: protocol.TeamFlowImplement, Role: team.Members[0]},
		{Kind: protocol.TeamFlowReview, Role: team.Members[1]},
	}}
	team = cmd("put_team", protocol.CommandPutTeamPayload{Team: team}).Data.(protocol.TeamProfile)
	workID := protocol.NewRequestID()
	return cmd("start_project_task", protocol.StartProjectTaskInput{
		Task: &workID, Project: target.ID, Message: "Deliver the reviewed change.",
		Team: &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision},
	}).Data.(protocol.ProjectTaskWork)
}

func (f *flowObserverFixture) next(t *testing.T, ctx context.Context, id protocol.RequestID) protocol.ProjectTaskWork {
	t.Helper()
	select {
	case observed := <-f.seen:
		if observed.err != nil || observed.work.ID != id || observed.work.Flow == nil {
			t.Fatalf("observer work %+v, error %v", observed.work, observed.err)
		}
		return observed.work
	case <-ctx.Done():
		t.Fatal("headless observer received no flow update", ctx.Err())
		return protocol.ProjectTaskWork{}
	}
}

func TestHeadlessSquadReportsAutomationControlsAndRestart(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	model := &agentToolScript{}
	model.reset(func(step int, _ map[string]string) [][3]string {
		if step%2 == 0 {
			return nil
		}
		verdict := fmt.Sprintf(`{"passed":%t,"result":"Observation %d"}`, step < 5, step)
		return [][3]string{{fmt.Sprintf("report-%d", step), "report_team_step", verdict}}
	})
	profile := filepath.Join(t.TempDir(), "profile")
	n, obs := openFlowObserverFixture(t, profile, model)
	work := startObservedSquad(t, n)
	stages := map[uint64]int{}
	for len(stages) < 5 {
		updated := obs.next(t, ctx, work.ID)
		stages[updated.Revision] = updated.Flow.Current
		if updated.Flow.Status == protocol.TeamFlowAwaitingDecision {
			work = updated
		}
	}
	if !maps.Equal(stages, map[uint64]int{1: -1, 2: -1, 3: 0, 4: 1, 5: 1}) || work.State != protocol.ProjectTaskWorkSubmitted || work.ReportTurn == nil || work.Detail != "Observation 5" {
		t.Fatalf("missed automatic transition: revision stages %v, work %+v", stages, work)
	}
	commandFixture(t, n, protocol.Command{Kind: protocol.ControlTeamFlow, Data: protocol.CommandControlTeamFlowPayload{
		Session: *work.Session, Turn: *work.Turn, ExpectedRevision: work.Flow.Revision, Action: "skip", Step: 1,
	}})
	done := obs.next(t, ctx, work.ID)
	if done.Flow.Status != protocol.TeamFlowCompleted || done.Revision != work.Revision+1 || done.ReportTurn == nil || *done.ReportTurn != *work.ReportTurn {
		t.Fatalf("owner control did not report the committed revision and original turn: %+v", done)
	}
	if err := n.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	_, recovered := openFlowObserverFixture(t, profile, model)
	again := recovered.next(t, ctx, work.ID)
	if again.Revision != done.Revision || again.Flow.Turn != done.Flow.Turn || again.Flow.Status != protocol.TeamFlowCompleted {
		t.Fatalf("restart did not recover the original report: %+v", again)
	}
}

func TestHeadlessSquadRecoversInterruptedWorkForObserver(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	held := &connectionHeldModel{started: make(chan struct{}), release: make(chan struct{})}
	profile := filepath.Join(t.TempDir(), "profile")
	n, _ := openFlowObserverFixture(t, profile, held)
	work := startObservedSquad(t, n)
	select {
	case <-held.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := n.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	_, obs := openFlowObserverFixture(t, profile, held)
	interrupted := obs.next(t, ctx, work.ID)
	if interrupted.Flow.Status != protocol.TeamFlowAwaitingDecision || interrupted.State != protocol.ProjectTaskWorkSubmitted || interrupted.Flow.Turn != *work.Turn {
		t.Fatalf("recovered interruption did not reach observer: %+v", interrupted)
	}
}
