package node

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotLibraryNotesAndSquadInstallation(t *testing.T) {
	t.Parallel()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	cmd := func(kind string, data any) protocol.Output {
		t.Helper()
		return commandFixture(t, n, protocol.Command{Kind: kind, Data: data})
	}
	// Match by key without replacing an owner's existing Bot.
	reviewer := protocol.DefaultRoleProfile()
	reviewer.ID, reviewer.Key, reviewer.Name = protocol.NewRoleID(), "review", "My reviewer"
	reviewer = cmd("put_role", protocol.CommandPutRolePayload{Role: reviewer}).Data.(protocol.RoleProfile)
	team := cmd("install_team_template", protocol.InstallTeamTemplate{Key: "delivery-squad"}).Data.(protocol.TeamProfile)
	again := cmd("install_team_template", protocol.InstallTeamTemplate{Key: "delivery-squad"}).Data.(protocol.TeamProfile)
	if team.ID != again.ID || team.Revision != again.Revision || len(team.Members) != 3 || team.Lead != team.Members[0] || team.Flow == nil || len(team.Flow.Steps) != 3 || team.Flow.Steps[1].Role != reviewer.ID || team.Flow.Steps[1].Kind != protocol.TeamFlowReview {
		t.Fatalf("template installed an unexpected squad %+v, repeated %+v", team, again)
	}
	roles := cmd("list_roles", nil).Data.([]protocol.RoleProfile)
	if len(roles) != 3 || !slices.ContainsFunc(roles, func(r protocol.RoleProfile) bool {
		return r.ID == reviewer.ID && r.Name == "My reviewer" && r.Revision == reviewer.Revision
	}) {
		t.Fatalf("changed an existing Bot: %+v", roles)
	}
	read := func(id protocol.RoleID) protocol.BotMemory {
		t.Helper()
		return cmd("read_bot_memory", protocol.ReadBotMemory{Role: id}).Data.(protocol.BotMemory)
	}
	if note := read(reviewer.ID); note.Revision != 0 || note.CanUndo || note.Text != "" {
		t.Fatal(note)
	}
	first := cmd("save_bot_memory", protocol.SaveBotMemory{Role: reviewer.ID, Text: "Use fixture A."}).Data.(protocol.BotMemory)
	second := cmd("save_bot_memory", protocol.SaveBotMemory{Role: reviewer.ID, Text: "Use fixture B.", ExpectedRevision: first.Revision}).Data.(protocol.BotMemory)
	if other := read(team.Members[0]); other.Text != "" || other.CanUndo {
		t.Fatal("notebooks were shared", other)
	}
	stale := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: "undo_bot_memory", Data: protocol.UndoBotMemory{Role: reviewer.ID, ExpectedRevision: first.Revision}}))
	if stale.Fault == nil || stale.Fault.Code != protocol.ErrorCodeRevisionConflict || read(reviewer.ID) != second {
		t.Fatal("stale undo changed the note", stale.Fault)
	}
	undo := cmd("undo_bot_memory", protocol.UndoBotMemory{Role: reviewer.ID, ExpectedRevision: second.Revision}).Data.(protocol.BotMemory)
	if undo.Text != first.Text || undo.Revision <= second.Revision || !undo.CanUndo {
		t.Fatal(undo)
	}
	empty := cmd("undo_bot_memory", protocol.UndoBotMemory{Role: reviewer.ID, ExpectedRevision: undo.Revision}).Data.(protocol.BotMemory)
	if empty.Text != "" || empty.CanUndo || read(reviewer.ID) != empty {
		t.Fatal(empty)
	}
}

func TestSquadTemplateRollsBackPartialInstallation(t *testing.T) {
	t.Parallel()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	if err := n.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
		_, err := db.ExecContext(t.Context(), `CREATE TRIGGER fail_squad_fixture BEFORE INSERT ON teams
			BEGIN SELECT RAISE(ABORT, 'fixture squad rejected'); END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	install := protocol.Command{Kind: "install_team_template", Data: protocol.InstallTeamTemplate{Key: "research-squad"}}
	result := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), install))
	if result.Fault == nil {
		t.Fatal("fixture accepted a Squad with a failed write")
	}
	if roles := commandFixture(t, n, protocol.Command{Kind: "list_roles"}).Data.([]protocol.RoleProfile); len(roles) != 0 {
		t.Fatalf("failed Squad installation left orphaned Bots: %+v", roles)
	}
}
