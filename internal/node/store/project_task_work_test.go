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
		owned := WithProjectExecutorMode(WithUser(ctx, owner), protocol.WorkModeFlagship, nil)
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
		draft.SourceLongTask = true
		work, events, err := start(draft)
		if err != nil || work.ID != todo.ID || work.Project != project.ID || work.State != protocol.ProjectTaskWorkQueued || work.Session == nil || work.Turn == nil || len(events) != 2 {
			return fmt.Errorf("todo didn't promote in place: %+v, %v, %v", work, events, err)
		}
		replay, events, err := start(draft)
		if err != nil || replay.Session == nil || *replay.Session != *work.Session || len(events) != 0 {
			return fmt.Errorf("stable task admitted twice: %+v, %v, %v", replay, events, err)
		}
		changed := draft
		changed.SourceLongTask = false
		if _, _, err := start(changed); !projectTaskFaultCode(err, protocol.ErrorCodeConflict) {
			return fmt.Errorf("same ID changed long task policy: %v", err)
		}
		changed = draft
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
		if err != nil || inv == nil || inv.ProjectTask == nil || !inv.Message.LongTask || inv.ProjectTask.ID != id || inv.ProjectTask.State != protocol.ProjectTaskWorkInProgress || len(events) == 0 || events[len(events)-1].Kind != "project_task_work_changed" {
			return fmt.Errorf("claim did not start the task: %+v, %v, %v", inv, events, err)
		}
		input := protocol.ReportProjectTaskInput{State: protocol.ProjectTaskWorkNeedsInput, Detail: "Which branch is the target?"}
		if _, _, err := ReportProjectTaskWork(owned, db, source.ID, parent, input, "", now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("source Bot impersonated the worker: %v", err)
		}
		if _, _, err := ReportProjectTaskWork(WithUser(ctx, other), db, *work.Session, *work.Turn, input, "", now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("collaborator impersonated the worker: %v", err)
		}
		timedOut := inv.Run
		timedOut.Status = protocol.ConversationStatusCompleted
		paused, events, err := CompleteProjectTaskTurn(owned, db, *work.Session, timedOut, "Approval required.", "", true, now)
		if err != nil || paused == nil || paused.State != protocol.ProjectTaskWorkNeedsInput || paused.Detail != "Approval required." || len(events) != 1 {
			return fmt.Errorf("timeout did not leave work awaiting input: %+v, %v, %v", paused, events, err)
		}
		report, events, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, input, "", now)
		if err != nil || report.State != input.State || report.Detail != input.Detail || report.Revision <= work.Revision || len(events) != 1 {
			return fmt.Errorf("worker could not report: %+v, %v, %v", report, events, err)
		}
		answered := inv.Run
		answered.Status = protocol.ConversationStatusCompleted
		waiting, events, err := CompleteProjectTaskTurn(owned, db, *work.Session, answered, "Waiting for your answer.", "", false, now)
		if err != nil || waiting == nil || waiting.State != protocol.ProjectTaskWorkNeedsInput || waiting.Revision != report.Revision || len(events) > 0 {
			return fmt.Errorf("closing reply replaced an explicit request for input: %+v, %v", waiting, err)
		}
		delivery := protocol.ReportProjectTaskInput{State: protocol.ProjectTaskWorkSubmitted, Detail: "Verified the deliverable."}
		submitted, _, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, delivery, "", now.Add(time.Second))
		if err != nil || submitted.ReportTurn == nil || *submitted.ReportTurn != *work.Turn || submitted.ReportTurnStartedAt != now.UnixMilli() {
			return fmt.Errorf("submission did not retain the run start: %+v, %v", submitted, err)
		}
		duplicate, events, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, delivery, "", now.Add(time.Second))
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
		if _, _, err := ReportProjectTaskWork(owned, db, *work.Session, *work.Turn, input, "", now.Add(time.Second)); !projectTaskFaultCode(err, protocol.ErrorCodeConflict) {
			return fmt.Errorf("same turn replaced a submitted delivery: %v", err)
		}
		if _, _, err = FinishTurn(ctx, db, *work.Turn, protocol.ConversationStatusCompleted, nil, now.Add(2*time.Second)); err != nil {
			return err
		}
		correction := protocol.CommandSubmitTaskPayload{
			Session: *work.Session, ExpectedDeliveryRevision: &submitted.Revision, Message: protocol.ConversationInput{Text: "Please revise and resubmit the work."},
		}
		out, err := queueFixtureCommand(owned, db, storage, node, "submit_task", &correction, now.Add(3*time.Second))
		if err != nil {
			return err
		}
		followUp := out.Data.(protocol.QueuedTurn)
		repeated, err := queueFixtureCommand(owned, db, storage, node, "submit_task", &correction, now.Add(3*time.Second))
		if err != nil || repeated.Data.(protocol.QueuedTurn).ID != followUp.ID {
			return fmt.Errorf("retry while work is queued did not recover its original turn: %v", err)
		}
		correction.Message.Text = "Different work with the same delivery revision"
		if _, err = queueFixtureCommand(owned, db, storage, node, "submit_task", &correction, now.Add(3*time.Second)); !projectTaskFaultCode(err, protocol.ErrorCodeRevisionConflict) {
			return fmt.Errorf("changed follow-up reused a consumed revision: %v", err)
		}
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
		revised, events, err := ReportProjectTaskWork(owned, db, *work.Session, followUp.ID, delivery, "", now.Add(5*time.Second))
		if err != nil || revised.ID != id || revised.Session == nil || *revised.Session != *work.Session || revised.Turn == nil || *revised.Turn != *work.Turn ||
			revised.ReportTurn == nil || *revised.ReportTurn != followUp.ID || revised.ReportTurnStartedAt != started.UnixMilli() || revised.Revision != submitted.Revision+1 || len(events) != 1 {
			return fmt.Errorf("new user turn could not submit against the original task: %+v, %v, %v", revised, events, err)
		}
		if _, _, err = FinishTurn(ctx, db, followUp.ID, protocol.ConversationStatusCompleted, nil, now.Add(6*time.Second)); err != nil {
			return err
		}
		// Verify CompleteProjectTaskTurn automatically records a completed follow-up turn without report_project_task.
		out2, err := queueFixtureCommand(owned, db, storage, node, "submit_task", &protocol.CommandSubmitTaskPayload{
			Session: *work.Session, Message: protocol.ConversationInput{Text: "Run final check."},
		}, now.Add(7*time.Second))
		if err != nil {
			return err
		}
		autoTurn := out2.Data.(protocol.QueuedTurn)
		autoStart := now.Add(8 * time.Second)
		autoInv, _, err := ClaimNext(ctx, db, autoStart)
		if err != nil || autoInv == nil || autoInv.Run.Turn != autoTurn.ID {
			return fmt.Errorf("auto turn did not start: %+v, %v", autoInv, err)
		}
		autoRun := autoInv.Run
		autoRun.Status = protocol.ConversationStatusFailed
		if ignored, evs, err := CompleteProjectTaskTurn(owned, db, *work.Session, autoRun, "failed", "", false, now.Add(9*time.Second)); err != nil || ignored != nil || len(evs) != 0 {
			return fmt.Errorf("failed turn should not mark work submitted: %+v, %v, %v", ignored, evs, err)
		}
		autoRun.Status = protocol.ConversationStatusCompleted
		autoWork, autoEvs, err := CompleteProjectTaskTurn(owned, db, *work.Session, autoRun, "Final check passed.", "", false, now.Add(9*time.Second))
		if err != nil || autoWork == nil || autoWork.State != protocol.ProjectTaskWorkSubmitted || autoWork.Detail != "Final check passed." ||
			autoWork.ReportTurn == nil || *autoWork.ReportTurn != autoTurn.ID || len(autoEvs) != 1 {
			return fmt.Errorf("CompleteProjectTaskTurn did not record completed turn: %+v, %v, %v", autoWork, autoEvs, err)
		}
		// Replay of the same turn is idempotent.
		replayWork, replayEvs, err := CompleteProjectTaskTurn(owned, db, *work.Session, autoRun, "Final check passed.", "", false, now.Add(10*time.Second))
		if err != nil || replayWork == nil || replayWork.Revision != autoWork.Revision || len(replayEvs) != 0 {
			return fmt.Errorf("CompleteProjectTaskTurn replay was not idempotent: %+v, %v, %v", replayWork, replayEvs, err)
		}
		startCursor, err := EventCursor(owned, db)
		if err != nil {
			return err
		}
		var changes []protocol.Event
		for range 65 {
			changes = append(changes, autoEvs[0])
		}
		eventsWritten, err := RecordEvents(owned, db, node, changes)
		if err != nil {
			return err
		}
		query := protocol.ListProjectTaskWorkInput{AfterEvent: &startCursor}
		first, err := ListProjectTaskWork(owned, db, query, nil)
		if err != nil || len(first.Tasks) != 1 || first.Tasks[0].Revision != autoWork.Revision || first.ThroughEvent == nil || *first.ThroughEvent != eventsWritten[63].Cursor {
			return fmt.Errorf("first owner report page = %+v, %v", first, err)
		}
		query.AfterEvent = first.ThroughEvent
		second, err := ListProjectTaskWork(owned, db, query, nil)
		if err != nil || len(second.Tasks) != 1 || second.ThroughEvent == nil || *second.ThroughEvent != eventsWritten[64].Cursor {
			return fmt.Errorf("second owner report page = %+v, %v", second, err)
		}
		stranger, err := ListProjectTaskWork(WithUser(ctx, other), db, query, nil)
		if err != nil || len(stranger.Tasks) != 0 || stranger.ThroughEvent == nil || *stranger.ThroughEvent != *second.ThroughEvent {
			return fmt.Errorf("shared project returned another user's report = %+v, %v", stranger, err)
		}
		future := *second.ThroughEvent + 1
		restored, err := ListProjectTaskWork(owned, db, protocol.ListProjectTaskWorkInput{AfterEvent: &future}, nil)
		if err != nil || len(restored.Tasks) != 1 || restored.Tasks[0].ID != id {
			return fmt.Errorf("restored event counter skipped existing work = %+v, %v", restored, err)
		}
		call, err := delegationFixtureCall(owned, db, autoTurn.ID, "spawn_agent", map[string]any{"task": "Check remaining changes", "background": true}, now)
		if err != nil {
			return err
		}
		child, _, err := DelegateAgent(owned, db, node, autoTurn.ID, call, nil, true, now)
		if err != nil {
			return err
		}
		stop := protocol.StopProjectTaskInput{Task: id, Session: *work.Session}
		if _, _, err := stopProjectTask(WithUser(ctx, other), db, stop, now); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("another user could stop a shared project's task: %v", err)
		}
		if _, _, err := stopProjectTask(owned, db, stop, now); err != nil {
			return err
		}
		childRun, err := ReadAgentRun(owned, db, child.Run.Turn)
		if err != nil || childRun.Status != protocol.ConversationStatusCancelled {
			return fmt.Errorf("cancelled task left delegated work queued: %s, %v", childRun.Status, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProjectTaskMemoryRequiresRecordedRoleSelection(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name             string
		selectedInSource bool
		assignedAtStart  bool
	}{
		{name: "sole available Bot"},
		{name: "Bot selected in the source", selectedInSource: true},
		{name: "explicit legacy dispatch", assignedAtStart: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			storage, node, source, parent, now := agentHistoryFixture(t, protocol.WorkModeCode)
			ctx := t.Context()
			if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				owner, err := LocalUser(ctx, db)
				if err != nil {
					return err
				}
				owned := WithUser(ctx, owner)
				project, err := projectTaskFixtureProject(t, owned, db, owner, protocol.ProjectVisibilityPrivate)
				if err != nil {
					return err
				}
				_, role, err := putGroupRecipient(owned, db, "review", source.Config)
				if err != nil {
					return err
				}
				ref := protocol.RoleReference{ID: role.ID, Revision: role.Revision}
				frozen, err := readTurnSettings(owned, db, parent)
				if err != nil {
					return err
				}
				frozen.turn.Roles, err = SelectSessionRoles(owned, db, node, protocol.DefaultRoleSnapshot(), []protocol.RoleReference{ref})
				if err != nil {
					return err
				}
				if test.selectedInSource {
					frozen.turn.Roles.SelectedRole = role.ID
				}
				if err = saveTurnSettings(owned, db, parent, frozen); err != nil {
					return err
				}

				input := protocol.StartProjectTaskInput{Project: project.ID, Message: "Review the project."}
				if test.assignedAtStart {
					input.Role = &ref
				}
				approval, id, err := projectTaskFixtureApproval(owned, db, source.ID, parent, input, "review", now)
				if err != nil {
					return err
				}
				start, _, err := StartProjectTask(owned, db, node, storage.Profile, source.ID, parent, approval, id, input)
				if err != nil {
					return err
				}
				var wantRole *protocol.RoleReference
				var wantBot protocol.RoleID
				if test.selectedInSource || test.assignedAtStart {
					wantRole, wantBot = &ref, role.ID
				}
				if start.Work == nil || !sameTaskPointer(start.Work.Role, wantRole) || start.Work.ModelExecutor != (wantRole == nil) {
					return fmt.Errorf("wrong executor at dispatch: %+v", start.Work)
				}

				// Restore the historical projection that named the only available
				// Bot. Early explicit dispatches also predate selected_role.
				legacy := *start.Work
				legacy.Role, legacy.ModelExecutor = &ref, false
				body, err := encode(legacy)
				if err != nil {
					return err
				}
				if _, err = db.ExecContext(owned, "UPDATE project_task_work SET body=?2 WHERE id=?1", legacy.ID.String(), body); err != nil {
					return err
				}
				if test.assignedAtStart {
					if _, err = db.ExecContext(owned, "UPDATE turns SET roles=json_remove(roles,'$.selected_role') WHERE id=?1", start.Turn.String()); err != nil {
						return err
					}
				}
				page, err := ListProjectTaskWork(owned, db, protocol.ListProjectTaskWorkInput{Task: &legacy.ID}, nil)
				if err != nil {
					return err
				}
				if len(page.Tasks) != 1 || !sameTaskPointer(page.Tasks[0].Role, wantRole) || page.Tasks[0].ModelExecutor != (wantRole == nil) {
					return fmt.Errorf("wrong executor on recovered card: %+v", page.Tasks)
				}
				inv, _, err := ClaimNext(owned, db, now)
				if err != nil {
					return err
				}
				if inv == nil || inv.Run.Turn != start.Turn || inv.ExecutingBot() != wantBot {
					return fmt.Errorf("recovered task did not execute as %v", wantBot)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
