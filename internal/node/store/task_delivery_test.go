package store

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectTaskWorkCapturesSourceGroupAndParentTask(t *testing.T) {
	t.Parallel()
	ctx := WithDirectoryDiscussions(t.Context(), DirectoryDiscussions{
		{"example-product", "team_contact"}: {
			Module:              "example",
			DirectoryDiscussion: DirectoryDiscussion{Namespace: "example-product", Kind: "team_contact", Directory: DirectoryTeam},
		},
	})
	storage, node, base, _, now := agentHistoryFixture(t, protocol.WorkModeCode)
	teamID := protocol.NewTeamID()
	parentTask := protocol.NewRequestID()

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		projectPath := t.TempDir()
		projOut, _, err := ExecuteCommand(ctx, db, node, node, "default", protocol.NewRequest(node, protocol.Command{
			Kind: "register_project",
			Data: &protocol.CommandRegisterProjectPayload{
				Name:       "Repo",
				Path:       projectPath,
				Visibility: protocol.ProjectVisibilityPrivate,
			},
		}), PreparedPaths{Path: projectPath})
		if err != nil {
			return err
		}
		project := projOut.Data.(protocol.Project)

		role := protocol.DefaultRoleProfile()
		role.ID, role.Key, role.Name = protocol.NewRoleID(), "lead", "Lead"
		role, err = putRole(ctx, db, role, 0)
		if err != nil {
			return err
		}
		group := protocol.DefaultTeamProfile()
		group.ID, group.Key, group.Name = teamID, "eng", "Engineering"
		group.Members = []protocol.RoleID{role.ID}
		group.Lead = &role.ID
		group, err = putTeam(ctx, db, group, 0)
		if err != nil {
			return err
		}

		draft := protocol.DefaultConversationStart()
		draft.Config = &base.Config
		draft.Message.Text = "Kickoff"
		draft.Association = &protocol.ConversationAssociation{
			Namespace: "example-product",
			Kind:      "team_contact",
			ID:        teamID.String(),
		}
		out, err := queueFixtureCommand(ctx, db, storage, node, "start_session", &draft, now)
		if err != nil {
			return err
		}
		sessID := out.Data.(protocol.QueuedTurn).Session

		taskID := protocol.NewRequestID()
		_, work, _, err := projectTaskWorkRecord(ctx, db, taskID, protocol.StartProjectTaskInput{
			Task:       &taskID,
			Project:    project.ID,
			ParentTask: &parentTask,
			Message:    "Implement API endpoint",
		}, nil, &sessID, nil, false, time.Now())
		if err != nil {
			return err
		}
		if work.SourceGroup == nil || *work.SourceGroup != teamID {
			t.Fatalf("work.SourceGroup = %v, want %v", work.SourceGroup, teamID)
		}
		if work.ParentTask == nil || *work.ParentTask != parentTask {
			t.Fatalf("work.ParentTask = %v, want %v", work.ParentTask, parentTask)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(protocol.ProjectTaskWork{
		ID:          protocol.NewRequestID(),
		Title:       "Work",
		Message:     "Do",
		State:       protocol.ProjectTaskWorkTodo,
		SourceGroup: &teamID,
		ParentTask:  &parentTask,
		Revision:    1,
		CreatedAt:   1,
		UpdatedAt:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded protocol.ProjectTaskWork
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SourceGroup == nil || *decoded.SourceGroup != teamID || decoded.ParentTask == nil || *decoded.ParentTask != parentTask {
		t.Fatalf("round-trip decoded = %+v", decoded)
	}
}
