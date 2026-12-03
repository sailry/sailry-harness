package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestGroupObserverCanReadButCannotWriteProjectTasks(t *testing.T) {
	t.Parallel()
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		user, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		ctx := WithUser(ctx, user)
		project, err := projectTaskFixtureProject(t, ctx, db, user, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		capture, err := readTurnSettings(ctx, db, turn)
		if err != nil {
			return err
		}
		capture.turn.Roles.GroupObserver = true
		if err := saveTurnSettings(ctx, db, turn, capture); err != nil {
			return err
		}
		if _, err := AuthorizeProjectTaskBoard(ctx, db, session.ID, turn, project.ID, nil, false); err != nil {
			return fmt.Errorf("observer cannot read: %w", err)
		}
		owner := protocol.ProjectTaskOwnerSelection{Human: true}
		if _, err := AuthorizeProjectTaskBoard(ctx, db, session.ID, turn, project.ID, &owner, false); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("observer board write: %v", err)
		}
		input := protocol.StartProjectTaskInput{Project: project.ID, Message: "Run the checks"}
		_, _, err = projectTaskFixtureApproval(ctx, db, session.ID, turn, input, "observer", now)
		if !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("observer dispatch: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProjectTaskAdmissionAndRecovery(t *testing.T) {
	t.Parallel()
	storage, node, source, parent, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	var owner, member protocol.User
	var shared, private protocol.Project
	var approved protocol.ApprovalID
	var request protocol.RequestID
	var frozen turnSettings
	var input protocol.StartProjectTaskInput
	var first, second protocol.ProjectTaskProgress
	var memberConfig protocol.SessionConfig
	write := func(f func(*sql.Conn) error) {
		t.Helper()
		if err := storage.Node.Write(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	write(func(db *sql.Conn) error {
		var err error
		if owner, err = LocalUser(ctx, db); err != nil {
			return err
		}
		if member, err = CreateUser(ctx, db, "Project owner"); err != nil {
			return err
		}
		shared, err = projectTaskFixtureProject(t, ctx, db, member, protocol.ProjectVisibilityShared)
		if err != nil {
			return err
		}
		private, err = projectTaskFixtureProject(t, ctx, db, member, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		worktree := protocol.NewWorktreeID()
		if _, err = db.ExecContext(ctx, `INSERT INTO worktrees(id,project,path,main) VALUES(?1,?2,?3,0)`, worktree.String(), shared.ID.String(), t.TempDir()); err != nil {
			return err
		}
		input = protocol.StartProjectTaskInput{Project: shared.ID, Worktree: &worktree, Message: "Use this worktree", Title: "Project task"}
		if frozen, err = readTurnSettings(ctx, db, parent); err != nil {
			return err
		}
		frozen.turn.Config.Permission = protocol.PermissionFull
		if frozen.configOverride, err = encode(frozen.turn.Config); err != nil {
			return err
		}
		role := protocol.DefaultRoleProfile()
		role.ID, role.Revision, role.Key, role.Name = protocol.NewRoleID(), 7, "review", "Frozen review role"
		frozen.turn.Roles.Profiles = []protocol.RoleProfile{role}
		frozen.turn.Roles.Team = &protocol.TeamReference{ID: protocol.NewTeamID(), Revision: 3}
		frozen.turn.Roles.Instructions = "Frozen team instructions"
		if err = saveTurnSettings(ctx, db, parent, frozen); err != nil {
			return err
		}
		provider, err := readProviderConfiguration(ctx, db, source.Config.Provider)
		if err != nil {
			return err
		}
		provider.Provider.Revision++
		provider.Provider.Endpoint = "http://changed.invalid/v1"
		body, err := encode(provider)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "UPDATE providers SET body=?2 WHERE id=?1", source.Config.Provider.String(), body); err != nil {
			return err
		}
		memberConfig = source.Config
		memberConfig.Provider = protocol.NewProviderID()
		separateProvider := *provider.Provider
		separateProvider.ID, separateProvider.Owner = memberConfig.Provider, &member.ID
		body, err = encode(providerConfiguration{ID: separateProvider.ID, Provider: &separateProvider, Listed: true, Authorizations: map[protocol.CredentialID]providerAuthorization{}})
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "INSERT INTO providers(id,user,body) VALUES(?1,?2,?3)", separateProvider.ID.String(), member.ID.String(), body); err != nil {
			return err
		}
		ownerCtx := WithUser(ctx, owner)
		if _, _, err = projectTaskFixtureApproval(ownerCtx, db, source.ID, parent, protocol.StartProjectTaskInput{Project: private.ID, Message: "Not shared"}, "private", now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("private project of another owner: %v", err)
		}
		wrong := input
		wrong.Worktree = &source.Worktree
		if _, _, err = projectTaskFixtureApproval(ownerCtx, db, source.ID, parent, wrong, "invalid-worktree", now); !projectTaskFaultCode(err, protocol.ErrorCodeNotFound) {
			return fmt.Errorf("worktree outside selected project: %v", err)
		}
		approved, request, err = projectTaskFixtureApproval(ownerCtx, db, source.ID, parent, input, "first", now)
		return err
	})
	ownerCtx := WithUser(ctx, owner)
	start := func(startCtx context.Context, draft protocol.StartProjectTaskInput, approval protocol.ApprovalID, id protocol.RequestID) (progress protocol.ProjectTaskProgress, changes []protocol.Event, err error) {
		err = storage.Node.Write(startCtx, func(db *sql.Conn) error {
			progress, changes, err = StartProjectTask(startCtx, db, node, storage.Profile, source.ID, parent, approval, id, draft)
			return err
		})
		return
	}
	if _, _, err := start(WithUser(ctx, member), input, approved, request); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("another owner's source invocation: %v", err)
	}
	if _, _, err := start(ownerCtx, input, protocol.NewApprovalID(), request); !projectTaskFaultCode(err, protocol.ErrorCodeNotFound) {
		t.Fatalf("uncaptured approval: %v", err)
	}
	wrong := input
	wrong.Worktree = &source.Worktree
	if _, _, err := start(ownerCtx, wrong, approved, request); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("worktree was changed after approval: %v", err)
	}
	var changes []protocol.Event
	var err error
	first, changes, err = start(ownerCtx, input, approved, request)
	if err != nil || len(changes) != 2 || changes[0].Kind != "task_started" || changes[1].Kind != "project_task_work_changed" || first.Session == source.ID || first.Source != source.ID ||
		first.SourceTurn != parent || first.Project != shared.ID || first.Worktree != *input.Worktree || first.Status != protocol.ConversationStatusQueued || first.Work == nil || first.Work.State != protocol.ProjectTaskWorkQueued {
		t.Fatalf("unexpected dispatch: %+v, %v, %v", first, changes, err)
	}
	if team := first.Work.Team; team == nil || team.ID != frozen.turn.Roles.Team.ID || team.Revision == nil || *team.Revision != frozen.turn.Roles.Team.Revision || first.Work.Role != nil || first.Work.ModelExecutor {
		t.Fatalf("task owner did not use the actual frozen team: %+v", first.Work)
	}
	replay, changes, err := start(ownerCtx, input, approved, request)
	if err != nil || len(changes) != 0 || !reflect.DeepEqual(replay, first) {
		t.Fatalf("dispatch was not idempotent: %+v, %v, %v", replay, changes, err)
	}
	changed := input
	changed.Message = "A different effect"
	if _, _, err := start(ownerCtx, changed, approved, request); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("message was changed after approval: %v", err)
	}
	write(func(db *sql.Conn) error {
		secondInput := protocol.StartProjectTaskInput{Project: shared.ID, Message: "Use the main worktree"}
		approval, id, err := projectTaskFixtureApproval(ownerCtx, db, source.ID, parent, secondInput, "second", now)
		if err != nil {
			return err
		}
		second, _, err = StartProjectTask(ownerCtx, db, node, storage.Profile, source.ID, parent, approval, id, secondInput)
		if err != nil {
			return err
		}
		inv, _, err := ClaimNext(ctx, db, now)
		if err != nil || inv == nil {
			return fmt.Errorf("project task was not claimed: %v", err)
		}
		if inv.Session.ID != first.Session || inv.Session.Delegation != nil || inv.Run.Turn != first.Turn || inv.Worktree.ID != *input.Worktree ||
			inv.Message.Text != input.Message || inv.Session.Config.Permission != protocol.PermissionProject || inv.Session.Config.Provider != source.Config.Provider ||
			inv.Session.Config.Model != source.Config.Model || inv.Provider == nil || inv.Provider.Endpoint == "http://changed.invalid/v1" ||
			inv.Turn.Roles.Team == nil || *inv.Turn.Roles.Team != *frozen.turn.Roles.Team || len(inv.Turn.Roles.Profiles) != 1 ||
			inv.Turn.Roles.Profiles[0].Revision != 7 || inv.Turn.Roles.Instructions != frozen.turn.Roles.Instructions {
			return fmt.Errorf("project task did not use the normal queue with its frozen execution: %+v", inv)
		}
		if err = queueFixtureInput(ctx, db, first.Session, first.Turn, now); err != nil {
			return err
		}
		if _, err = appendActivityFixtureText(ctx, db, first.Session, first.Turn, "Public result", now); err != nil {
			return err
		}
		hidden, err := appendActivityFixtureText(ctx, db, first.Session, first.Turn, "Internal result", now)
		if err != nil {
			return err
		}
		if err = hideActivityFixtureEntry(ctx, db, first.Session, first.Turn, hidden.ID, now); err != nil {
			return err
		}
		if _, _, err = FinishTurn(ctx, db, first.Turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
			return err
		}
		if err = queueFixtureInput(ctx, db, source.ID, parent, now); err != nil {
			return err
		}
		_, _, err = FinishTurn(ctx, db, parent, protocol.ConversationStatusCompleted, nil, now)
		return err
	})
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	storage = reopenSchemaFixture(t, storage.Profile, node)
	write(func(db *sql.Conn) error {
		if _, err := RecoverRuns(ctx, db, now.Add(time.Second)); err != nil {
			return err
		}
		out, err := queueFixtureCommand(ownerCtx, db, storage, node, "submit_task", &protocol.CommandSubmitTaskPayload{
			Session: source.ID, Message: protocol.ConversationInput{Text: "How is my task?", References: []protocol.ConversationReference{{Target: protocol.ConversationReferenceTarget{Kind: "project_ref", Data: &shared.ID}, Label: shared.Name}}},
		}, now)
		if err != nil {
			return fmt.Errorf("submit source turn after reopening: %w", err)
		}
		followup := out.Data.(protocol.QueuedTurn).ID
		inv, _, err := ClaimNext(ctx, db, now.Add(time.Second), second.Session)
		if err != nil || inv == nil || inv.Run.Turn != followup {
			return fmt.Errorf("source follow-up was not claimed after reopening: %v", err)
		}
		one := uint16(1)
		page, err := ListProjectTasks(ownerCtx, db, source.ID, followup, protocol.ReadProjectTaskInput{Limit: &one})
		if err != nil || len(page.Tasks) != 1 || page.Tasks[0].Session != second.Session || !page.Tasks[0].Paused || page.NextBefore == nil {
			return fmt.Errorf("first task page after reopening: %+v, %v", page, err)
		}
		page, err = ListProjectTasks(ownerCtx, db, source.ID, followup, protocol.ReadProjectTaskInput{Limit: &one, Before: page.NextBefore})
		if err != nil || page.NextBefore != nil || len(page.Tasks) != 1 || page.Tasks[0].Session != first.Session {
			return fmt.Errorf("second task page after reopening (a project reference must not dispatch): %+v, %v", page, err)
		}
		progress, err := ReadProjectTask(ownerCtx, db, source.ID, followup, first.Session)
		if err != nil || progress.Turn != first.Turn || progress.SourceTurn != parent || progress.Status != protocol.ConversationStatusCompleted || progress.Reply != "Public result" || progress.Work == nil || progress.Work.State != protocol.ProjectTaskWorkInProgress || progress.Work.Detail != "" {
			return fmt.Errorf("progress after reopening: %+v, %v", progress, err)
		}
		memberCtx := WithUser(ctx, member)
		if err := CheckSessionAccess(memberCtx, db, first.Session); err != nil {
			return fmt.Errorf("fixture requires shared project access: %w", err)
		}
		draft := protocol.DefaultConversationStart()
		draft.Project, draft.Config, draft.Execution, draft.Message.Text = &shared.ID, &memberConfig, protocol.ConversationExecutionModel, "My own conversation"
		out, err = queueFixtureCommand(memberCtx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return fmt.Errorf("start project member's ordinary conversation: %w", err)
		}
		other := out.Data.(protocol.QueuedTurn)
		if _, _, err = claimAgentInvocation(ctx, db, other.ID, now); err != nil {
			return err
		}
		_, err = ReadProjectTask(memberCtx, db, other.Session, other.ID, first.Session)
		if !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("project member read another owner's task: %v", err)
		}
		page, err = ListProjectTasks(memberCtx, db, other.Session, other.ID, protocol.ReadProjectTaskInput{})
		if err != nil || len(page.Tasks) != 0 || page.NextBefore != nil {
			return fmt.Errorf("other owner saw dispatch receipts: %+v, %v", page, err)
		}
		if _, err = ReadProjectTask(ownerCtx, db, source.ID, followup, other.Session); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("ordinary shared project history appeared as a dispatch: %v", err)
		}
		if _, err = ReadProjectTask(ownerCtx, db, other.Session, followup, first.Session); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("invoking turn was confused with a different source session: %v", err)
		}
		return nil
	})
}

func projectTaskFixtureProject(t *testing.T, ctx context.Context, db *sql.Conn, owner protocol.User, visibility protocol.ProjectVisibility) (protocol.Project, error) {
	t.Helper()
	draft := protocol.DefaultProjectsDraft()
	draft.Name, draft.Path, draft.Visibility = "Fixture project", t.TempDir(), visibility
	out, _, err := createProject(WithUser(ctx, owner), db, owner.ID, draft, PreparedPaths{Path: draft.Path})
	if err != nil {
		return protocol.Project{}, err
	}
	return out.Data.(protocol.Project), nil
}

func projectTaskFixtureApproval(ctx context.Context, db *sql.Conn, source protocol.SessionID, parent protocol.TurnID, draft protocol.StartProjectTaskInput, callID string, now time.Time) (protocol.ApprovalID, protocol.RequestID, error) {
	return projectTaskFixtureOperationApproval(ctx, db, source, parent, draft, callID, protocol.ToolOperationStartProjectTask, now)
}

func projectTaskFixtureOperationApproval(ctx context.Context, db *sql.Conn, source protocol.SessionID, parent protocol.TurnID, draft protocol.StartProjectTaskInput, callID string, op protocol.ToolOperation, now time.Time) (protocol.ApprovalID, protocol.RequestID, error) {
	const tool = "fixture_project_task"
	args, err := json.Marshal(draft)
	if err != nil {
		return protocol.ApprovalID{}, protocol.RequestID{}, err
	}
	call := canonical.ToolRequest{ID: callID, Name: tool, Arguments: args}
	record := canonical.NewRecord(parent, "message", canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &call}), now)
	record.Provenance.Author = "assistant"
	if _, _, err = AppendCanonical(ctx, db, source, record); err != nil {
		return protocol.ApprovalID{}, protocol.RequestID{}, err
	}
	approval, _, err := BeginApproval(ctx, db, parent, canonical.ToolIdentity{ID: &callID, Name: tool, Arguments: args}, &ApprovalBinding{Tool: tool, Operation: &op, DiscussionProject: true}, now)
	if err != nil {
		return approval.ID, protocol.RequestID{}, err
	}
	if approval.State != protocol.ConversationApprovalStatePending || approval.Source != protocol.ConversationApprovalSourceUser || approval.CanRemember {
		return approval.ID, protocol.RequestID{}, fmt.Errorf("unexpected project task approval: %+v", approval)
	}
	if err = PrepareProjectTaskApproval(ctx, db, approval, draft); err != nil {
		return approval.ID, protocol.RequestID{}, err
	}
	decision := protocol.CommandResolveApprovalPayload{Session: source, Approval: approval.ID, Decision: protocol.ConversationDecision{Kind: "approve"}}
	if _, _, err = resolveApproval(ctx, db, decision); err != nil {
		return approval.ID, protocol.RequestID{}, err
	}
	var id string
	if err = db.QueryRowContext(ctx, `UPDATE agent_approvals SET claimed=1 WHERE id=?1 AND claimed=0 AND json_extract(body,'$.state')='approved' RETURNING request`, approval.ID.String()).Scan(&id); err != nil {
		return approval.ID, protocol.RequestID{}, err
	}
	request, err := protocol.ParseRequestID(id)
	return approval.ID, request, err
}

func projectTaskFaultCode(err error, code protocol.ErrorCode) bool {
	f, ok := errors.AsType[*protocol.Fault](err)
	return ok && f.Code == code
}
