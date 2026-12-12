package store

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSessionHandoffSwitchBotAndWorktree(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModePlan)
	ctx := t.Context()

	var architect, dev protocol.RoleProfile
	var secondWT, otherProjectWT protocol.WorktreeID

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		arch := protocol.DefaultRoleProfile()
		arch.ID, arch.Key, arch.Name, arch.ReadOnly = protocol.NewRoleID(), "architect", "Architect", true
		var err error
		architect, err = putRole(ctx, db, arch, 0)
		if err != nil {
			return fmt.Errorf("putRole arch: %w", err)
		}
		devRole := protocol.DefaultRoleProfile()
		devRole.ID, devRole.Key, devRole.Name, devRole.ReadOnly = protocol.NewRoleID(), "fullstack", "Full-Stack Dev", false
		dev, err = putRole(ctx, db, devRole, 0)
		if err != nil {
			return fmt.Errorf("putRole dev: %w", err)
		}

		// Ensure base session has a project for worktree switching tests.
		projectID := protocol.NewProjectID()
		if base.Project != nil {
			projectID = *base.Project
		} else {
			if _, err := db.ExecContext(ctx, "INSERT INTO projects(id,name,path,appearance,visibility) VALUES(?1,'base','/tmp/base',X'7B7D','private')", projectID.String()); err != nil {
				return fmt.Errorf("insert base project: %w", err)
			}
			if _, err := db.ExecContext(ctx, "UPDATE sessions SET project=?1 WHERE id=?2", projectID.String(), base.ID.String()); err != nil {
				return fmt.Errorf("update base session project: %w", err)
			}
		}

		// Start session with read-only Architect in plan mode.
		if _, err := queueFixtureCommand(ctx, db, storage, node, "set_session_team", &protocol.CommandSetSessionExecutionPayload{
			Session:          base.ID,
			ExpectedRevision: base.Revision,
			Execution:        protocol.ConversationExecutionTeam,
			Role:             &protocol.RoleReference{ID: architect.ID, Revision: architect.Revision},
		}, now); err != nil {
			return fmt.Errorf("set_session_team: %w", err)
		}

		// Register a second worktree in the same project and one in another project.
		secondWT = protocol.NewWorktreeID()
		if _, err := db.ExecContext(ctx, "INSERT INTO worktrees(id,project,path,main) VALUES(?1,?2,?3,0)",
			secondWT.String(), projectID.String(), "/tmp/handoff-wt-2"); err != nil {
			return fmt.Errorf("insert secondWT: %w", err)
		}
		otherProject := protocol.NewProjectID()
		if _, err := db.ExecContext(ctx, "INSERT INTO projects(id,name,path,appearance,visibility) VALUES(?1,'other','/tmp/other',X'7B7D','private')", otherProject.String()); err != nil {
			return fmt.Errorf("insert otherProject: %w", err)
		}
		otherProjectWT = protocol.NewWorktreeID()
		if _, err := db.ExecContext(ctx, "INSERT INTO worktrees(id,project,path,main) VALUES(?1,?2,?3,1)",
			otherProjectWT.String(), otherProject.String(), "/tmp/other"); err != nil {
			return fmt.Errorf("insert otherProjectWT: %w", err)
		}

		// Mark the fixture's initial turn finished so the session is idle.
		if _, err := db.ExecContext(ctx, "UPDATE agent_runs SET body=CAST(json_set(CAST(body AS TEXT),'$.status','completed') AS BLOB) WHERE turn IN (SELECT id FROM turns WHERE session=?1)", base.ID.String()); err != nil {
			return fmt.Errorf("mark idle: %w", err)
		}

		// Verify context stats on idle session.
		stats, err := ReadSessionContextStats(ctx, db, base.ID)
		if err != nil {
			return fmt.Errorf("ReadSessionContextStats idle: %w", err)
		}
		if stats.Running || stats.Archived || stats.Compacted {
			return fmt.Errorf("unexpected idle stats: %+v", stats)
		}

		// Cross-project worktree switch must fail.
		if _, _, err := SwitchModuleSessionBot(ctx, db, node, "mod/tasks", SessionBotSwitch{
			Session:  base.ID,
			Role:     protocol.RoleReference{ID: dev.ID, Revision: dev.Revision},
			Worktree: otherProjectWT,
		}); err == nil {
			return fmt.Errorf("expected cross-project worktree switch to fail")
		}

		// Switch from read-only Architect (plan) to writable Dev + idle worktree switch.
		switched, events, err := SwitchModuleSessionBot(ctx, db, node, "mod/tasks", SessionBotSwitch{
			Session:  base.ID,
			Role:     protocol.RoleReference{ID: dev.ID, Revision: dev.Revision},
			Worktree: secondWT,
		})
		if err != nil {
			return fmt.Errorf("SwitchModuleSessionBot: %w", err)
		}
		if len(events) == 0 {
			return fmt.Errorf("expected session_changed event")
		}
		if switched.Roles.SelectedRole != dev.ID {
			return fmt.Errorf("selected role = %s, want %s", switched.Roles.SelectedRole, dev.ID)
		}
		if switched.Config.Mode != protocol.WorkModeCode {
			return fmt.Errorf("mode = %s, want code (upgraded from plan)", switched.Config.Mode)
		}
		if switched.Worktree != secondWT {
			return fmt.Errorf("worktree = %s, want %s", switched.Worktree, secondWT)
		}

		// Verify persisted in sessions table.
		reloaded, err := ReadSession(ctx, db, base.ID)
		if err != nil {
			return fmt.Errorf("ReadSession: %w", err)
		}
		if reloaded.Worktree != secondWT || reloaded.Roles.SelectedRole != dev.ID || reloaded.Config.Mode != protocol.WorkModeCode {
			return fmt.Errorf("reloaded session mismatch: %+v", reloaded)
		}

		// Busy session must be rejected with ErrorCodeBusy.
		if _, err := db.ExecContext(ctx, "UPDATE agent_runs SET body=CAST(json_set(CAST(body AS TEXT),'$.status','running') AS BLOB) WHERE turn IN (SELECT id FROM turns WHERE session=?1)", base.ID.String()); err != nil {
			return fmt.Errorf("mark running: %w", err)
		}
		stats, err = ReadSessionContextStats(ctx, db, base.ID)
		if err != nil {
			return fmt.Errorf("ReadSessionContextStats busy: %w", err)
		}
		if !stats.Running {
			return fmt.Errorf("expected Running=true on active session")
		}
		_, _, err = SwitchModuleSessionBot(ctx, db, node, "mod/tasks", SessionBotSwitch{
			Session: base.ID,
			Role:    protocol.RoleReference{ID: architect.ID, Revision: architect.Revision},
		})
		if err == nil {
			return fmt.Errorf("expected busy error on running session")
		}
		var f *protocol.Fault
		if ok := errorAsFault(err, &f); !ok || f.Code != protocol.ErrorCodeBusy {
			return fmt.Errorf("expected ErrorCodeBusy, got %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func errorAsFault(err error, out **protocol.Fault) bool {
	if f, ok := err.(*protocol.Fault); ok {
		*out = f
		return true
	}
	return false
}

func TestNormalizeProjectTaskArgumentsStripsRoleAndTeamPrefixes(t *testing.T) {
	roleID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	projID := protocol.NewProjectID()

	raw := []byte(fmt.Sprintf(
		`{"project":%q,"message":"review","role":{"id":"role:%s","revision":1},"team":{"id":"team:%s","revision":2}}`,
		projID.String(), roleID.String(), teamID.String(),
	))
	normalized := NormalizeProjectTaskArguments(raw)
	var decoded protocol.StartProjectTaskInput
	if err := protocol.DecodeObject(normalized, &decoded, []string{"project", "message"}, true); err != nil {
		t.Fatalf("DecodeObject after NormalizeProjectTaskArguments failed: %v (normalized=%s)", err, normalized)
	}
	if decoded.Role == nil || decoded.Role.ID != roleID || decoded.Role.Revision != 1 {
		t.Fatalf("unexpected decoded role: %+v", decoded.Role)
	}
	if decoded.Team == nil || decoded.Team.ID != teamID || decoded.Team.Revision == nil || *decoded.Team.Revision != 2 {
		t.Fatalf("unexpected decoded team: %+v", decoded.Team)
	}

	withOrch := []byte(fmt.Sprintf(
		`{"project":%q,"title":"Fix","message":"1. Fix","role":{"id":"role:%s","revision":1},"resolves":[1],"supersedes":2,"batch_id":"b1","batch_goal":"cross_review"}`,
		projID.String(), roleID.String(),
	))
	var decodedOrch protocol.StartProjectTaskInput
	if err := protocol.DecodeObject(normalizeStoredStartProjectTaskArguments(withOrch), &decodedOrch, []string{"project", "message"}, true); err != nil {
		t.Fatalf("DecodeObject with orchestration keys failed: %v", err)
	}
	if decodedOrch.Role == nil || decodedOrch.Role.ID != roleID {
		t.Fatalf("unexpected decodedOrch role: %+v", decodedOrch.Role)
	}
}

func TestSessionHandoffSwitchModelExecutorToRole(t *testing.T) {
	t.Parallel()
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		project, err := projectTaskFixtureProject(t, ctx, db, owner, protocol.ProjectVisibilityPrivate)
		if err != nil {
			return err
		}
		_, role, err := putGroupRecipient(ctx, db, "worker", base.Config)
		if err != nil {
			return err
		}
		draft := protocol.DefaultConversationStart()
		draft.Project, draft.Config, draft.Execution = &project.ID, &base.Config, protocol.ConversationExecutionModel
		session, _, err := StartModuleSession(ctx, db, node, storage.Profile, "mod/tasks", draft, "", now)
		if err != nil {
			return err
		}
		work := protocol.ProjectTaskWork{
			ID: protocol.NewRequestID(), Project: project.ID, Session: &session,
			State: protocol.ProjectTaskWorkInProgress, ModelExecutor: true,
		}
		body, err := encode(work)
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO project_task_work(id,owner,project,session,input,body) VALUES(?1,?2,?3,?4,X'7B7D',?5)`,
			work.ID.String(), owner.ID.String(), project.ID.String(), session.String(), body); err != nil {
			return err
		}
		ref := protocol.RoleReference{ID: role.ID, Revision: role.Revision}
		if _, _, err := SwitchModuleSessionBot(ctx, db, node, "mod/tasks", SessionBotSwitch{Session: session, Role: ref}); err != nil {
			return err
		}
		got, err := readProjectTaskWorkForSession(ctx, db, owner.ID, session)
		if err != nil || got == nil || got.ID != work.ID || got.Role == nil || *got.Role != ref || got.ModelExecutor || got.Team != nil {
			return fmt.Errorf("switched task executor: %+v %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestReadRoleContextWindowInTeamAndRebindProjectTaskWork(t *testing.T) {
	t.Parallel()
	storage, node, base, dispatch, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()

	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		second := protocol.DefaultConversationProvider()
		second.ID = protocol.NewProviderID()
		second.Name = "BigCtx"
		second.Endpoint = "https://bigctx.example.test/v1"
		second.Api = protocol.ConversationModelApiResponses
		second.Authentication = protocol.AuthenticationApiKey
		second.Enabled = true
		m := protocol.DefaultConversationModel()
		m.ID, m.Context, m.Output, m.Tools = "big-256k", 256000, 16384, true
		second.Models = []protocol.ConversationModel{m}
		second.DefaultModel = m.ID
		secret := protocol.NewSecret("big-key")
		out, _, err := ExecuteProviderCommand(ctx, db, node, protocol.Request{Command: protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{
			Provider: second, Secret: &secret,
		}}}, nil)
		if err != nil {
			return err
		}
		bigProv := out.Data.(protocol.ConversationProvider).ID

		leadRole := protocol.DefaultRoleProfile()
		leadRole.ID, leadRole.Key, leadRole.Name = protocol.NewRoleID(), "lead", "Lead"
		leadRole.Model = &protocol.RoleModel{Provider: bigProv, Model: "big-256k"}
		leadRole, err = putRole(ctx, db, leadRole, 0)
		if err != nil {
			return err
		}
		memberRole := protocol.DefaultRoleProfile()
		memberRole.ID, memberRole.Key, memberRole.Name = protocol.NewRoleID(), "worker", "Worker"
		memberRole, err = putRole(ctx, db, memberRole, 0)
		if err != nil {
			return err
		}
		team := protocol.DefaultTeamProfile()
		team.ID, team.Key, team.Name = protocol.NewTeamID(), "grp", "Group"
		team.Members = []protocol.RoleID{leadRole.ID, memberRole.ID}
		team.Lead = &leadRole.ID
		team, err = putTeam(ctx, db, team, 0)
		if err != nil {
			return err
		}

		// ReadRoleContextWindowInTeam inherits Lead's 256k context window for unset member.
		win, err := ReadRoleContextWindowInTeam(ctx, db, protocol.RoleReference{ID: memberRole.ID, Revision: memberRole.Revision}, &team.ID)
		if err != nil || win != 256000 {
			return fmt.Errorf("ReadRoleContextWindowInTeam = (%d, %v), want 256000", win, err)
		}

		// RebindProjectTaskWorkSession updates project_task_work.session while preserving SourceGroup.
		local, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		workID := protocol.NewRequestID()
		prevSess := base.ID
		projID := protocol.NewProjectID()
		if base.Project != nil {
			projID = *base.Project
		} else {
			if _, err := db.ExecContext(ctx, "INSERT INTO projects(id,name,path,appearance,visibility,owner) VALUES(?1,'rebind','/tmp/rebind',X'7B7D','private',?2)", projID.String(), local.ID.String()); err != nil {
				return err
			}
			wtID := protocol.NewWorktreeID()
			if _, err := db.ExecContext(ctx, "INSERT INTO worktrees(id,project,path,main) VALUES(?1,?2,'/tmp/rebind',1)", wtID.String(), projID.String()); err != nil {
				return err
			}
		}
		work := protocol.ProjectTaskWork{
			ModelExecutor: true,
			Turn:          &dispatch,
			ID:            workID,
			Project:       projID,
			Session:       &prevSess,
			SourceGroup:   &team.ID,
			State:         protocol.ProjectTaskWorkSubmitted,
		}
		workBody, _ := encode(work)
		if _, err := db.ExecContext(ctx, `INSERT INTO project_task_work(id,owner,project,session,input,body,turn) VALUES(?1,?2,?3,?4,X'7B7D',?5,?6)`,
			workID.String(), local.ID.String(), projID.String(), prevSess.String(), workBody, dispatch.String()); err != nil {
			return err
		}
		nextDraft := protocol.DefaultConversationStart()
		nextDraft.Project = &projID
		nextDraft.Execution = protocol.ConversationExecutionTeam
		nextDraft.Role = &protocol.RoleReference{ID: memberRole.ID, Revision: memberRole.Revision}
		nextDraft.Config = &base.Config
		nextSess, _, err := StartModuleSession(ctx, db, node, storage.Profile, "mod/tasks", nextDraft, "", now)
		if err != nil {
			return err
		}
		another, _, err := StartModuleSession(ctx, db, node, storage.Profile, "mod/tasks", nextDraft, "", now)
		if err != nil {
			return err
		}
		wrongRole := &protocol.RoleReference{ID: leadRole.ID, Revision: leadRole.Revision}
		if err := RebindProjectTaskWorkSession(ctx, db, "mod/tasks", prevSess, nextSess, wrongRole, protocol.WorktreeID{}); err == nil {
			return fmt.Errorf("accepted a role outside the destination roster")
		}
		if err := RebindProjectTaskWorkSession(ctx, db, "mod/tasks", prevSess, nextSess, nextDraft.Role, protocol.WorktreeID{}); err != nil {
			return err
		}
		// A lost reply may retry the same binding. A second destination must
		// never get a successful reply for the now-stale previous session.
		if err := RebindProjectTaskWorkSession(ctx, db, "mod/tasks", prevSess, nextSess, nextDraft.Role, protocol.WorktreeID{}); err != nil {
			return fmt.Errorf("replay rebind: %w", err)
		}
		if err := RebindProjectTaskWorkSession(ctx, db, "mod/tasks", prevSess, another, nextDraft.Role, protocol.WorktreeID{}); err == nil {
			return fmt.Errorf("accepted a stale handoff to a different session")
		}
		if err := RebindProjectTaskWorkSession(ctx, db, "mod/tasks", another, nextSess, nextDraft.Role, protocol.WorktreeID{}); err == nil {
			return fmt.Errorf("replayed a handoff from a different session")
		}
		rebound, err := readProjectTaskWorkForSession(ctx, db, local.ID, nextSess)
		if err != nil || rebound == nil || rebound.ID != workID || rebound.SourceGroup == nil || *rebound.SourceGroup != team.ID ||
			rebound.ModelExecutor || rebound.Team != nil || rebound.Role == nil || *rebound.Role != *nextDraft.Role {
			return fmt.Errorf("rebound project_task_work = (%+v, %v), want workID=%s sourceGroup=%s", rebound, err, workID, team.ID)
		}
		// Old handoffs retained both the new role and the old model flag.
		if _, err := db.ExecContext(ctx, `UPDATE project_task_work SET body=json_set(body,'$.model_executor',json('true')) WHERE id=?1`, workID.String()); err != nil {
			return err
		}
		page, err := ListProjectTaskWork(ctx, db, protocol.ListProjectTaskWorkInput{Task: &workID}, nil)
		if err != nil || len(page.Tasks) != 1 || page.Tasks[0].ModelExecutor || page.Tasks[0].Role == nil || *page.Tasks[0].Role != *nextDraft.Role {
			return fmt.Errorf("recovered handoff: %+v %v", page.Tasks, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
