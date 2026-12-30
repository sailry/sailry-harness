package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPrivateModelDataStaysWithTheExecutingTurn(t *testing.T) {
	t.Parallel()
	const input = "private memory question"
	const output = "private memory answer"
	const note = "private fixed memory"
	tool := objectTool("read_note", true, false, func(_ context.Context, call canonical.ToolRequest) ToolResult {
		if !bytes.Contains(call.Arguments, []byte(input)) {
			t.Errorf("lost live tool input: %s", call.Arguments)
		}
		return ToolResult{Value: map[string]any{"body": output}, HistoryValue: map[string]any{"revision": 1}, Format: canonical.JSON}
	})
	tool.PrivateArguments = true
	model := &scriptedModel{scripts: []script{
		response(call("note-read", "read_note", `{"query":"private memory question"}`), finish()),
		response(text("Done"), finish()), response(text("Another actor"), finish()),
	}}
	f := newFixture(t, model, tool)
	f.r.modelContextForTurn = func(_ context.Context, inv *store.AgentInvocation) ([]string, error) {
		if inv.Message.Text == "Read it" {
			return []string{note}, nil
		}
		return nil, nil
	}
	f.start()
	first := f.submit("Read it")
	f.waitRun(first, protocol.ConversationStatusCompleted)
	fork := f.command("fork_conversation", &protocol.CommandForkConversationPayload{Session: f.session.ID, Through: first, ExpectedRevision: f.session.Revision}).Data.(protocol.Session)
	for _, session := range []protocol.SessionID{f.session.ID, fork.ID} {
		if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
			history, err := store.ReadConversation(f.ctx, db, session, nil, 100)
			if err != nil {
				return err
			}
			encoded, err := json.Marshal(history)
			if err != nil {
				return err
			}
			for _, secret := range []string{input, output, note} {
				if bytes.Contains(encoded, []byte(secret)) {
					t.Errorf("history in %s contains %q", session, secret)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.session = fork
	f.waitRun(f.submit("Continue"), protocol.ConversationStatusCompleted)
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.calls) != 3 {
		t.Fatalf("got %d calls", len(model.calls))
	}
	for i, call := range model.calls {
		raw, err := json.Marshal(call.Prompt)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{input, output, note} {
			want := i == 1 || i == 0 && secret == note
			if got := bytes.Contains(raw, []byte(secret)); got != want {
				t.Errorf("model call %d contains %q = %t, want %t", i, secret, got, want)
			}
		}
	}
}

func TestPrivateArgumentsToolWithApproval(t *testing.T) {
	t.Parallel()
	const secret = "sensitive-private-note"
	executed := false
	tool := objectTool("write_note", false, false, func(_ context.Context, call canonical.ToolRequest) ToolResult {
		executed = true
		if !bytes.Contains(call.Arguments, []byte(secret)) {
			t.Errorf("lost real arguments during approved private tool execution: %s", call.Arguments)
		}
		return ToolResult{Value: map[string]any{"status": "created"}, HistoryValue: map[string]any{"status": "created"}, Format: canonical.JSON}
	})
	tool.PrivateArguments = true
	tool.Approval = true
	tool.Binding = &store.ApprovalBinding{Tool: "write_note"}
	tool.ConfigureApproval = func(ctx context.Context, db *sql.Conn, call canonical.ToolRequest, value protocol.ConversationApproval) (protocol.ConversationApproval, error) {
		if !bytes.Contains(call.Arguments, []byte(secret)) {
			t.Errorf("ConfigureApproval did not receive live tool arguments: %s", call.Arguments)
		}
		return store.ConfigureWorkspaceApproval(ctx, db, value.Turn, value, protocol.ToolOperationStorageTransaction, protocol.Command{}, nil)
	}
	model := &scriptedModel{scripts: []script{
		response(call("note-write", "write_note", `{"query":"`+secret+`"}`), finish()),
		response(text("Saved"), finish()),
	}}
	f := newFixture(t, model, tool)
	f.start()
	turn := f.submit("Save it")
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	if !executed {
		t.Fatal("expected approved private-arguments tool to execute")
	}
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		history, err := store.ReadConversation(f.ctx, db, f.session.ID, nil, 100)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(history)
		if err != nil {
			return err
		}
		if bytes.Contains(encoded, []byte(secret)) {
			t.Errorf("canonical history leaked private argument %q", secret)
		}
		var rawCount int
		if err := db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM agent_events WHERE turn=?1 AND instr(CAST(body AS TEXT), 'private_arguments_omitted') > 0`, turn.String()).Scan(&rawCount); err != nil {
			return err
		}
		if rawCount == 0 {
			t.Errorf("expected private_arguments_omitted marker in agent_events")
		}
		var leakCount int
		if err := db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM agent_events WHERE turn=?1 AND instr(CAST(body AS TEXT), ?2) > 0`, turn.String(), secret).Scan(&leakCount); err != nil {
			return err
		}
		if leakCount != 0 {
			t.Errorf("agent_events leaked private argument %q", secret)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
