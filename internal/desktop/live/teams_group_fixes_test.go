package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	teamsdesktop "github.com/sailry/sailry-harness/modules/teams/desktop"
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

func TestApplyTeamOutputRemovesTeamImmediately(t *testing.T) {
	local, _, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.App.Navigate(shell.SettingsPage)
	r.App.Settings.Open(settings.Teams)
	settle()

	keepID := protocol.NewTeamID()
	dropID := protocol.NewTeamID()
	r.App.Settings.Model.Teams = []viewmodel.Team{
		{ID: keepID.String(), Key: "keep", Name: "Keep"},
		{ID: dropID.String(), Key: "drop", Name: "Drop"},
	}

	// Apply remove_team output before any event stream update arrives.
	r.applyTeamOutput(protocol.Output{
		Kind: "teams",
		Data: []protocol.TeamProfile{{ID: keepID, Key: "keep", Name: "Keep", Revision: 2}},
	})
	if len(r.App.Settings.Model.Teams) != 1 || r.App.Settings.Model.Teams[0].ID != keepID.String() {
		t.Fatalf("expected removed team to disappear immediately, got %+v", r.App.Settings.Model.Teams)
	}
}
