package engine

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/model/acpfixture"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestACPRouteProjectRoleMentionContinuesParent(t *testing.T) {
	t.Parallel()
	for _, mode := range []protocol.WorkMode{protocol.WorkModeCode, protocol.WorkModeFlagship} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()
			checkACPProjectRoleMention(t, mode)
		})
	}
}

func checkACPProjectRoleMention(t *testing.T, mode protocol.WorkMode) {
	t.Helper()
	const original = "The original project specification."
	const finding = "The reviewer confirmed the invariant."
	// The original answer alone exceeds a 112 KiB single-prompt replay.
	specification := strings.Repeat(original+"\n", 112*1024/len(original+"\n")+1)
	f := acpEngineFixtureWithReplayLimit(t, 112*1024, "meta,resume", []acpfixture.Reply{
		{Chunks: []string{specification}, Usage: map[string]any{"inputTokens": 210000, "outputTokens": 20000}},
		{Chunks: []string{finding}},
		{Chunks: []string{acpHandoff}},
	})
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "reviewer", "Reviewer"
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		request := protocol.NewRequest(f.node, protocol.Command{Kind: "register_project", Data: &protocol.CommandRegisterProjectPayload{
			Name: "Review project", Path: path,
		}})
		out, _, err := store.ExecuteCommand(f.ctx, db, f.node, f.node, f.db.Profile, request, store.PreparedPaths{Path: path})
		if err != nil {
			return err
		}
		project := out.Data.(protocol.Project)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}})
		if err != nil {
			return err
		}
		role = out.Data.(protocol.RoleProfile)
		config := f.session.Config
		config.Mode = mode
		request = protocol.NewRequest(f.node, protocol.Command{Kind: "create_session", Data: &protocol.CommandCreateSessionPayload{
			Project: &project.ID, Config: &config,
		}})
		out, _, err = store.ExecuteCommand(f.ctx, db, f.node, f.node, f.db.Profile, request, store.PreparedPaths{})
		if err == nil {
			f.session = out.Data.(protocol.Session)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	selected := protocol.RoleReference{ID: role.ID, Revision: role.Revision}
	f.session = f.command("set_session_roles", &protocol.CommandSetSessionRolesPayload{
		Session: f.session.ID, ExpectedRevision: f.session.Revision, Roles: []protocol.RoleReference{selected},
	}).Data.(protocol.Session)
	f.start()
	f.waitRun(f.submit("Record the project specification."), protocol.ConversationStatusCompleted)
	if got := contextTokens(f.state().Records); got != 230000 {
		t.Fatalf("context tokens after the first answer = %d, want 230000", got)
	}
	review := protocol.ConversationInput{Text: "Review the changes.", References: []protocol.ConversationReference{{
		Label: "@Reviewer", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: selected},
	}}}
	next := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session: f.session.ID, ExpectedRevision: f.session.Revision, Message: review,
	}).Data.(protocol.QueuedTurn)
	f.waitRun(next.ID, protocol.ConversationStatusCompleted)

	state, sent, opened := f.state(), f.prompts(), f.received("session/new")
	if len(sent) != 3 || len(opened) != 2 || compactions(state.Records) != 0 || overflowed(state.Records) != 0 {
		t.Fatalf("prompts = %d, new sessions = %d, compactions = %d, overflows = %d",
			len(sent), len(opened), compactions(state.Records), overflowed(state.Records))
	}
	child, parent := sent[1], sent[2]
	if !child.replay || child.session == sent[0].session || !strings.Contains(child.text, review.Text) {
		t.Fatal("the addressed role must receive the request in its own session")
	}
	if parent.replay || parent.session != sent[0].session || strings.Contains(parent.text, original) {
		t.Fatal("the parent must continue its original session without replaying the specification")
	}
	// guide_agent is in the same catalog as spawn_agent, but the selected
	// role never calls it. Its presence tests the tool update independently.
	initial := fmt.Sprint(opened[0]["params"].(map[string]any)["_meta"]) + sent[0].text
	if offered := strings.Contains(initial, `"name":"guide_agent"`); offered != (mode == protocol.WorkModeFlagship) {
		t.Fatalf("guide_agent initially offered = %t in %s", offered, mode)
	}
	// Ignore the reminder that merely advertises spawn_agent. The new input
	// must carry the executed call itself, its selected role, and the result.
	tools, delta, ok := strings.Cut(parent.text, "</system>")
	if !ok || !strings.Contains(tools, "guide_agent") {
		t.Fatal("the continuing parent did not receive the currently available delegation tools")
	}
	if mode == protocol.WorkModeCode && !strings.Contains(tools, `"name":"guide_agent"`) {
		t.Fatal("the continuing parent did not receive the newly available tool's declaration")
	}
	if !strings.Contains(delta, review.Text) || !strings.Contains(delta, "spawn_agent") ||
		!strings.Contains(delta, "sailry-selected-"+next.ID.String()) || !strings.Contains(delta, role.Key) || !strings.Contains(delta, finding) {
		t.Fatal("the parent did not receive the role mention, the host's delegation, and the reviewer's result")
	}
}
