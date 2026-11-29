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
