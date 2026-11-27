package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestChildBudgetExecution(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		limit     *uint32
		workSteps int
		partial   bool
		toolOnly  bool
	}{
		{"default writable role finishes on step 23", nil, 22, false, false},
		{"early answer completes normally", new(uint32(4)), 1, false, false},
		{"last step hands off", new(uint32(3)), 2, true, false},
		{"only step can report", new(uint32(1)), 0, true, false},
		{"tool-only handoff cannot execute or replay", new(uint32(2)), 1, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const tool = "check_fixture"
			const answer = "Child report: recorded the checks that ran."
			const done = "Parent continued after collecting the child."
			language := &scriptedModel{scripts: []script{
				response(call("spawn", "spawn_agent", `{"task":"Check the fixture","role":"worker","overlap":false}`), finish()),
			}}
			var wantCalls []string
			for i := range tc.workSteps {
				id := fmt.Sprintf("work-%d", i)
				language.scripts = append(language.scripts, response(call(id, tool, fmt.Sprintf(`{"item":%d}`, i)), finish()))
				wantCalls = append(wantCalls, id)
			}
			final := response(text(answer), finish())
			if tc.toolOnly {
				final = response(call("forbidden", tool, `{"item":-1}`), finish())
			}
			language.scripts = append(language.scripts, final,
				response(call("parent-check", tool, `{"item":100}`), finish()), response(text(done), finish()))
			wantCalls = append(wantCalls, "parent-check")
			var calls []string
			f := newFixture(t, language, objectTool(tool, true, false, func(_ context.Context, c canonical.ToolRequest) ToolResult {
				calls = append(calls, c.ID)
				return ToolResult{Value: map[string]any{"checked": c.ID}}
			}))
			config := f.session.Config
			config.Mode = protocol.WorkModeFlagship // spawn_agent is offered without discovery.
			input := protocol.DefaultConversationStart()
			input.Config, input.Execution, input.Message.Text = &config, protocol.ConversationExecutionModel, "Delegate and finish the checks"
			turn := f.command("start_session", &input).Data.(protocol.QueuedTurn)
			turn.Roles.Profiles = []protocol.RoleProfile{{ID: protocol.NewRoleID(), Key: "worker", Name: "Worker", MaxTurns: tc.limit}}
			roster, err := json.Marshal(turn.Roles)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
				_, err := db.ExecContext(f.ctx, "UPDATE turns SET roles=?2 WHERE id=?1", turn.ID.String(), roster)
				return err
			}); err != nil {
				t.Fatal(err)
			}

			f.start()
			f.waitRun(turn.ID, protocol.ConversationStatusCompleted)
			f.r.workers.Wait()
			parent, err := f.r.load(f.ctx, turn.Session)
			if err != nil {
				t.Fatal(err)
			}
			mustHaveText(t, parent.Records, done)
			if !slices.Equal(calls, wantCalls) || language.count() != len(language.scripts) {
				t.Fatalf("executed tools = %v, want %v; model calls = %d, want %d", calls, wantCalls, language.count(), len(language.scripts))
			}
			finalRequest := language.calls[1+tc.workSteps]
			if tc.partial {
				if tc.workSteps > 0 && !strings.Contains(promptText(finalRequest), fmt.Sprintf(`"checked":"work-%d"`, tc.workSteps-1)) {
					t.Fatal("final handoff is missing the last tool receipt")
				}
				if len(finalRequest.Tools) != 0 || !strings.Contains(promptText(finalRequest), fmt.Sprintf("%d/%d used", tc.workSteps, *tc.limit)) {
					t.Fatalf("final slot did not request a tool-free handoff: tools=%v, limit=%d", offeredNames(finalRequest), *tc.limit)
				}
			} else if !slices.Contains(offeredNames(finalRequest), tool) {
				t.Fatal("ordinary work entered handoff mode before its limit")
			}
			children := f.childTurns()
			if len(children) != 1 {
				t.Fatalf("admitted children = %v, want one", children)
			}
			run := f.waitRun(children[0], protocol.ConversationStatusCompleted)
			report := mustHaveCallback(t, parent.Records, run.Session, run.Turn, protocol.ConversationBackgroundOutcomeCompleted)
			if (report.Notice.Summary != nil) != tc.partial || tc.toolOnly && report.Response != nil || !tc.toolOnly && (report.Response == nil || *report.Response != answer) {
				t.Fatalf("child report = %+v, want partial=%t", report, tc.partial)
			}
			state, err := f.r.load(f.ctx, run.Session)
			if err != nil {
				t.Fatal(err)
			}
			if left := pending(state.Records); len(left) != 0 {
				t.Fatalf("child left calls pending for replay: %v", left)
			}
		})
	}
}
