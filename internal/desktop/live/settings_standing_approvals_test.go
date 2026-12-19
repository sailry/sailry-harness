package live

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type standingCommandTrace struct {
	link.Transport
	mu       sync.Mutex
	commands []protocol.Command
}

func (trace *standingCommandTrace) Dispatch(ctx context.Context, request protocol.Request) (link.Admission, error) {
	switch request.Command.Kind {
	case "list_standing_approvals", "create_standing_approval", "revoke_standing_approval":
		trace.mu.Lock()
		trace.commands = append(trace.commands, request.Command)
		trace.mu.Unlock()
	}
	return trace.Transport.Dispatch(ctx, request)
}

func (trace *standingCommandTrace) count(kind string) int {
	trace.mu.Lock()
	defer trace.mu.Unlock()
	n := 0
	for _, cmd := range trace.commands {
		if kind == "" || cmd.Kind == kind {
			n++
		}
	}
	return n
}

func standingTestRuntime(t *testing.T, controller *client.Client) *Runtime {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	r := &Runtime{
		controller: controller,
		ctx:        ctx,
		cancel:     cancel,
		busy:       map[string]bool{},
		uncertain:  map[string]protocol.Request{},
		App:        shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}),
	}
	r.permissions.probe = permissionProbe{goos: "darwin", check: func(permissionflow.Permission) (permissionflow.Status, error) {
		return permissionflow.Granted, nil
	}}
	t.Cleanup(func() {
		cancel()
		r.workers.Wait()
	})
	r.App.Navigate(shell.SettingsPage)
	r.App.Settings.Open(settings.Permissions)
	return r
}

func TestLiveStandingApprovalsLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	n, err := node.StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), node.Options{
		Headless: true,
		Assembly: moduleapi.Assembly{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.Stop(context.Background()) }()

	trace := &standingCommandTrace{Transport: link.NewLocal(n.ID(), n.ID(), n)}
	controller := client.New(trace)
	defer controller.Close()
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := New(ctx, controller, filepath.Join(t.TempDir(), "preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.permissions.probe = permissionProbe{goos: "darwin", check: func(permissionflow.Permission) (permissionflow.Status, error) {
		return permissionflow.Granted, nil
	}}

	// Create a project so the scope picker has a real project option.
	projDraft := protocol.DefaultProjectsDraft()
	projDraft.Name, projDraft.Path = "Demo Repo", t.TempDir()
	projDraft.Source = protocol.ProjectsSource{Kind: "local"}
	out, err := controller.Do(ctx, protocol.Command{Kind: "create_project", Data: projDraft})
	if err != nil {
		t.Fatal(err)
	}
	proj := out.Data.(protocol.Project)

	r.App.Navigate(shell.SettingsPage)
	r.App.Settings.Open(settings.Permissions)
	window := uitest.Fast(r.App.View, 900, 700, "")
	closeLiveTester(t, window)

	wait := func(desc string, ready func() bool) {
		t.Helper()
		deadline := time.After(20 * time.Second)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			window.Frame()
			if ready() {
				return
			}
			select {
			case <-deadline:
				t.Fatalf("timed out waiting for %s: state=%+v", desc, r.App.Settings.StandingApprovals)
			case <-ticker.C:
			}
		}
	}

	wait("initial empty standing approvals", func() bool {
		return r.App.Settings.StandingApprovals.Loaded && r.App.Settings.StandingApprovalActions != nil && len(r.App.Settings.StandingApprovals.Projects) == 1
	})
	if got := trace.count("list_standing_approvals"); got != 0 {
		t.Fatalf("revision 0 unexpectedly queried list_standing_approvals %d times", got)
	}

	// Create a standing approval through StandingApprovalActions.
	r.App.Settings.StandingApprovals.DialogOpen = true
	r.App.Settings.StandingApprovalActions.Create(settings.StandingApprovalDraft{
		Module:      "assistant",
		Operation:   string(protocol.ToolOperationStartProjectTask),
		ProjectID:   proj.ID.String(),
		ExpiryIndex: 1, // 7d
		MaxUsesIdx:  0, // 10
		Note:        "allow lead",
	})
	wait("created standing approval projected", func() bool {
		s := r.App.Settings.StandingApprovals
		return !s.Pending && !s.DialogOpen && len(s.Grants) == 1 && s.Grants[0].Active
	})
	row := r.App.Settings.StandingApprovals.Grants[0]
	if row.Module != "assistant" || row.Operation != string(protocol.ToolOperationStartProjectTask) || row.ProjectName != "Demo Repo" || row.MaxUses != 10 || row.ExpiresAtMs == 0 || row.Note != "allow lead" {
		t.Fatalf("unexpected projected row: %+v", row)
	}

	// Immediate revocation through StandingApprovalActions.
	r.App.Settings.StandingApprovalActions.Revoke(row.ID, row.Revision)
	wait("revoked standing approval projected", func() bool {
		s := r.App.Settings.StandingApprovals
		return !s.Pending && len(s.Grants) == 1 && !s.Grants[0].Active && s.Grants[0].Status == "revoked"
	})

	// Leaving Settings -> Permissions releases the scope and clears actions cleanly.
	r.App.Settings.Open(settings.General)
	notifyWindow(r.App)
	window.Frame()
	if r.App.Settings.StandingApprovalActions != nil || r.standingApprovals.visible || r.standingApprovals.cancel != nil {
		t.Fatalf("leaving Permissions leaked standing approvals state: actions=%v state=%+v", r.App.Settings.StandingApprovalActions, r.standingApprovals)
	}
}

func TestStandingApprovalsReadFailureDoesNotSpinAndCachesFrameProjection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var failReads atomic.Bool
		failReads.Store(true)
		grant := protocol.StandingApproval{
			ID:          protocol.NewStandingApprovalID(),
			Revision:    1,
			Module:      "assistant",
			Operation:   protocol.ToolOperationStartProjectTask,
			CreatedAtMs: time.Now().UnixMilli(),
		}
		nodeID := protocol.NodeID{7}
		snap := protocol.DefaultSnapshot()
		snap.Node = nodeID
		snap.User = &protocol.User{Administrator: true, Local: true, State: "active"}
		snap.Cursor = 1
		snap.StandingApprovalsRevision = 1
		snap.Projects = []protocol.Project{{ID: protocol.NewProjectID(), Name: "Repo"}}
		transport := &permissionFixtureLink{
			Transport: link.NewLocal(nodeID, nodeID, nil),
			snapshot:  snap,
			handle: func(request protocol.Request) (link.Response, bool) {
				switch request.Command.Kind {
				case "list_standing_approvals":
					if failReads.Load() {
						return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "temporary failure"}}, true
					}
					return link.Response{Output: protocol.Output{Kind: "standing_approvals", Data: []protocol.StandingApproval{grant}}}, true
				}
				return link.Response{}, false
			},
		}
		trace := &standingCommandTrace{Transport: transport}
		controller := client.New(trace)
		defer controller.Close()
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		r := standingTestRuntime(t, controller)

		step := func() {
			synctest.Wait()
			r.mu.Lock()
			queued := r.queue
			r.queue = nil
			r.mu.Unlock()
			for _, fn := range queued {
				fn(nil)
			}
			r.standingApprovalsFrame()
		}

		// Run many frames while list_standing_approvals fails: must dispatch only ONCE (no retry storm).
		for range 10 {
			step()
		}
		if got := trace.count("list_standing_approvals"); got != 1 {
			t.Fatalf("failed read spun: sent %d list_standing_approvals requests, want 1", got)
		}

		// Explicit Refresh clears loadFailed and retries cleanly once backend recovers.
		failReads.Store(false)
		r.App.Settings.StandingApprovalActions.Refresh()
		for range 4 {
			step()
		}
		if got := trace.count("list_standing_approvals"); got != 2 {
			t.Fatalf("after Refresh sent %d requests, want 2", got)
		}
		if !r.App.Settings.StandingApprovals.Loaded || len(r.App.Settings.StandingApprovals.Grants) != 1 {
			t.Fatalf("grants did not load after Refresh: %+v", r.App.Settings.StandingApprovals)
		}

		// Consecutive unchanged frames reuse cached slices and action pointers without reallocating.
		actionsPtr := r.App.Settings.StandingApprovalActions
		grantsPtr := &r.App.Settings.StandingApprovals.Grants[0]
		projectsPtr := &r.App.Settings.StandingApprovals.Projects[0]
		step()
		step()
		if r.App.Settings.StandingApprovalActions != actionsPtr {
			t.Fatal("StandingApprovalActions reallocated on unchanged frame")
		}
		if &r.App.Settings.StandingApprovals.Grants[0] != grantsPtr {
			t.Fatal("StandingApprovals.Grants re-projected on unchanged frame")
		}
		if &r.App.Settings.StandingApprovals.Projects[0] != projectsPtr {
			t.Fatal("StandingApprovals.Projects re-allocated on unchanged frame")
		}
	})
}

func TestStandingApprovalsCreateSupersedesStaleInFlightRead(t *testing.T) {
	firstReadBlocked := make(chan struct{})
	var unblockOnce sync.Once
	unblock := func() { unblockOnce.Do(func() { close(firstReadBlocked) }) }
	defer unblock()
	firstReadEntered := make(chan struct{})
	secondReadDone := make(chan struct{})
	var listCalls atomic.Int32
	createdGrant := protocol.StandingApproval{
		ID:          protocol.NewStandingApprovalID(),
		Revision:    1,
		Module:      "assistant",
		Operation:   protocol.ToolOperationStartProjectTask,
		CreatedAtMs: time.Now().UnixMilli(),
	}
	nodeID := protocol.NodeID{8}
	snap := protocol.DefaultSnapshot()
	snap.Node = nodeID
	snap.User = &protocol.User{Administrator: true, Local: true, State: "active"}
	snap.Cursor = 1
	snap.StandingApprovalsRevision = 1
	transport := &permissionFixtureLink{
		Transport: link.NewLocal(nodeID, nodeID, nil),
		snapshot:  snap,
		handle: func(request protocol.Request) (link.Response, bool) {
			switch request.Command.Kind {
			case "list_standing_approvals":
				call := listCalls.Add(1)
				if call == 1 {
					close(firstReadEntered)
					<-firstReadBlocked
					// Stale pre-mutation result (empty).
					return link.Response{Output: protocol.Output{Kind: "standing_approvals", Data: []protocol.StandingApproval{}}}, true
				}
				if call == 2 {
					defer close(secondReadDone)
				}
				return link.Response{Output: protocol.Output{Kind: "standing_approvals", Data: []protocol.StandingApproval{createdGrant}}}, true
			case "create_standing_approval":
				return link.Response{Output: protocol.Output{Kind: "standing_approval", Data: createdGrant}}, true
			}
			return link.Response{}, false
		},
	}
	trace := &standingCommandTrace{Transport: transport}
	controller := client.New(trace)
	defer controller.Close()
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := standingTestRuntime(t, controller)
	tester := mountRuntimeTest(t, func(c *ui.Context) {
		runtimeTestFrame(func() {
			r.mu.Lock()
			queued := r.queue
			r.queue = nil
			r.mu.Unlock()
			for _, fn := range queued {
				fn(c)
			}
			r.standingApprovalsFrame()
		})
	}, 900, 700, 1, "", ui.TesterOptions{})

	wait := func(desc string, ready func() bool) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			tester.Frame()
			if ready() {
				return
			}
			select {
			case <-deadline:
				t.Fatalf("timed out waiting for %s: state=%+v", desc, r.App.Settings.StandingApprovals)
			case <-ticker.C:
			}
		}
	}

	// Wait for controller connection + initial read entering the blocked transport handler.
	wait("initial read in flight", func() bool {
		select {
		case <-firstReadEntered:
			return r.standingApprovals.reading && r.App.Settings.StandingApprovalActions != nil
		default:
			return false
		}
	})

	// Create while initial read is still in flight -> must supersede stale read and fetch fresh list!
	r.App.Settings.StandingApprovals.DialogOpen = true
	r.App.Settings.StandingApprovalActions.Create(settings.StandingApprovalDraft{
		Module:      "assistant",
		Operation:   string(protocol.ToolOperationStartProjectTask),
		ExpiryIndex: 3,
		MaxUsesIdx:  2,
	})
	wait("post-mutation grant projected", func() bool {
		select {
		case <-secondReadDone:
		default:
			return false
		}
		s := r.App.Settings.StandingApprovals
		return !s.Pending && !s.Loading && s.Loaded && len(s.Grants) == 1 && s.Grants[0].ID == createdGrant.ID.String()
	})

	// Now release the stale first read AFTER the fresh post-mutation read already landed.
	unblock()
	for range 5 {
		time.Sleep(5 * time.Millisecond)
		tester.Frame()
	}

	if got := listCalls.Load(); got != 2 {
		t.Fatalf("list_standing_approvals calls = %d, want 2 (stale + post-mutation)", got)
	}
	if len(r.App.Settings.StandingApprovals.Grants) != 1 || r.App.Settings.StandingApprovals.Grants[0].ID != createdGrant.ID.String() {
		t.Fatalf("stale read clobbered post-mutation grant: %+v", r.App.Settings.StandingApprovals.Grants)
	}
}
