package model

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestACPRuntimeHistory(t *testing.T) {
	t.Parallel()
	const opening = "Review the patch."
	const firstAnswer = "I will inspect it."
	const secondAnswer = "The reviewer is working."
	const followup = "Summarize the result."
	const originalArgs = `{"role":"reviewer","task":"inspect alpha"}`
	const editedArgs = `{"role":"reviewer","task":"inspect beta"}`
	const tool = "spawn_agent"
	firstTurn, selectionTurn := protocol.NewTurnID(), protocol.NewTurnID()
	callID := "sailry-selected-" + selectionTurn.String()
	message := func(turn protocol.TurnID, role canonical.Role, text string) canonical.Record {
		return canonical.NewRecord(turn, "message", canonical.NewMessage(role, canonical.Text(0, text)), time.Time{})
	}
	toolCall := func(args string) canonical.Message {
		return canonical.NewMessage(canonical.Assistant, canonical.Block{Kind: "tool_request", Data: &canonical.ToolRequest{
			ID: callID, Name: tool, Arguments: json.RawMessage(args),
		}})
	}
	result := canonical.NewRecord(selectionTurn, "message", canonical.NewMessage(canonical.User, canonical.Block{
		Kind: "tool_response", Data: &canonical.ToolResponse{
			ID: callID, Name: tool, Status: canonical.ToolSuccess, Format: canonical.MCP,
			Result: canonical.Payload{Value: json.RawMessage(`"Reviewer started"`)},
		},
	}), time.Time{})
	noticeID := protocol.NewRequestID()
	background := canonical.NewRecord(selectionTurn, "background", canonical.Background{Results: []canonical.BackgroundResult{{
		Notice: protocol.ConversationBackgroundNotice{
			ID: "command:" + noticeID.String(), Title: "Review", Outcome: protocol.ConversationBackgroundOutcomeCompleted,
			Kind:    protocol.ConversationBackgroundKind{Kind: "command", Data: protocol.ConversationBackgroundKindCommandPayload{ID: noticeID}},
			Summary: new("Review completed in the background"),
		},
	}}}, time.Time{})
	background.Provenance.Author = "system"
	background.Metadata.Runtime = &canonical.Runtime{AgentVisible: true}
	_, evidence, err := background.ModelContent()
	if err != nil {
		t.Fatal(err)
	}
	evidence = strings.TrimPrefix(evidence, canonical.BackgroundLabel)

	for _, tc := range []struct {
		name           string
		hostInitiated  bool
		historicalArgs string
		secondSessions int
		thirdSessions  int
	}{
		{"host call then background both continue", true, originalArgs, 1, 1},
		{"editing arguments of a seen host call replays", true, editedArgs, 1, 2},
		{"unmarked assistant call with identical name and ID replays", false, originalArgs, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := acpFixtureModel(t, "meta", []acpFixtureReply{
				{Chunks: []string{firstAnswer}}, {Chunks: []string{secondAnswer}}, {Chunks: []string{"Done."}},
			}, nil)
			history := []canonical.Record{message(firstTurn, canonical.User, opening)}
			fixture.streamReply(Request{Records: history}, firstAnswer)

			history = append(history, message(firstTurn, canonical.Assistant, firstAnswer), message(selectionTurn, canonical.User, "Ask the reviewer."))
			callIndex := len(history)
			call := canonical.NewRecord(selectionTurn, "message", toolCall(originalArgs), time.Time{})
			call.Provenance = canonical.Provenance{Author: "assistant", HostInitiated: tc.hostInitiated}
			history = append(history, call, result)
			fixture.streamReply(Request{Records: history}, secondAnswer)
			second := fixture.prompt(1)
			if got := len(fixture.received("session/new")); got != tc.secondSessions {
				t.Fatalf("second request created %d sessions, want %d: %q", got, tc.secondSessions, second)
			}
			beforeResult, _, ok := strings.Cut(second, `<tool_response id="`+callID+`" name="`+tool+`">`+"\nReviewer started\n</tool_response>")
			if !ok {
				t.Fatalf("missing separate tool result: %q", second)
			}
			if tc.hostInitiated {
				if strings.Contains(second, opening) || strings.Contains(beforeResult, "<tool_call>") ||
					!strings.Contains(beforeResult, "[RUNTIME]") || !strings.Contains(beforeResult, tool) ||
					!strings.Contains(beforeResult, callID) || !strings.Contains(beforeResult, originalArgs) {
					t.Fatalf("invalid host call continuation: %q", second)
				}
			} else if !strings.Contains(second, opening) || !strings.Contains(beforeResult, "[ASSISTANT]\n<tool_call>") || strings.Contains(beforeResult, "[RUNTIME]") {
				t.Fatalf("assistant tool call was not replayed as assistant history: %q", second)
			}

			history[callIndex].Data = toolCall(tc.historicalArgs)
			history = append(history, message(selectionTurn, canonical.Assistant, secondAnswer), background, message(protocol.NewTurnID(), canonical.User, followup))
			fixture.streamReply(Request{Records: history}, "Done.")
			third := fixture.prompt(2)
			if got := len(fixture.received("session/new")); got != tc.thirdSessions {
				t.Fatalf("third request created %d sessions, want %d: %q", got, tc.thirdSessions, third)
			}
			if !strings.Contains(third, "[RUNTIME]") || !strings.Contains(third, evidence) || !strings.Contains(third, followup) {
				t.Fatalf("missing background evidence or user input: %q", third)
			}
			if tc.historicalArgs == editedArgs {
				if !strings.Contains(third, opening) || !strings.Contains(third, secondAnswer) ||
					!strings.Contains(third, editedArgs) || strings.Contains(third, originalArgs) {
					t.Fatalf("edited history was not fully replayed: %q", third)
				}
			} else if strings.Contains(third, opening) || strings.Contains(third, secondAnswer) || strings.Contains(third, callID) {
				t.Fatalf("continuation repeated history: %q", third)
			}
		})
	}
}

func TestACPStaleProcessNeverResumesOutdatedSession(t *testing.T) {
	t.Parallel()
	owner := protocol.NewSessionID()
	kept := &acpKeptSession{Session: "agent-sess-1", Seen: []string{"d1", "d2", "d3"}}

	// Process A holds an outdated in-memory copy (seen only d1) and does NOT
	// advertise session/close: it must be marked poisoned so lease() avoids it.
	staleNoClose := &acpAgent{
		close: false,
		slots: map[protocol.SessionID]*acpSlot{
			owner: {owner: owner, session: "agent-sess-1", seen: []string{"d1"}},
		},
	}
	if fresh, poisoned := staleNoClose.holdsStatus(owner, kept); fresh || !poisoned {
		t.Fatalf("stale no-close agent holdsStatus = (%v, %v), want (false, true)", fresh, poisoned)
	}

	// Process B holds the fresh up-to-date copy matching kept.Seen.
	freshAgent := &acpAgent{
		close: false,
		slots: map[protocol.SessionID]*acpSlot{
			owner: {owner: owner, session: "agent-sess-1", seen: []string{"d1", "d2", "d3"}},
		},
	}
	if fresh, poisoned := freshAgent.holdsStatus(owner, kept); !fresh || poisoned {
		t.Fatalf("fresh agent holdsStatus = (%v, %v), want (true, false)", fresh, poisoned)
	}

	// Process C supports session/close: outdated slot is not fresh, not poisoned.
	staleWithClose := &acpAgent{
		close: true,
		slots: map[protocol.SessionID]*acpSlot{
			owner: {owner: owner, session: "agent-sess-1", seen: []string{"d1"}},
		},
	}
	if fresh, poisoned := staleWithClose.holdsStatus(owner, kept); fresh || poisoned {
		t.Fatalf("stale closable agent holdsStatus = (%v, %v), want (false, false)", fresh, poisoned)
	}

	// Once marked stale, holdsStatus stays poisoned even after slot reset.
	staleNoClose.markStale("agent-sess-1")
	staleNoClose.slots[owner].session = ""
	staleNoClose.slots[owner].seen = nil
	if !staleNoClose.isStale("agent-sess-1") {
		t.Fatal("expected agent-sess-1 to remain marked stale")
	}
	if fresh, poisoned := staleNoClose.holdsStatus(owner, kept); fresh || !poisoned {
		t.Fatalf("marked-stale agent holdsStatus = (%v, %v), want (false, true)", fresh, poisoned)
	}

	// Process D holds a different agent session than kept.Session: it is neither
	// fresh nor poisoned, even though slot.session is non-empty.
	differentSession := &acpAgent{
		close: false,
		slots: map[protocol.SessionID]*acpSlot{
			owner: {owner: owner, session: "agent-sess-old", seen: []string{"d1"}},
		},
	}
	if fresh, poisoned := differentSession.holdsStatus(owner, kept); fresh || poisoned {
		t.Fatalf("different-session agent holdsStatus = (%v, %v), want (false, false)", fresh, poisoned)
	}
	// When no kept record exists (kept == nil), a non-empty idle slot is fresh.
	if fresh, poisoned := differentSession.holdsStatus(owner, nil); !fresh || poisoned {
		t.Fatalf("no-kept-record agent holdsStatus = (%v, %v), want (true, false)", fresh, poisoned)
	}
}
