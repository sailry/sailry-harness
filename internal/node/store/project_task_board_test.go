package store

import (
	"database/sql"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectTaskBoardAuthorizesProjectAndOwner(t *testing.T) {
	t.Parallel()
	for _, mode := range []protocol.WorkMode{protocol.WorkModeCode, protocol.WorkModePlan} {
		t.Run(string(mode), func(t *testing.T) {
			storage, _, session, turn, _ := agentHistoryFixture(t, mode)
			ctx := t.Context()
			if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				local, err := LocalUser(ctx, db)
				if err != nil {
					return err
				}
				owned := WithUser(ctx, local)
				member, err := CreateUser(ctx, db, "Another user")
				if err != nil {
					return err
				}
				project, err := projectTaskFixtureProject(t, ctx, db, local, protocol.ProjectVisibilityPrivate)
				if err != nil {
					return err
				}
				private, err := projectTaskFixtureProject(t, ctx, db, member, protocol.ProjectVisibilityPrivate)
				if err != nil {
					return err
				}
				role := protocol.DefaultRoleProfile()
				role.ID, role.Key, role.Name = protocol.NewRoleID(), "board-owner", "Board owner"
				role, err = putRole(owned, db, role, 0)
				if err != nil {
					return err
				}
				otherRole := role
				otherRole.ID = protocol.NewRoleID()
				otherRole, err = putRole(WithUser(ctx, member), db, otherRole, 0)
				if err != nil {
					return err
				}
				team := protocol.TeamProfile{ID: protocol.NewTeamID(), Key: "board-team", Name: "Board team", Members: []protocol.RoleID{role.ID}}
				team, err = putTeam(owned, db, team, 0)
				if err != nil {
					return err
				}
				human := protocol.ProjectTaskOwnerSelection{Human: true}
				if _, err := AuthorizeProjectTaskBoard(owned, db, session.ID, turn, project.ID, nil, false); err != nil {
					t.Errorf("authorized read failed: %v", err)
				}
				if _, err := AuthorizeProjectTaskBoard(owned, db, session.ID, turn, private.ID, &human, true); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
					t.Errorf("another user's private project was writable: %v", err)
				}
				if _, err := AuthorizeProjectTaskBoard(WithUser(ctx, member), db, session.ID, turn, project.ID, &human, true); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
					t.Errorf("a different user could change the task using this turn: %v", err)
				}
				if mode == protocol.WorkModePlan {
					if _, err := AuthorizeProjectTaskBoard(owned, db, session.ID, turn, project.ID, &human, true); !projectTaskFaultCode(err, protocol.ErrorCodePermissionDenied) {
						t.Errorf("planning could change the task: %v", err)
					}
					return nil
				}
				for _, tc := range []struct {
					name  string
					owner protocol.ProjectTaskOwnerSelection
					want  protocol.ErrorCode
				}{
					{name: "human", owner: human},
					{name: "role", owner: protocol.ProjectTaskOwnerSelection{Role: &protocol.RoleReference{ID: role.ID, Revision: role.Revision}}},
					{name: "team", owner: protocol.ProjectTaskOwnerSelection{Team: &protocol.TeamSelection{ID: team.ID, Revision: &team.Revision}}},
					{name: "stale team", owner: protocol.ProjectTaskOwnerSelection{Team: &protocol.TeamSelection{ID: team.ID, Revision: new(team.Revision + 1)}}, want: protocol.ErrorCodeRevisionConflict},
					{name: "foreign role", owner: protocol.ProjectTaskOwnerSelection{Role: &protocol.RoleReference{ID: otherRole.ID, Revision: otherRole.Revision}}, want: protocol.ErrorCodeNotFound},
					{name: "ambiguous", owner: protocol.ProjectTaskOwnerSelection{Human: true, Role: &protocol.RoleReference{ID: role.ID, Revision: role.Revision}}, want: protocol.ErrorCodeInvalidRequest},
					{name: "missing owner", want: protocol.ErrorCodeInvalidRequest},
				} {
					_, err := AuthorizeProjectTaskBoard(owned, db, session.ID, turn, project.ID, &tc.owner, true)
					if tc.want == "" && err != nil || tc.want != "" && !projectTaskFaultCode(err, tc.want) {
						t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
