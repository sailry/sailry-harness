package engine

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestReusedChildFollowsParentModel(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"spawn_agent", "guide_agent"} {
		t.Run(tool, func(t *testing.T) {
			parent := &scriptedModel{scripts: []script{
				response(call("create", "spawn_agent", `{"task":"Inspect widget","overlap":false}`), finish()),
				response(text("Inspection complete"), finish()),
			}}
			child := &scriptedModel{scripts: []script{
				response(text("Inspected"), finish()), response(text("Verified"), finish()),
			}}
			f := newFixture(t, parent)
			const next = "model-b"
			if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
				return addAddressedFixtureModel(f, db, next)
			}); err != nil {
				t.Fatal(err)
			}
			session := f.session.ID
			bindings := make(chan model.Binding, 2)
			f.r.model = func(_ context.Context, b model.Binding) (fantasy.LanguageModel, error) {
				if b.Session == session {
					return parent, nil
				}
				bindings <- b
				return child, nil
			}
			f.start()
			f.waitRun(f.submit("Delegate inspection"), protocol.ConversationStatusCompleted)
			if child.count() != 1 {
				t.Fatal("expected one child request before switching models")
			}
			first := <-bindings
			config := f.session.Config
			if first.Config.Model != config.Model {
				t.Fatalf("initial child model = %q, want %q", first.Config.Model, config.Model)
			}
			config.Model = next
			f.session = f.command("set_session_config", &protocol.CommandSetSessionConfigPayload{
				Session: session, ExpectedRevision: f.session.Revision, Config: config,
			}).Data.(protocol.Session)
			field := "task"
			if tool == "guide_agent" {
				field = "message"
			}
			args := fmt.Sprintf(`{"session":%q,%q:"Verify widget","overlap":false}`, first.Session.String(), field)
			parent.mu.Lock()
			parent.scripts = append(parent.scripts, response(call("reuse", tool, args), finish()), response(text("Verification complete"), finish()))
			parent.mu.Unlock()
			f.waitRun(f.submit("Continue with the same child"), protocol.ConversationStatusCompleted)
			if child.count() != 2 {
				t.Fatal("expected a second child request after switching models")
			}
			if second := <-bindings; second.Session != first.Session || second.Config.Model != next {
				t.Fatalf("reused child = %s/%s, want %s/%s", second.Session, second.Config.Model, first.Session, next)
			}
		})
	}
}
