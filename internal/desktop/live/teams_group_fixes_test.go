package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTeamCatalogPreservesLiveGroupRoster(t *testing.T) {
	leadID := protocol.NewRoleID()
	newMemberID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	snapshot := protocol.Snapshot{
		Roles: []protocol.RoleProfile{
			{ID: leadID, Key: "lead", Name: "Lead Bot", Revision: 1},
			{ID: newMemberID, Key: "qa", Name: "QA Bot", Revision: 1},
		},
		Teams: []protocol.TeamProfile{{
			ID:      teamID,
			Key:     "dev-group",
			Name:    "Dev Group",
			Lead:    &leadID,
			Members: []protocol.RoleID{leadID, newMemberID},
		}},
	}
	// Simulate an older group session whose captured snapshot only had Lead Bot.
	staleRoles := protocol.RoleSnapshot{
		Execution: protocol.ConversationExecutionTeam,
		Team:      &protocol.TeamReference{ID: teamID, Revision: 1},
		Profiles:  []protocol.RoleProfile{{ID: leadID, Key: "lead", Name: "Lead Bot", Revision: 1}},
	}
	teams := teamCatalog(snapshot, staleRoles, nil)
	var found *composer.Team
	for i := range teams {
		if teams[i].ID == teamID.String() {
			found = &teams[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected group %s in catalog", teamID)
	}
	if len(found.Members) != 2 {
		t.Fatalf("expected live 2-member roster, got %+v", found.Members)
	}
}

func TestIsDirectoryTeamSessionMatchesOnlyGroupChats(t *testing.T) {
	teamID := protocol.NewTeamID()
	projectID := protocol.NewProjectID()
	dirSession := protocol.Session{
		Association: &protocol.ConversationAssociation{
			Namespace: "sailry-code",
			Kind:      "squad_desk",
			ID:        teamID.String(),
		},
		Roles: protocol.RoleSnapshot{
			Team: &protocol.TeamReference{ID: teamID, Revision: 1},
		},
	}
	if !isDirectoryTeamSession(dirSession) {
		t.Fatal("expected squad_desk session to be detected as directory team session")
	}
	projSession := dirSession
	projSession.Project = &projectID
	if isDirectoryTeamSession(projSession) {
		t.Fatal("project-scoped session must not match directory team session")
	}
}
