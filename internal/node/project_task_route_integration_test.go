//go:build integration

package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type routedFollowUpTestPolicy struct {
	serviceTestModule
	task       protocol.RequestID
	session    protocol.SessionID
	rejectPull atomic.Bool
	calls      atomic.Int32
}

func (p *routedFollowUpTestPolicy) ProjectTaskFollowUpPermission(ctx context.Context, host moduleapi.Host, task protocol.RequestID, revision uint64, session protocol.SessionID) (protocol.Permission, error) {
	if task != p.task || revision == 0 || session != p.session || p.rejectPull.Load() && p.calls.Add(1) > 1 {
		return "", permissionDenied()
	}
	return protocol.PermissionAsk, nil
}

type routedTaskModel struct {
	harnessToolScript
	streams atomic.Int32
	refuse  atomic.Bool
}

type taskReceiptRecorder struct {
	serviceTestModule
	testPlainService
	observed chan observedTaskReceipt
}

type observedTaskReceipt struct {
	task  protocol.RequestID
	owner protocol.User
}

func (r *taskReceiptRecorder) OpenModuleService(context.Context, string) (moduleapi.ModuleService, error) {
	return r, nil
}

func (r *taskReceiptRecorder) OnProjectTaskWorkReported(ctx context.Context, work protocol.ProjectTaskWork) bool {
	r.observed <- observedTaskReceipt{work.ID, userFromContext(ctx)}
	return true
}

func TestProjectTaskObserverReplaysOnlyDesktopOwnerReceiptsOnRestart(t *testing.T) {
	ctx := t.Context()
	profile := filepath.Join(t.TempDir(), "desktop")
	options := Options{MCP: fixtureMCPOptions()}
	desk, err := StartWithOptions(ctx, profile, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = desk.Stop(context.Background()) })
	var owner protocol.User
	task := protocol.NewRequestID()
	err = desk.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		if owner, err = store.LocalUser(ctx, db); err != nil {
			return err
		}
		other, err := store.CreateUser(ctx, db, "Another controller")
		if err != nil {
			return err
		}
		for _, user := range []protocol.User{other, owner} {
			work := protocol.ProjectTaskWork{ID: task, Title: "Saved receipt", Revision: 3, State: protocol.ProjectTaskWorkSubmitted}
			if user.ID == other.ID {
				work.ID = protocol.NewRequestID()
			}
			body, err := json.Marshal(work)
			if err != nil {
				return err
			}
			if _, err = db.ExecContext(ctx, `INSERT INTO project_task_work(id,owner,input,body) VALUES(?,?,'{}',?)`, work.ID.String(), user.ID.String(), string(body)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := desk.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	recorder := &taskReceiptRecorder{serviceTestModule: "receipt-recorder", observed: make(chan observedTaskReceipt, 3)}
	options.Assembly.Modules = append(options.Assembly.Modules, recorder)
	restarted, err := StartWithOptions(ctx, profile, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Stop(context.Background()) })
	select {
	case observed := <-recorder.observed:
		if observed.task != task || observed.owner.ID != owner.ID || !observed.owner.Local {
			t.Fatalf("observed task %s for %s", observed.task, observed.owner.ID)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("persisted task receipt did not reach the observer")
	}
	if err := restarted.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if len(recorder.observed) != 0 {
		t.Fatal("another controller's private task was replayed")
	}
}

func (m *routedTaskModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	m.streams.Add(1)
	if m.refuse.Load() {
		return nil, &model.Failure{Kind: model.InvalidRequest, Message: "Executor declined the model request"}
	}
	return m.harnessToolScript.Stream(ctx, call)
}

func TestRoutedProjectTaskRunsOnExecutorAndReconcilesAfterDesktopRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	start := func(dir string, opts Options) *Node {
		opts.Network = &scope
		opts.MCP = fixtureMCPOptions()
		node, err := StartWithOptions(ctx, dir, opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = node.Stop(context.Background()) })
		return node
	}
	deskDir := filepath.Join(t.TempDir(), "desktop")
	desk := start(deskDir, Options{})
	release := make(chan struct{})
	script := &routedTaskModel{harnessToolScript: harnessToolScript{replies: []string{"Verified on the executor"}}}
	executorDir := filepath.Join(t.TempDir(), "executor")
	executorOptions := Options{Headless: true, Model: func(ctx context.Context, _ model.Binding) (fantasy.LanguageModel, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return script, nil
		}
	}}
	executor := start(executorDir, executorOptions)
	modelProvider := seedFixtureModelProvider(t, desk)
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name, role.Instructions = protocol.NewRoleID(), "remote-reviewer", "Remote reviewer", "Review the test project"
	role.Model = &protocol.RoleModel{Provider: modelProvider.ID, Model: modelProvider.DefaultModel}
	role = commandFixture(t, desk, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}}).Data.(protocol.RoleProfile)
	project := protocol.DefaultProjectsDraft()
	project.Name, project.Path, project.Source = "Executor project", t.TempDir(), protocol.ProjectsSource{Kind: "local"}
	target := commandFixture(t, executor, protocol.Command{Kind: "create_project", Data: project}).Data.(protocol.Project)
	pairDesktopFixture(t, ctx, desk, executor.Link(), link.PairingExecutor)
	wait := func(label string, fn func() bool) {
		t.Helper()
		for !fn() {
			select {
			case <-ctx.Done():
				t.Fatalf("%s: %v", label, ctx.Err())
			case <-time.After(40 * time.Millisecond):
			}
		}
	}
	wait("sync", func() bool {
		p, e := executor.readSyncPeer(ctx, desk.ID(), "source")
		return e == nil && p.Status == "synced"
	})
	id := protocol.NewRequestID()
	peerID := executor.ID()
	draft := protocol.StartProjectTaskInput{Task: &id, Project: target.ID, ExecutionNode: &peerID, Role: &protocol.RoleReference{ID: role.ID, Revision: role.Revision}, Message: "Review fixture", Title: "Review"}
	request := protocol.NewRequest(desk.ID(), protocol.Command{Kind: "start_project_task", Data: &draft})
	accepted, err := desk.Dispatch(ctx, desk.ID(), request)
	if err != nil {
		t.Fatal(err)
	}
	done := <-accepted.Completion
	if done.Fault != nil {
		t.Fatal(done.Fault)
	}
	receipt, ok := dispatchPayload[protocol.ProjectTaskWork](done.Output.Data)
	if !ok || receipt.Session == nil || receipt.ExecutionNode == nil || *receipt.ExecutionNode != peerID || receipt.Role == nil || receipt.Role.ID != role.ID {
		t.Fatalf("receipt %+v", receipt)
	}
	if err = desk.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	close(release)
	user, err := executor.readSyncPeer(ctx, desk.ID(), "source")
	if err != nil {
		t.Fatal(err)
	}
	owned := store.WithUser(ctx, user.User)
	readWork := func(n *Node, as context.Context) (page protocol.ProjectTaskWorkPage) {
		t.Helper()
		err := n.profile.Store.Node.Read(as, func(db *sql.Conn) error {
			var err error
			page, err = store.ListProjectTaskWork(as, db, protocol.ListProjectTaskWorkInput{Task: &id}, nil)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	wait("remote offline completion", func() bool {
		p := readWork(executor, owned)
		return len(p.Tasks) == 1 && p.Tasks[0].State == protocol.ProjectTaskWorkSubmitted
	})
	policy := &routedFollowUpTestPolicy{serviceTestModule: "fixture", task: id, session: *receipt.Session}
	desktopOptions := Options{}
	desktopOptions.Assembly.Modules = append(desktopOptions.Assembly.Modules, policy)
	restarted := start(deskDir, desktopOptions)
	wait("controller receipt", func() bool {
		p := readWork(restarted, ctx)
		return len(p.Tasks) == 1 && p.Tasks[0].Detail == "Verified on the executor" && p.Tasks[0].State == protocol.ProjectTaskWorkSubmitted
	})
	replay := commandFixture(t, restarted, request.Command).Data.(protocol.ProjectTaskWork)
	if replay.Session == nil || *replay.Session != *receipt.Session {
		t.Fatalf("task replay launched duplicate work: %+v", replay)
	}
	err = restarted.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE id=?", receipt.Session.String()).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatal("executor session was copied onto the desktop")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	{
		host := nodeModuleHost{node: restarted, moduleID: "fixture"}
		const instruction = "Run the requested check again."
		delivery := readWork(restarted, ctx).Tasks[0]
		owner, err := host.CurrentUser(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ownerCtx := store.WithUser(ctx, owner)
		t.Run("read process as desktop owner", func(t *testing.T) {
			entries, err := host.ReadProjectTaskTranscript(ownerCtx, id, *delivery.Session, 8)
			if err != nil || !slices.ContainsFunc(entries, func(e moduleapi.SessionTranscriptEntry) bool {
				return e.Author == "assistant" && e.Text == delivery.Detail
			}) {
				t.Fatalf("process transcript = %+v, %v", entries, err)
			}
			entries, err = host.ReadProjectTaskTranscript(ownerCtx, id, *delivery.Session, 1)
			if err != nil || len(entries) != 1 {
				t.Fatalf("bounded process transcript = %+v, %v", entries, err)
			}
		})
		t.Run("refuse an unbound principal or session", func(t *testing.T) {
			for _, c := range []struct {
				ctx     context.Context
				session protocol.SessionID
			}{
				{ctx, *delivery.Session},
				{owned, *delivery.Session},
				{store.WithCapturedUser(ownerCtx, user.User.ID), *delivery.Session},
				{ownerCtx, protocol.NewSessionID()},
			} {
				entries, err := host.ReadProjectTaskTranscript(c.ctx, id, c.session, 8)
				if resourceFault(err) == nil || resourceFault(err).Code != protocol.ErrorCodePermissionDenied || len(entries) != 0 {
					t.Fatalf("unauthorized transcript = %+v, %v", entries, err)
				}
			}
		})
		if _, err := host.SubmitProjectTaskFollowUp(owned, id, delivery.Revision, instruction); err == nil || resourceFault(err).Code != protocol.ErrorCodePermissionDenied {
			t.Fatalf("nonlocal caller submitted a follow-up: %v", err)
		}
		if _, err := host.SubmitProjectTaskFollowUp(ctx, protocol.NewRequestID(), delivery.Revision, instruction); err == nil || resourceFault(err).Code != protocol.ErrorCodeNotFound {
			t.Fatalf("missing route was accepted: %v", err)
		}
		if _, err := host.SubmitProjectTaskFollowUp(ctx, id, delivery.Revision-1, instruction); err == nil || resourceFault(err).Code != protocol.ErrorCodeRevisionConflict {
			t.Fatalf("stale delivery was accepted: %v", err)
		}
		wait("first turn complete", func() bool {
			var finished bool
			if err := executor.profile.Store.Node.Read(owned, func(db *sql.Conn) error {
				run, err := store.ReadAgentRun(owned, db, *delivery.Turn)
				finished = run.Status == protocol.ConversationStatusCompleted
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return finished
		})
		script.mu.Lock()
		script.replies = append(script.replies, "Rechecked on the executor")
		script.mu.Unlock()
		if err := executor.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		t.Run("offline process leaves the desktop report readable", func(t *testing.T) {
			offline, cancel := context.WithTimeout(ownerCtx, 3*time.Second)
			defer cancel()
			entries, err := host.ReadProjectTaskTranscript(offline, id, *delivery.Session, 8)
			if resourceFault(err) == nil || resourceFault(err).Code != protocol.ErrorCodeUnavailable || len(entries) != 0 || readWork(restarted, ownerCtx).Tasks[0].Detail != delivery.Detail {
				t.Fatalf("offline process = %+v, %v", entries, err)
			}
		})
		offline, stop := context.WithTimeout(ctx, time.Second)
		_, err = host.SubmitProjectTaskFollowUp(offline, id, delivery.Revision, "Draft before editing")
		stop()
		if err == nil {
			t.Fatal("offline delivery returned a turn")
		}
		executor = start(executorDir, executorOptions)
		address, err := executor.Link().Address(ctx)
		if err != nil {
			t.Fatal(err)
		}
		wait("executor reconnect", func() bool {
			_, err := restarted.network.Inspect(ctx, address)
			return err == nil
		})
		turn, err := host.SubmitProjectTaskFollowUp(ctx, id, delivery.Revision, instruction)
		if err != nil || turn == *delivery.Turn {
			t.Fatalf("follow-up turn=%s error=%v", turn, err)
		}
		wait("revised controller receipt", func() bool {
			work := readWork(restarted, ctx).Tasks[0]
			return work.Detail == "Rechecked on the executor" && work.ReportTurn != nil && *work.ReportTurn == turn && work.FollowUpRevision == delivery.Revision
		})
		if replay, err := host.SubmitProjectTaskFollowUp(ctx, id, delivery.Revision, instruction); err != nil || replay != turn {
			t.Fatalf("replayed follow-up did not recover its admitted turn: %v", err)
		}
		if _, err := host.SubmitProjectTaskFollowUp(ctx, id, delivery.Revision, "Changed the request"); err == nil || resourceFault(err).Code != protocol.ErrorCodeRevisionConflict {
			t.Fatalf("edited follow-up at consumed delivery revision = %v, want revision_conflict", err)
		}
		err = executor.profile.Store.Node.Read(owned, func(db *sql.Conn) error {
			history, err := store.ReadConversation(owned, db, *receipt.Session, nil, 10)
			if err == nil && (len(history.Page.Runs) != 2 || history.Page.Runs[1].Turn != turn) {
				t.Fatalf("executor follow-up runs: %+v", history.Page.Runs)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		// A user can also follow up in the executor conversation directly.
		// Its next report must reach the desktop even after tracking went idle.
		script.mu.Lock()
		script.replies = append(script.replies, "Direct follow-up reported")
		script.mu.Unlock()
		message := protocol.DefaultConversationInput()
		message.Text = "Review the follow-up from this conversation."
		req := protocol.NewRequest(peerID, protocol.Command{Kind: "submit_task", Data: &protocol.CommandSubmitTaskPayload{Session: *receipt.Session, Message: message}})
		next, err := remoteTaskRequest[protocol.QueuedTurn](ctx, restarted.network.Remote(address), req, "queued_turn")
		if err != nil {
			t.Fatal(err)
		}
		wait("direct follow-up report", func() bool {
			work := readWork(restarted, ctx).Tasks[0]
			return work.ReportTurn != nil && *work.ReportTurn == next.ID && work.Detail == "Direct follow-up reported"
		})
		script.refuse.Store(true)
		current := readWork(restarted, ctx).Tasks[0]
		failedTurn, err := host.SubmitProjectTaskFollowUp(ctx, id, current.Revision, "Run the check once more.")
		if err != nil {
			t.Fatal(err)
		}
		wait("desktop received executor failure", func() bool {
			work := readWork(restarted, ctx).Tasks[0]
			return work.State == protocol.ProjectTaskWorkFailed && work.ReportTurn != nil && *work.ReportTurn == failedTurn &&
				work.FollowUpRevision == current.Revision && strings.Contains(work.Detail, "Executor declined")
		})
		t.Run("controller revocation after admission releases no correction", func(t *testing.T) {
			script.refuse.Store(false)
			script.mu.Lock()
			script.replies = append(script.replies, "Fresh delivery for revocation check")
			script.mu.Unlock()
			message := protocol.DefaultConversationInput()
			message.Text = "Submit another delivery."
			req := protocol.NewRequest(peerID, protocol.Command{Kind: "submit_task", Data: &protocol.CommandSubmitTaskPayload{Session: *receipt.Session, Message: message}})
			fresh, err := remoteTaskRequest[protocol.QueuedTurn](ctx, restarted.network.Remote(address), req, "queued_turn")
			if err != nil {
				t.Fatal(err)
			}
			wait("fresh delivery", func() bool {
				w := readWork(restarted, ctx).Tasks[0]
				return w.State == protocol.ProjectTaskWorkSubmitted && w.ReportTurn != nil && *w.ReportTurn == fresh.ID
			})
			w := readWork(restarted, ctx).Tasks[0]
			before := script.streams.Load()
			policy.rejectPull.Store(true)
			defer policy.rejectPull.Store(false)
			const canary = "Controller-only correction must never reach the executor"
			turn, err := host.SubmitIsolatedProjectTaskFollowUp(ctx, id, w.Revision, canary)
			if err != nil {
				t.Fatal(err)
			}
			wait("quarantined routed correction", func() bool {
				w := readWork(restarted, ctx).Tasks[0]
				return w.State == protocol.ProjectTaskWorkFailed && w.ReportTurn != nil && *w.ReportTurn == turn
			})
			if script.streams.Load() != before || policy.calls.Load() < 2 {
				t.Fatalf("execution escaped live controller permission: model %d -> %d, policy calls %d", before, script.streams.Load(), policy.calls.Load())
			}
			err = executor.profile.Store.Node.Read(owned, func(db *sql.Conn) error {
				var pending, requestLeak, runLeak bool
				if err := db.QueryRowContext(owned, `SELECT EXISTS(SELECT 1 FROM agent_pending WHERE turn=?1)`, turn.String()).Scan(&pending); err != nil {
					return err
				}
				if err := db.QueryRowContext(owned, `SELECT EXISTS(SELECT 1 FROM requests WHERE instr(body,?1)<>0)`, canary).Scan(&requestLeak); err != nil {
					return err
				}
				if err := db.QueryRowContext(owned, `SELECT EXISTS(SELECT 1 FROM agent_runs WHERE instr(input,?1)<>0)`, canary).Scan(&runLeak); err != nil {
					return err
				}
				if pending || requestLeak || runLeak {
					t.Errorf("quarantine: retained=%v request body disclosed=%v run input disclosed=%v", pending, requestLeak, runLeak)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
		t.Run("executor rechecks current project access", func(t *testing.T) {
			private := commandFixture(t, executor, protocol.Command{Kind: "update_project", Data: protocol.CommandUpdateProjectPayload{
				Expected: target, Name: target.Name, Path: target.Path, Appearance: target.Appearance, Visibility: new(protocol.ProjectVisibilityPrivate),
			}}).Data.(protocol.Project)
			entries, err := host.ReadProjectTaskTranscript(ownerCtx, id, *delivery.Session, 8)
			if resourceFault(err) == nil || resourceFault(err).Code != protocol.ErrorCodePermissionDenied || len(entries) != 0 {
				t.Fatalf("process after project became private = %+v, %v", entries, err)
			}
			commandFixture(t, executor, protocol.Command{Kind: "update_project", Data: protocol.CommandUpdateProjectPayload{
				Expected: private, Name: private.Name, Path: private.Path, Appearance: private.Appearance, Visibility: new(protocol.ProjectVisibilityShared),
			}})
			if entries, err := host.ReadProjectTaskTranscript(ownerCtx, id, *delivery.Session, 8); err != nil || len(entries) == 0 {
				t.Fatalf("process after project was reshared = %+v, %v", entries, err)
			}
		})
		t.Run("removed executor grant prevents process reads", func(t *testing.T) {
			if err := restarted.Link().SetDirection(ctx, peerID, link.DirectionController); err != nil {
				t.Fatal(err)
			}
			entries, err := host.ReadProjectTaskTranscript(ownerCtx, id, *delivery.Session, 8)
			if resourceFault(err) == nil || resourceFault(err).Code != protocol.ErrorCodePermissionDenied || len(entries) != 0 {
				t.Fatalf("process after executor grant removal = %+v, %v", entries, err)
			}
		})
	}
}

func TestAdmitRoutedProjectTaskDefaultsTaskIDAndLeavesTransientFailureUnsealed(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	start := func(dir string, headless bool) *Node {
		n, err := StartWithOptions(ctx, dir, Options{
			Headless: headless,
			Network:  &scope,
			MCP:      fixtureMCPOptions(),
			Model: func(ctx context.Context, _ model.Binding) (fantasy.LanguageModel, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.Stop(context.Background()) })
		return n
	}

	desk := start(filepath.Join(t.TempDir(), "desktop"), false)
	executorDir := filepath.Join(t.TempDir(), "executor")
	executor := start(executorDir, true)
	modelProvider := forwardingProvider(t, desk, "http://fixture.invalid/v1")
	projectDraft := protocol.DefaultProjectsDraft()
	projectDraft.Name, projectDraft.Path, projectDraft.Source = "Remote repo", t.TempDir(), protocol.ProjectsSource{Kind: "local"}
	target := commandFixture(t, executor, protocol.Command{Kind: "create_project", Data: projectDraft}).Data.(protocol.Project)
	pairDesktopFixture(t, ctx, desk, executor.Link(), link.PairingExecutor)

	var syncPeer store.ConfigurationSyncPeer
	for {
		var err error
		syncPeer, err = executor.readSyncPeer(ctx, desk.ID(), "source")
		if err == nil && syncPeer.Status == "synced" {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("sync did not complete: %v", ctx.Err())
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err := executor.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		defCfg := protocol.DefaultSessionConfig()
		defCfg.Provider, defCfg.Model = modelProvider.ID, modelProvider.DefaultModel
		defCfg.Mode, defCfg.Permission = protocol.WorkModeCode, protocol.PermissionAsk
		raw, err := json.Marshal(defCfg)
		if err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, "INSERT INTO user_defaults(user,revision,config) VALUES(?1,1,?2) ON CONFLICT(user) DO UPDATE SET revision=excluded.revision,config=excluded.config", syncPeer.User.ID.String(), raw)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	peerID := executor.ID()
	if err := executor.Stop(ctx); err != nil {
		t.Fatal(err)
	}

	draft := protocol.StartProjectTaskInput{
		Project:       target.ID,
		ExecutionNode: &peerID,
		Message:       "Investigate transient route recovery",
		Title:         "Route recovery",
	}
	req := protocol.NewRequest(desk.ID(), protocol.Command{Kind: "start_project_task", Data: &draft})
	fresh := protocol.NewRequest(desk.ID(), req.Command)
	freshAdmission, err := desk.Dispatch(ctx, desk.ID(), fresh)
	if err != nil {
		t.Fatal(err)
	}
	if res := <-freshAdmission.Completion; res.Fault == nil || res.Fault.Code != protocol.ErrorCodeUnavailable {
		t.Fatalf("fresh offline dispatch = %+v", res.Fault)
	}
	// Recreate the crash boundary at which a different request was already
	// reserved while online, but its executor receipt has not been recorded.
	if err := desk.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		check := draft
		check.Task = &fresh.ID
		if route, err := store.ReadTaskRoute(ctx, db, check); err != nil || route != nil {
			t.Fatalf("refused dispatch left a route: %v, %v", route, err)
		}
		check.Task = &req.ID
		_, err := store.ReserveTaskRoute(ctx, db, store.ProjectTaskRoute{Input: check, Outbound: protocol.NewRequest(peerID, protocol.Command{Kind: "start_project_task", Data: &check}), Name: "Fixture"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	admitted, err := desk.Dispatch(ctx, desk.ID(), req)
	if err != nil {
		t.Fatal(err)
	}
	first := <-admitted.Completion
	if first.Fault == nil || first.Fault.Code != protocol.ErrorCodeOutcomeUnknown {
		t.Fatalf("first routed attempt while executor offline = %+v, want outcome_unknown", first)
	}

	if err := desk.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		check := draft
		id := req.ID
		check.Task = &id
		route, err := store.ReadTaskRoute(ctx, db, check)
		if err != nil || route == nil {
			t.Fatalf("expected committed route under req.ID %s: route=%+v err=%v", req.ID, route, err)
		}
		var status string
		callerID := desk.ID()
		if err := db.QueryRowContext(ctx, "SELECT status FROM requests WHERE caller=?1 AND id=?2", callerID[:], req.ID.String()).Scan(&status); err != nil {
			return err
		}
		if status == "completed" {
			t.Fatalf("transient routed failure permanently sealed requests row as completed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	executor = start(executorDir, true)
	addr, err := executor.Link().Address(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := desk.network.Inspect(ctx, addr); err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("executor did not reconnect: %v", ctx.Err())
		}
		time.Sleep(25 * time.Millisecond)
	}

	replayed, err := desk.Dispatch(ctx, desk.ID(), req)
	if err != nil {
		t.Fatal(err)
	}
	second := <-replayed.Completion
	if second.Fault != nil {
		t.Fatalf("replay of same request after executor reconnect failed: %+v", second.Fault)
	}
	work, ok := dispatchPayload[protocol.ProjectTaskWork](second.Output.Data)
	if !ok || work.ID != req.ID || work.Session == nil {
		t.Fatalf("resolved work = %+v", work)
	}
	host := nodeModuleHost{node: desk, moduleID: "fixture"}
	if err := host.QueueProjectTaskStop(ctx, work.ID, protocol.NewSessionID()); err == nil {
		t.Fatal("stop matched a different execution session")
	}
	// A disconnected executor keeps running. Persist cancellation while the
	// desktop has no Link, then recover it from the same profile on reconnect.
	deskDir := desk.profile.Ownership.Path
	if err := desk.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	offline, err := StartWithOptions(ctx, deskDir, Options{MCP: fixtureMCPOptions()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = offline.Stop(context.Background()) })
	quiet := nodeModuleHost{node: offline, moduleID: "fixture"}
	if err := quiet.QueueProjectTaskStop(ctx, work.ID, *work.Session); err != nil {
		t.Fatal(err)
	}
	if err := quiet.QueueProjectTaskStop(ctx, work.ID, *work.Session); err != nil {
		t.Fatal("replayed stop", err)
	}
	if err := offline.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	desk = start(deskDir, false)
	// Both fixture listeners use ephemeral ports. Rediscover the executor's
	// current address after the two Nodes have independently restarted.
	if _, err := desk.network.Inspect(ctx, addr); err != nil {
		t.Fatal("executor rediscovery after desktop restart", err)
	}
	var state string
	for ctx.Err() == nil {
		err := desk.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			return db.QueryRowContext(ctx, "SELECT tracking FROM project_task_routes WHERE id=?", work.ID.String()).Scan(&state)
		})
		if err == nil && state == "stopped" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if state != "stopped" {
		t.Fatalf("reconnected stop receipt = %q", state)
	}
	message := protocol.DefaultConversationInput()
	message.Text = "A late follow-up"
	late := protocol.NewRequest(peerID, protocol.Command{Kind: "submit_task", Data: &protocol.CommandSubmitTaskPayload{Session: *work.Session, Message: message}})
	if _, err := remoteTaskRequest[protocol.QueuedTurn](ctx, desk.network.Remote(addr), late, "queued_turn"); err == nil || resourceFault(err).Code != protocol.ErrorCodeConflict {
		t.Fatalf("cancelled task accepted a follow-up: %v", err)
	}
	owner := store.WithUser(ctx, syncPeer.User)
	if err := executor.profile.Store.Node.Read(owner, func(db *sql.Conn) error {
		run, err := store.ReadAgentRun(owner, db, *work.Turn)
		if err == nil && run.Status != protocol.ConversationStatusStopping && run.Status != protocol.ConversationStatusCancelled {
			t.Fatalf("stop acknowledgement left executor turn %s", run.Status)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := desk.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		pending, err := store.ListTaskRoutes(ctx, db, peerID)
		if err == nil && len(pending) != 0 {
			t.Fatal("acknowledged stop is still polled")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
