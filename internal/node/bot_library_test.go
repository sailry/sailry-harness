package node

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/admission"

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
	first := cmd("save_bot_memory", protocol.SaveBotMemory{Role: reviewer.ID, Text: "Use fixture A."}).Data.(protocol.BotMemoryRevision)
	second := cmd("save_bot_memory", protocol.SaveBotMemory{Role: reviewer.ID, Text: "Use fixture B.", ExpectedRevision: first.Revision}).Data.(protocol.BotMemoryRevision)
	if other := read(team.Members[0]); other.Text != "" || other.CanUndo {
		t.Fatal("notebooks were shared", other)
	}
	stale := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: "undo_bot_memory", Data: protocol.UndoBotMemory{Role: reviewer.ID, ExpectedRevision: first.Revision}}))
	if stale.Fault == nil || stale.Fault.Code != protocol.ErrorCodeRevisionConflict || read(reviewer.ID).Revision != second.Revision || read(reviewer.ID).Text != "Use fixture B." {
		t.Fatal("stale undo changed the note", stale.Fault)
	}
	undo := cmd("undo_bot_memory", protocol.UndoBotMemory{Role: reviewer.ID, ExpectedRevision: second.Revision}).Data.(protocol.BotMemoryRevision)
	if read(reviewer.ID).Text != "Use fixture A." || undo.Revision <= second.Revision || !undo.CanUndo {
		t.Fatal(undo)
	}
	empty := cmd("undo_bot_memory", protocol.UndoBotMemory{Role: reviewer.ID, ExpectedRevision: undo.Revision}).Data.(protocol.BotMemoryRevision)
	if read(reviewer.ID).Text != "" || empty.CanUndo || read(reviewer.ID).Revision != empty.Revision {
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

func TestBotMemoryReceiptsOmitPrivateTextAndReplayExactly(t *testing.T) {
	t.Parallel()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "owner", "Owner"
	commandFixture(t, n, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}})
	const firstText, secondText = "notebook-private-original", "notebook-private-second"
	save := func(text string, rev uint64) protocol.Request {
		return protocol.NewRequest(n.ID(), protocol.Command{Kind: "save_bot_memory", Data: protocol.SaveBotMemory{Role: role.ID, Text: text, ExpectedRevision: rev}})
	}
	commit := func(req protocol.Request) protocol.BotMemoryRevision {
		t.Helper()
		reply := dispatchFixture(t, n, n.ID(), req)
		receipt, ok := protocol.DataAs[protocol.BotMemoryRevision](reply.Output.Data)
		if reply.Fault != nil || reply.Output.Kind != "bot_memory_revision" || !ok || receipt.Role != role.ID {
			t.Fatalf("unexpected write receipt: %+v", reply)
		}
		return receipt
	}
	first := save(firstText, 0)
	firstReceipt := commit(first)
	second := save(secondText, firstReceipt.Revision)
	secondReceipt := commit(second)
	undo := protocol.NewRequest(n.ID(), protocol.Command{Kind: "undo_bot_memory", Data: protocol.UndoBotMemory{Role: role.ID, ExpectedRevision: secondReceipt.Revision}})
	undoReceipt := commit(undo)
	if commit(first) != firstReceipt || commit(undo) != undoReceipt {
		t.Fatal("retained request did not replay its original receipt")
	}
	note := commandFixture(t, n, protocol.Command{Kind: "read_bot_memory", Data: protocol.ReadBotMemory{Role: role.ID}}).Data.(protocol.BotMemory)
	if note.Revision != undoReceipt.Revision || note.Text != firstText || !note.CanUndo {
		t.Fatalf("replayed edit or undo changed the notebook: %+v", note)
	}
	caller := n.ID()
	for _, request := range []protocol.Request{first, second, undo} {
		raw, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		if err := n.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
			var body, result, scope []byte
			if err := db.QueryRowContext(t.Context(), "SELECT body,result,scope FROM requests WHERE caller=?1 AND id=?2", caller[:], request.ID.String()).Scan(&body, &result, &scope); err != nil {
				return err
			}
			if request.Command.Kind == "save_bot_memory" && !bytes.Equal(body, admission.CredentialBody(raw)) {
				t.Fatal("notebook edit was not admitted by digest")
			}
			for _, row := range [][]byte{body, result, scope} {
				if bytes.Contains(row, []byte(firstText)) || bytes.Contains(row, []byte(secondText)) {
					t.Fatal("the admission ledger retained notebook content")
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
