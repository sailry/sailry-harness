package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type projectTaskFixtureModule struct {
	serviceTestModule
	permissions           chan protocol.Permission
	operation             protocol.ToolOperation
	allowStandingApproval bool
}

const fixtureProjectTaskTool = "fixture_start_project_task"

func (m projectTaskFixtureModule) ToolsForTurn(_ context.Context, host moduleapi.Host, inv *store.AgentInvocation) ([]engine.Tool, error) {
	association := inv.Session.Association
	if inv.Session.Project != nil || association == nil || association.Namespace != "fixture-project-tasks" || association.Kind != "bot" {
		return nil, nil
	}
	select {
	case m.permissions <- inv.Turn.Config.Permission:
	default:
	}
	tool, err := host.ScopedTool(inv, moduleapi.ScopedToolConfig{
		Spec: moduleapi.ToolSpec{
			Name: fixtureProjectTaskTool, Operation: m.operation, Description: "Manage project work", Initial: true,
		},
		AllowStandingApproval: m.allowStandingApproval,
	})
	return []engine.Tool{tool}, err
}

func TestProjectTaskRequiresOneTimeUserApprovalInFullMode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, decision string
		operation      protocol.ToolOperation
	}{
		{"deny", "deny", protocol.ToolOperationStartProjectTask},
		{"approve", "approve", protocol.ToolOperationStartProjectTask},
		{"approve unassigned todo", "approve", protocol.ToolOperationCreateProjectTodo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			script := &harnessToolScript{}
			permissions := make(chan protocol.Permission, 1)
			node, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
				Headless: true, MCP: fixtureMCPOptions(), Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{projectTaskFixtureModule{serviceTestModule: serviceTestModule("fixture-project-tasks"), permissions: permissions, operation: tc.operation}}},
				Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = node.Stop(context.Background()) }()
			provider := seedFixtureModelProvider(t, node)
			project := protocol.DefaultProjectsDraft()
			project.Name, project.Path = "Target project", t.TempDir()
			project.Source = protocol.ProjectsSource{Kind: "local"}
			target := commandFixture(t, node, protocol.Command{Kind: "create_project", Data: project}).Data.(protocol.Project)
			input := protocol.StartProjectTaskInput{Project: target.ID, Message: "Do the approved work"}
			if tc.operation == protocol.ToolOperationCreateProjectTodo {
				input.Project = protocol.ProjectID{}
			}
			arguments, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			script.mu.Lock()
			script.calls = [][2]string{{fixtureProjectTaskTool, string(arguments)}}
			script.mu.Unlock()
			feed, err := node.Subscribe(ctx, node.ID(), protocol.Topic{Kind: "node"})
			if err != nil {
				t.Fatal(err)
			}
			defer feed.Close()
			draft := protocol.DefaultConversationStart()
			draft.Association = &protocol.ConversationAssociation{Namespace: "fixture-project-tasks", Kind: "bot", ID: "direct-message"}
			config := protocol.DefaultSessionConfig()
			config.Provider, config.Model, config.Permission, config.Mode = provider.ID, provider.DefaultModel, protocol.PermissionFull, protocol.WorkModeCode
			draft.Config, draft.Execution, draft.Message.Text = &config, protocol.ConversationExecutionModel, "Please dispatch this task"
			turn := commandFixture(t, node, protocol.Command{Kind: "start_session", Data: draft}).Data.(protocol.QueuedTurn)
			var handled bool
			for {
				var history protocol.ConversationHistory
				var count int
				if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
					var err error
					history, err = store.ReadConversation(ctx, db, turn.Session, nil, 100)
					if err != nil {
						return err
					}
					return db.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE project=?1", target.ID.String()).Scan(&count)
				}); err != nil {
					t.Fatal(err)
				}
				if !handled && count != 0 {
					t.Fatalf("project task created a session before explicit approval: %d", count)
				}
				for _, approval := range history.Page.Approvals {
					if approval.State != protocol.ConversationApprovalStatePending {
						continue
					}
					if handled || approval.Source != protocol.ConversationApprovalSourceUser || approval.CanRemember {
						t.Fatalf("expected a one-time confirmation: %+v", approval)
					}
					select {
					case captured := <-permissions:
						if captured != protocol.PermissionFull {
							t.Fatalf("Bot DM did not execute with Full permission: %s", captured)
						}
					default:
						t.Fatal("approval did not come from the fixture Bot DM")
					}
					resolve := func(decision string) protocol.Command {
						return protocol.Command{Kind: "resolve_approval", Data: protocol.CommandResolveApprovalPayload{
							Session: turn.Session, Approval: approval.ID, Decision: protocol.ConversationDecision{Kind: decision},
						}}
					}
					response := dispatchFixture(t, node, node.ID(), protocol.NewRequest(node.ID(), resolve("approve_session")))
					if response.Fault == nil || response.Fault.Code != protocol.ErrorCodeInvalidRequest {
						t.Fatalf("dispatch approval was reusable: %+v", response)
					}
					commandFixture(t, node, resolve(tc.decision))
					handled = true
				}
				for _, run := range history.Page.Runs {
					if run.Status == protocol.ConversationStatusCompleted {
						want := 0
						if tc.decision == "approve" && tc.operation == protocol.ToolOperationStartProjectTask {
							want = 1
						}
						if !handled || count != want {
							t.Fatalf("%s did not settle as intended: handled=%v, created=%d, want=%d", tc.decision, handled, count, want)
						}
						if tc.operation == protocol.ToolOperationCreateProjectTodo {
							page := commandFixture(t, node, protocol.Command{Kind: "list_project_task_work", Data: &protocol.ListProjectTaskWorkInput{}}).Data.(protocol.ProjectTaskWorkPage)
							if len(page.Tasks) != 1 || page.Tasks[0].State != protocol.ProjectTaskWorkTodo || page.Tasks[0].Project != (protocol.ProjectID{}) || page.Tasks[0].Session != nil || page.Tasks[0].Turn != nil || page.Tasks[0].ModelExecutor {
								t.Fatalf("approved Bot todo did not stay unassigned and unstarted: %+v", page)
							}
						} else if tc.decision == "approve" {
							page := commandFixture(t, node, protocol.Command{Kind: "list_project_task_work", Data: &protocol.ListProjectTaskWorkInput{}}).Data.(protocol.ProjectTaskWorkPage)
							if len(page.Tasks) != 1 || !page.Tasks[0].ModelExecutor || page.Tasks[0].Team != nil || page.Tasks[0].Role != nil {
								t.Fatalf("model-only Bot dispatch has no real executor: %+v", page)
							}
						}
						return
					}
					if run.Status == protocol.ConversationStatusFailed {
						t.Fatalf("source run failed: %+v", run.Error)
					}
				}
				if _, err := feed.Next(ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestProjectTaskScopedToolArguments(t *testing.T) {
	t.Parallel()
	var host nodeModuleHost
	inv := &store.AgentInvocation{}
	project, session := protocol.NewProjectID(), protocol.NewSessionID()
	otherProject := protocol.NewProjectID()
	inv.Message.References = []protocol.ConversationReference{{Target: protocol.ConversationReferenceTarget{Kind: "project_ref", Data: &project}}}
	for _, test := range []struct {
		operation protocol.ToolOperation
		readOnly  bool
		approval  bool
		board     bool
		valid     []string
		invalid   []string
	}{
		{protocol.ToolOperationStartProjectTask, false, true, false,
			[]string{fmt.Sprintf(`{"project":%q,"message":"Run this task"}`, project)},
			[]string{`{"message":"Run this task"}`, fmt.Sprintf(`{"project":%q,"message":"Run this task","source_session":%q}`, project, session),
				fmt.Sprintf(`{"project":%q,"message":"Run this task","source_long_task":true}`, project),
				fmt.Sprintf(`{"project":%q,"message":"Run this task","source_model":{"provider":%q,"model":"selected"}}`, project, protocol.NewProviderID()),
				fmt.Sprintf(`{"project":%q,"message":"Run this task","owner":%q}`, project, session)}},
		{protocol.ToolOperationCreateProjectTodo, false, true, false,
			[]string{`{"message":"Keep this for later"}`, fmt.Sprintf(`{"project":%q,"message":"Keep this for later"}`, project)},
			[]string{fmt.Sprintf(`{"worktree":%q,"message":"Worktree without a project"}`, protocol.NewWorktreeID()), `{"owner":"another user","message":"not allowed"}`,
				fmt.Sprintf(`{"message":"Keep this for later","source_model":{"provider":%q,"model":"selected"}}`, protocol.NewProviderID())}},
		{protocol.ToolOperationCreateProjectTodo, false, false, true,
			[]string{fmt.Sprintf(`{"project":%q,"title":"Todo","message":"Keep this for later","human":true}`, project)},
			[]string{`{"title":"Todo","message":"Missing project"}`,
				fmt.Sprintf(`{"project":%q,"title":"Todo","message":"Wrong mentioned project"}`, otherProject),
				fmt.Sprintf(`{"project":%q,"title":"Todo","message":"Invalid executor","worktree":%q}`, project, protocol.NewWorktreeID())}},
		{protocol.ToolOperationAssignProjectTaskOwner, false, false, true,
			[]string{fmt.Sprintf(`{"project":%q,"item":1,"revision":2,"human":true}`, project),
				fmt.Sprintf(`{"project":%q,"item":1,"revision":2,"role":{"id":%q,"revision":3}}`, project, protocol.NewRoleID())},
			[]string{fmt.Sprintf(`{"project":%q,"item":1,"human":true}`, project),
				fmt.Sprintf(`{"project":%q,"item":0,"revision":2,"human":true}`, project),
				fmt.Sprintf(`{"project":%q,"item":1,"revision":2,"executor":"self"}`, project)}},
		{protocol.ToolOperationReadProjectTask, true, false, false,
			[]string{`{}`, `{"before":"12","limit":1}`, fmt.Sprintf(`{"session":%q}`, session)},
			[]string{fmt.Sprintf(`{"session":%q,"limit":1}`, session), fmt.Sprintf(`{"project":%q,"item":1}`, project)}},
		{protocol.ToolOperationReadProjectTask, true, false, true,
			[]string{`{}`, `{"before":"12","limit":1}`, fmt.Sprintf(`{"session":%q}`, session), fmt.Sprintf(`{"project":%q,"item":1}`, project)},
			[]string{`{"item":1}`, fmt.Sprintf(`{"session":%q,"limit":1}`, session), fmt.Sprintf(`{"source_session":%q}`, session),
				fmt.Sprintf(`{"project":%q,"work":true}`, project)}},
	} {
		cfg := moduleapi.ScopedToolConfig{Spec: moduleapi.ToolSpec{Name: "fixture_project_task", Operation: test.operation}}
		if test.board {
			inv.Session.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: protocol.GroupChatAssociationKind, ID: "sailry"}
			host.discussionProject = true
			cfg.ProjectTaskBoard = struct{ moduleapi.ProjectTaskBoard }{}
		} else {
			inv.Session.Association = nil
			host.discussionProject = false
		}
		tool, err := host.ScopedTool(inv, cfg)
		if err != nil || tool.ReadOnly != test.readOnly || tool.Approval != test.approval || len(tool.SchemaJSON) == 0 {
			t.Fatalf("invalid native tool policy for %s: %v", test.operation, err)
		}
		if _, err := host.buildScopedTool(inv, protocol.PluginReference{Name: "non-native"}, cfg); err == nil {
			t.Fatalf("a package registered native operation %s", test.operation)
		}
		for _, args := range test.valid {
			call := canonical.ToolRequest{ID: "fixture", Arguments: []byte(args)}
			if err := tool.Prepare(t.Context(), call); err != nil {
				t.Errorf("%s rejected %s: %v", test.operation, args, err)
			}
			tool.ReleasePrepared(call)
		}
		for _, args := range test.invalid {
			if err := tool.Prepare(t.Context(), canonical.ToolRequest{ID: "fixture", Arguments: []byte(args)}); err == nil {
				t.Errorf("%s accepted %s", test.operation, args)
			}
		}
	}
}

func TestMatchesTaskBoardProjectLeadScopeAndCustomToolBinding(t *testing.T) {
	t.Parallel()
	leadProject := protocol.NewProjectID()
	otherProject := protocol.NewProjectID()
	leadAssoc := &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      protocol.ProjectLeadAssociationKind,
		ID:        "project:" + leadProject.String(),
	}
	otherMention := []protocol.ConversationReference{{
		Label:  "@other",
		Target: protocol.ConversationReferenceTarget{Kind: "project_ref", Data: &otherProject},
	}}

	// Matching lead project succeeds with no references AND even if another project was mentioned.
	for _, call := range []scopedToolCall{
		{projectCreate: &protocol.CreateProjectTodoInput{Project: leadProject}},
		{projectAssign: &protocol.AssignProjectTaskOwnerInput{Project: leadProject}},
		{projectStart: &protocol.StartProjectTaskInput{Project: leadProject}},
		{projectRead: &protocol.ReadProjectTaskInput{Project: &leadProject}},
		{projectRead: &protocol.ReadProjectTaskInput{}},
	} {
		if !call.matchesTaskBoardProject(leadAssoc, nil) {
			t.Fatalf("lead session rejected its own project without references: %+v", call)
		}
		if !call.matchesTaskBoardProject(leadAssoc, otherMention) {
			t.Fatalf("lead session rejected its own project when another project was mentioned: %+v", call)
		}
	}

	// Foreign project is always rejected in a project_lead session, even if @mentioned.
	for _, call := range []scopedToolCall{
		{projectCreate: &protocol.CreateProjectTodoInput{Project: otherProject}},
		{projectAssign: &protocol.AssignProjectTaskOwnerInput{Project: otherProject}},
		{projectStart: &protocol.StartProjectTaskInput{Project: otherProject}},
		{projectStart: &protocol.StartProjectTaskInput{}},
		{projectRead: &protocol.ReadProjectTaskInput{Project: &otherProject}},
	} {
		if call.matchesTaskBoardProject(leadAssoc, nil) {
			t.Fatalf("lead session allowed foreign/empty project: %+v", call)
		}
		if call.matchesTaskBoardProject(leadAssoc, otherMention) {
			t.Fatalf("lead session allowed @mentioned foreign project: %+v", call)
		}
	}

	// BuildCustomTool attaches ApprovalBinding only when DiscussionAllowed is true.
	allowedTool, err := moduleapi.BuildCustomTool(moduleapi.ToolSpec{
		Name:              "lead_tool",
		Description:       "Lead tool",
		Parameters:        json.RawMessage(`{"type":"object"}`),
		ReadOnly:          true,
		DiscussionAllowed: true,
	}, "", func(context.Context, canonical.ToolRequest) engine.ToolResult { return engine.ToolResult{} })
	if err != nil {
		t.Fatal(err)
	}
	if allowedTool.Binding == nil || !allowedTool.Binding.DiscussionAllowed || allowedTool.Binding.Tool != "lead_tool" || allowedTool.Binding.Owner != (protocol.PluginReference{}) || allowedTool.Binding.Operation != nil {
		t.Fatalf("unexpected DiscussionAllowed binding: %+v", allowedTool.Binding)
	}

	plainTool, err := moduleapi.BuildCustomTool(moduleapi.ToolSpec{
		Name:        "plain_tool",
		Description: "Plain tool",
		Parameters:  json.RawMessage(`{"type":"object"}`),
		ReadOnly:    true,
	}, "", func(context.Context, canonical.ToolRequest) engine.ToolResult { return engine.ToolResult{} })
	if err != nil {
		t.Fatal(err)
	}
	if plainTool.Binding != nil {
		t.Fatalf("expected nil binding when DiscussionAllowed is false, got %+v", plainTool.Binding)
	}
}

type approvalObserverFixtureModule struct {
	projectTaskFixtureModule
	pending chan moduleapi.ApprovalPendingEvent
	host    chan moduleapi.Host
	userCtx chan context.Context
}

func (m approvalObserverFixtureModule) OnApprovalPending(ctx context.Context, host moduleapi.Host, ev moduleapi.ApprovalPendingEvent) {
	select {
	case m.userCtx <- ctx:
	default:
	}
	select {
	case m.host <- host:
	default:
	}
	select {
	case m.pending <- ev:
	default:
	}
}

func TestApprovalPendingObserverAndSessionApprovalHost(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	script := &harnessToolScript{}
	pendingCh := make(chan moduleapi.ApprovalPendingEvent, 1)
	hostCh := make(chan moduleapi.Host, 1)
	userCtxCh := make(chan context.Context, 1)
	mod := approvalObserverFixtureModule{
		projectTaskFixtureModule: projectTaskFixtureModule{
			serviceTestModule: serviceTestModule("fixture-project-tasks"),
			permissions:       make(chan protocol.Permission, 1),
			operation:         protocol.ToolOperationStartProjectTask,
		},
		pending: pendingCh,
		host:    hostCh,
		userCtx: userCtxCh,
	}
	node, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless: true,
		MCP:      fixtureMCPOptions(),
		Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
		Model:    func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = node.Stop(context.Background()) }()

	provider := seedFixtureModelProvider(t, node)
	project := protocol.DefaultProjectsDraft()
	project.Name, project.Path = "Target project", t.TempDir()
	project.Source = protocol.ProjectsSource{Kind: "local"}
	target := commandFixture(t, node, protocol.Command{Kind: "create_project", Data: project}).Data.(protocol.Project)
	arguments, err := json.Marshal(protocol.StartProjectTaskInput{Project: target.ID, Message: "Do approved work"})
	if err != nil {
		t.Fatal(err)
	}
	script.mu.Lock()
	script.calls = [][2]string{{fixtureProjectTaskTool, string(arguments)}}
	script.mu.Unlock()

	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: "fixture-project-tasks", Kind: "bot", ID: "direct-message"}
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Permission, config.Mode = provider.ID, provider.DefaultModel, protocol.PermissionFull, protocol.WorkModeCode
	draft.Config, draft.Execution, draft.Message.Text = &config, protocol.ConversationExecutionModel, "Run it"
	turn := commandFixture(t, node, protocol.Command{Kind: "start_session", Data: draft}).Data.(protocol.QueuedTurn)

	var ev moduleapi.ApprovalPendingEvent
	var host moduleapi.Host
	var userCtx context.Context
	select {
	case ev = <-pendingCh:
		host = <-hostCh
		userCtx = <-userCtxCh
	case <-ctx.Done():
		t.Fatal("timed out waiting for OnApprovalPending")
	}
	if ev.Session != turn.Session || ev.Tool != fixtureProjectTaskTool || ev.Approval.State != protocol.ConversationApprovalStatePending {
		t.Fatalf("unexpected pending event: %+v", ev)
	}
	approvalHost, ok := host.(moduleapi.SessionApprovalHost)
	if !ok {
		t.Fatal("nodeModuleHost does not implement SessionApprovalHost")
	}
	listed, err := approvalHost.ListPendingSessionApprovals(userCtx, ev.Session)
	if err != nil || len(listed) != 1 || listed[0].Approval.ID != ev.Approval.ID || listed[0].Tool != fixtureProjectTaskTool {
		t.Fatalf("ListPendingSessionApprovals = (%+v, %v)", listed, err)
	}
	if _, err := approvalHost.ResolveSessionApproval(userCtx, ev.Session, ev.Approval.ID, protocol.ConversationDecision{Kind: "approve_session"}); err == nil {
		t.Fatal("ResolveSessionApproval unexpectedly allowed reusable approve_session")
	}
	sameTurnHost := node.moduleHostFor(mod)
	sameTurnHost.turnSession = ev.Session
	if _, err := sameTurnHost.ResolveSessionApproval(userCtx, ev.Session, ev.Approval.ID, protocol.ConversationDecision{Kind: "approve"}); err == nil {
		t.Fatal("ResolveSessionApproval unexpectedly allowed same-session self-approval")
	}
	otherTurnHost := node.moduleHostFor(mod)
	otherTurnHost.turnSession = protocol.NewSessionID()
	resolved, err := otherTurnHost.ResolveSessionApproval(userCtx, ev.Session, ev.Approval.ID, protocol.ConversationDecision{Kind: "approve"})
	if err != nil || resolved.State != protocol.ConversationApprovalStateApproved {
		t.Fatalf("ResolveSessionApproval = (%+v, %v)", resolved, err)
	}
	// Wait for the turn to complete after waking from approval resolution.
	feed, err := node.Subscribe(ctx, node.ID(), protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	for {
		var history protocol.ConversationHistory
		if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			history, err = store.ReadConversation(ctx, db, turn.Session, nil, 100)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, run := range history.Page.Runs {
			if run.Status == protocol.ConversationStatusCompleted {
				return
			}
			if run.Status == protocol.ConversationStatusFailed {
				t.Fatalf("turn failed after approval: %+v", run.Error)
			}
		}
		if _, err := feed.Next(ctx); err != nil {
			t.Fatal(err)
		}
	}
}
