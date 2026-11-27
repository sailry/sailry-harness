package store

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectTaskTodoPromotionAndWorkScope(t *testing.T) {
	t.Parallel()
	storage, node, source, parent, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		other, err := CreateUser(ctx, db, "Shared project collaborator")
		if err != nil {
			return err
		}
		owned := WithUser(ctx, owner)
		project, err := projectTaskFixtureProject(t, owned, db, owner, protocol.ProjectVisibilityShared)
		if err != nil {
			return err
		}
		draft := protocol.StartProjectTaskInput{Message: "Record the task without a run"}
		approval, id, err := projectTaskFixtureOperationApproval(owned, db, source.ID, parent, draft, "todo", protocol.ToolOperationCreateProjectTodo, now)
		if err != nil {
			return err
		}
		todo, events, err := CreateProjectTodo(owned, db, source.ID, parent, approval, id, draft, now)
		if err != nil || todo.ID != id || todo.State != protocol.ProjectTaskWorkTodo || todo.Project != (protocol.ProjectID{}) || todo.Worktree != (protocol.WorktreeID{}) || todo.Session != nil || todo.Turn != nil || len(events) != 1 {
			return fmt.Errorf("todo unexpectedly dispatched work: %+v, %v, %v", todo, events, err)
		}
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE project=?1", project.ID.String()).Scan(&count); err != nil || count != 0 {
			return fmt.Errorf("todo created a work session: %d, %v", count, err)
		}
		got, err := ReadProjectTaskWork(owned, db, source.ID, parent, protocol.ReadProjectTaskInput{Task: &id})
		if err != nil || got.(protocol.ProjectTaskWork).ID != id {
			return fmt.Errorf("Bot could not read the stable todo: %+v, %v", got, err)
		}
		ownerPage, err := ListProjectTaskWork(owned, db, protocol.ListProjectTaskWorkInput{}, nil)
		if err != nil || len(ownerPage.Tasks) != 1 || ownerPage.Tasks[0].ID != id {
			return fmt.Errorf("the owner's all-projects listing lost the unassigned todo: %+v, %v", ownerPage, err)
		}
		page, err := ListProjectTaskWork(WithUser(ctx, other), db, protocol.ListProjectTaskWorkInput{Task: &id}, nil)
		if err != nil || len(page.Tasks) != 0 {
			return fmt.Errorf("unassigned todo leaked to another user: %+v, %v", page, err)
		}
		defaults, err := ReadDefaults(owned, db)
		if err != nil {
			return err
		}
		defaults.Config = &source.Config
		if _, err = SaveDefaults(owned, db, node, defaults); err != nil {
			return err
		}
		draft.Task = &id
		start := func(input protocol.StartProjectTaskInput) (protocol.ProjectTaskWork, []protocol.Event, error) {
			request := protocol.NewRequest(node, protocol.Command{Kind: "start_project_task", Data: &input})
			body, err := encode(request)
			if err == nil {
				_, err = admission.Admit(owned, db, node, request, body)
			}
			if err != nil {
				return protocol.ProjectTaskWork{}, nil, err
			}
			out, events, err := ExecuteAgentCommand(owned, db, node, storage.Profile, node, request, now)
			return out.Data.(protocol.ProjectTaskWork), events, err
		}
		if _, _, err := start(draft); !projectTaskFaultCode(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("started unassigned work without a project: %v", err)
		}
		draft.Project = project.ID
		work, events, err := start(draft)
		if err != nil || work.ID != todo.ID || work.Project != project.ID || work.State != protocol.ProjectTaskWorkQueued || work.Session == nil || work.Turn == nil || len(events) != 2 {
			return fmt.Errorf("todo didn't promote in place: %+v, %v, %v", work, events, err)
		}
		replay, events, err := start(draft)
		if err != nil || replay.Session == nil || *replay.Session != *work.Session || len(events) != 0 {
			return fmt.Errorf("stable task admitted twice: %+v, %v, %v", replay, events, err)
		}
		changed := draft
		changed.Message = "Changed after admission"
		if _, _, err := start(changed); !projectTaskFaultCode(err, protocol.ErrorCodeConflict) {
			return fmt.Errorf("same ID changed effect: %v", err)
		}
		otherProject, err := projectTaskFixtureProject(t, owned, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		changed = draft
		changed.Project = otherProject.ID
		if _, _, err := start(changed); !projectTaskFaultCode(err, protocol.ErrorCodeConflict) {
			return fmt.Errorf("task ID moved to a different project: %v", err)
		}
		page, err = ListProjectTaskWork(WithUser(ctx, other), db, protocol.ListProjectTaskWorkInput{Task: &id, Project: &project.ID}, nil)
		if err != nil || len(page.Tasks) != 0 {
			return fmt.Errorf("shared project exposed the owner's work: %+v, %v", page, err)
		}
		inv, events, err := ClaimNext(ctx, db, now)
		if err != nil || inv == nil || inv.ProjectTask == nil || inv.ProjectTask.ID != id || inv.ProjectTask.State != protocol.ProjectTaskWorkInProgress || len(events) == 0 || events[len(events)-1].Kind != "project_task_work_changed" {
			return fmt.Errorf("claim did not start the task: %+v, %v, %v", inv, events, err)
		}
		input := protocol.ReportProjectTaskInput{State: protocol.ProjectTaskWorkNeedsInput, Detail: "Which branch is the target?"}
		if _, _, err := ReportProjectTaskWork(owned, db, source.ID, parent, input, now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("source Bot impersonated the worker: %v", err)
		}
		if _, _, err := ReportProjectTaskWork(WithUser(ctx, other), db, *work.Session, *work.Turn, input, now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("collaborator impersonated the worker: %v", err)
		}
		report, events, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, input, now)
		if err != nil || report.State != input.State || report.Detail != input.Detail || report.Revision <= work.Revision || len(events) != 1 {
			return fmt.Errorf("worker could not report: %+v, %v, %v", report, events, err)
		}
		delivery := protocol.ReportProjectTaskInput{State: protocol.ProjectTaskWorkSubmitted, Detail: "Verified the deliverable."}
		submitted, _, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, delivery, now.Add(time.Second))
		if err != nil || submitted.ReportTurn == nil || *submitted.ReportTurn != *work.Turn || submitted.ReportTurnStartedAt != now.UnixMilli() {
			return fmt.Errorf("submission did not retain the run start: %+v, %v", submitted, err)
		}
		duplicate, events, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, delivery, now.Add(time.Second))
		if err != nil || duplicate.Revision != submitted.Revision || len(events) != 0 {
			return fmt.Errorf("same report replay was not idempotent: %+v, %v, %v", duplicate, events, err)
		}
		// Simulate a delivery persisted before we recorded report provenance.
		submitted.ReportTurn, submitted.ReportTurnStartedAt = nil, 0
		body, err := encode(submitted)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "UPDATE project_task_work SET body=?2 WHERE id=?1", work.ID.String(), body); err != nil {
			return err
		}
		if _, _, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, input, now.Add(time.Second)); !projectTaskFaultCode(err, protocol.ErrorCodeConflict) {
			return fmt.Errorf("same turn replaced a submitted delivery: %v", err)
		}
		if _, _, err = FinishTurn(ctx, db, *work.Turn, protocol.ConversationStatusCompleted, nil, now.Add(2*time.Second)); err != nil {
			return err
		}
		out, err := queueFixtureCommand(owned, db, storage, node, "submit_task", &protocol.CommandSubmitTaskPayload{
			Session: *work.Session, Message: protocol.ConversationInput{Text: "Please revise and resubmit the work."},
		}, now.Add(3*time.Second))
		if err != nil {
			return err
		}
		followUp := out.Data.(protocol.QueuedTurn)
		started := now.Add(4 * time.Second)
		inv, _, err = ClaimNext(ctx, db, started)
		if err != nil || inv == nil || inv.Run.Turn != followUp.ID {
			return fmt.Errorf("follow-up did not start: %+v, %v", inv, err)
		}
		automatic := inv.Run
		automatic.Continuation = &protocol.ConversationContinuation{}
		if allowed, err := isProjectTaskUserFollowUp(ctx, db, automatic, work.Turn); err != nil || allowed {
			return fmt.Errorf("automatic continuation could revise a delivery: %v, %v", allowed, err)
		}
		revised, events, err := ReportProjectTaskWork(owned, db, *work.Session, followUp.ID, delivery, now.Add(5*time.Second))
		if err != nil || revised.ID != id || revised.Session == nil || *revised.Session != *work.Session || revised.Turn == nil || *revised.Turn != *work.Turn ||
			revised.ReportTurn == nil || *revised.ReportTurn != followUp.ID || revised.ReportTurnStartedAt != started.UnixMilli() || revised.Revision != submitted.Revision+1 || len(events) != 1 {
			return fmt.Errorf("new user turn could not submit against the original task: %+v, %v, %v", revised, events, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
