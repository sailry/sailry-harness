package node

import (
	"database/sql"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/admission"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotLibrarySquadInstallation(t *testing.T) {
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

func TestRetiredBotNotebookCommandsReplayOnlyExistingWrites(t *testing.T) {
	t.Parallel()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	role := protocol.NewRoleID()
	note := protocol.BotMemory{Role: role, Revision: 7, CanUndo: true, Text: "private legacy text"}
	for _, command := range []protocol.Command{
		{Kind: "read_bot_memory", Data: protocol.ReadBotMemory{Role: role}},
		{Kind: "save_bot_memory", Data: protocol.SaveBotMemory{Role: role, Text: note.Text, ExpectedRevision: 6}},
		{Kind: "undo_bot_memory", Data: protocol.UndoBotMemory{Role: role, ExpectedRevision: 6}},
	} {
		req := protocol.NewRequest(n.ID(), command)
		if reply := dispatchFixture(t, n, n.ID(), req); reply.Fault == nil || reply.Fault.Code != protocol.ErrorCodeNotConfigured {
			t.Fatalf("new %s: %+v", command.Kind, reply)
		}
		if !command.Durable() {
			continue
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		historical, err := json.Marshal(protocol.Result[protocol.Output, protocol.Fault]{Ok: &protocol.Output{Kind: "bot_memory", Data: note}})
		if err != nil {
			t.Fatal(err)
		}
		caller := n.ID()
		if err := n.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
			if _, err := db.ExecContext(t.Context(), "INSERT INTO requests(caller,id,body,status,result) VALUES(?1,?2,?3,'completed',?4)", caller[:], req.ID.String(), raw, string(historical)); err != nil {
				return err
			}
			if _, err := db.ExecContext(t.Context(), "DELETE FROM agent_state WHERE owner='node' AND key='sailry.bot_memory_receipts_v1'"); err != nil {
				return err
			}
			return admission.Recover(t.Context(), db)
		}); err != nil {
			t.Fatal(err)
		}
		reply := dispatchFixture(t, n, n.ID(), req)
		revision, ok := protocol.DataAs[protocol.BotMemoryRevision](reply.Output.Data)
		if reply.Fault != nil || !ok || revision != note.Receipt() {
			t.Fatalf("old %s: %+v", command.Kind, reply)
		}
	}
}
