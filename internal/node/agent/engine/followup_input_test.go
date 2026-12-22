package engine

import (
	"context"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A second message must reach the actual request, even if the first turn
// only just ended. Use equal-length prompts to expose accidental prefix
// reuse. A guide joins its recipient, a normal submission owns its answer.
func TestFollowupRequestAndReplyOwnership(t *testing.T) {
	const first = "Inspect the old service [first]"
	const next = "Show the new mockup [follow-up]"
	const answer = "Result for the new mockup"
	for _, mode := range []string{"completed", "queued", "guided", "stopped"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			started, release := make(chan struct{}), make(chan struct{})
			m := &scriptedModel{scripts: []script{
				func(ctx context.Context, _ fantasy.Call, yield func(fantasy.StreamPart) bool) {
					yield(text("Result for the old service"))
					close(started)
					select {
					case <-ctx.Done():
					case <-release:
						yield(finish())
					}
				},
				response(text(answer), finish()),
			}}
			f := newFixture(t, m)
			f.start()
			previous := f.submit(first)
			select {
			case <-started:
			case <-f.ctx.Done():
				t.Fatal("first request did not start")
			}
			var second protocol.TurnID
			switch mode {
			case "completed":
				close(release)
				f.waitRun(previous, protocol.ConversationStatusCompleted)
				second = f.submit(next)
			case "queued":
				second = f.submit(next)
				close(release)
			case "guided":
				second = f.command("guide_turn", &protocol.CommandGuideTurnPayload{Recipient: previous, ExpectedRevision: f.session.Revision, Message: protocol.ConversationInput{Text: next}}).Data.(protocol.QueuedTurn).ID
			case "stopped":
				f.command("stop_turn", &protocol.CommandStopTurnPayload{Turn: previous})
				f.waitRun(previous, protocol.ConversationStatusCancelled)
				second = f.submit(next)
			}
			run := f.waitRun(second, protocol.ConversationStatusCompleted)
			owner := second
			if mode == "guided" {
				if run.Joined == nil || *run.Joined != previous {
					t.Fatal("guide lost its target")
				}
				owner = previous
				f.waitRun(owner, protocol.ConversationStatusCompleted)
			}
			m.mu.Lock()
			calls := m.calls
			m.mu.Unlock()
			if len(calls) != 2 {
				t.Fatalf("got %d requests", len(calls))
			}
			for i, call := range calls {
				var text strings.Builder
				for _, msg := range call.Prompt {
					if msg.Role == fantasy.MessageRoleUser {
						for _, part := range msg.Content {
							if p, ok := part.(fantasy.TextPart); ok {
								text.WriteString(p.Text)
							}
						}
					}
				}
				user := text.String()
				if strings.Count(user, next) != i || i == 0 && !strings.Contains(user, first) || i == 1 && strings.LastIndex(user, next) < strings.LastIndex(user, first) {
					t.Fatalf("wrong user message order in request %d: %q", i+1, user)
				}
			}
			count := 0
			for _, record := range f.state().Records {
				if msg := record.Message(); msg != nil && msg.Role == canonical.Assistant {
					for _, block := range msg.Content {
						if p, ok := block.Data.(*canonical.TextContent); ok && p.Text == answer {
							count++
							if record.Turn != owner {
								t.Fatal("reply stored against the wrong turn")
							}
						}
					}
				}
			}
			if count != 1 {
				t.Fatalf("recorded %d follow-up answers", count)
			}
		})
	}
}

func TestFollowupTakesPriorityOverRecordedPlan(t *testing.T) {
	const plan = `{"title":"Service review","steps":[{"description":"Inspect the old service","state":"pending"}]}`
	const next = "Where is the preview? I can't see it."
	m := &scriptedModel{scripts: []script{
		response(call("open", operations.UpdatePlanTool, plan), finish()),
		response(text("Review pending"), finish()),
		response(text("Here is the preview"), finish()),
	}}
	f := newFixture(t, m)
	f.start()
	f.waitRun(f.submit("Review the service"), protocol.ConversationStatusCompleted)
	f.waitRun(f.submit(next), protocol.ConversationStatusCompleted)
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) != 3 {
		t.Fatalf("got %d requests", len(m.calls))
	}
	_, tail, input := strings.Cut(promptText(m.calls[2]), next)
	_, section, present := strings.Cut(tail, `<context-section name="plan">`)
	section, _, closed := strings.Cut(section, "</context-section>")
	_, guidance, step := strings.Cut(section, "Inspect the old service")
	if !input || !present || !closed || !step {
		t.Fatal("expected the follow-up and retained plan in the next model request")
	}
	if !strings.Contains(guidance, "latest user request") {
		t.Fatal("recorded progress follows the question without deferring to it")
	}
}
