package live

import (
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectCallRespectsDeclaredDisclosure(t *testing.T) {
	for _, expandable := range []bool{false, true} {
		summary := protocol.DefaultToolDetailSummary()
		summary.HasDetails = expandable
		summary.Resolved = &protocol.ToolDetailResolved{
			Label: &protocol.ToolResultLocalText{Label: "Read file"},
			Input: protocol.ToolDetailInput{Summary: &protocol.ToolDetailText{Text: "input.go", Code: true}},
			// Older projections may include a preview even when HasDetails is false.
			Output: &protocol.ToolDetailOutput{Preview: "package fixture", Paths: []string{"input.go"}},
		}
		call := projectCall("read_file", &summary, "en")
		if call.Label != "Read file" || call.Detail != "input.go" || !call.Code {
			t.Fatalf("input identity changed: %+v", call)
		}
		if !expandable {
			if call.Output != nil {
				t.Fatalf("summary-only tool acquired result disclosure: %+v", call.Output)
			}
		} else if call.Output == nil || call.Output.Text != "package fixture" || len(call.Output.Paths) != 1 || call.Output.Paths[0] != "input.go" {
			t.Fatalf("declared details lost output: %+v", call.Output)
		}
	}
}

func TestHiddenToolFailuresRetainDetails(t *testing.T) {
	for _, origin := range []protocol.ToolFailureOrigin{"", protocol.ToolFailureOriginRuntime, protocol.ToolFailureOriginTool} {
		t.Run(string(origin), func(t *testing.T) {
			turn, id := protocol.NewTurnID(), "maintenance"
			summary := protocol.DefaultToolDetailSummary()
			if origin != "" {
				message := "original maintenance failure"
				summary.Error = &message
				summary.Failure = &protocol.ToolFailure{Origin: origin}
				summary.Diagnostics, summary.HasDetails = true, true
			}
			page := protocol.DefaultConversationPage()
			page.Session = protocol.NewSessionID()
			page.Runs = []protocol.ConversationRun{{Turn: turn, Kind: "task", Status: "completed"}}
			page.Entries = []protocol.ConversationEntry{
				{ID: "request", Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{
					{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{ID: &id, Name: "maintenance", Presentation: protocol.ToolPresentationHidden, Grouping: protocol.ToolGroupingStandalone}},
					{Kind: "text", Data: "Retained answer"},
				}},
				{ID: "result", Turn: turn, Author: "tool", Parts: []protocol.ConversationPart{
					{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{ID: &id, Name: "maintenance", Summary: &summary}},
				}},
			}
			state := client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Page: page}}
			turns, _, _, _ := Conversation(state)
			if len(turns) != 1 || len(turns[0].Reply.Blocks) == 0 || turns[0].Reply.Blocks[0].Text != "Retained answer" {
				t.Fatalf("answer changed: %#v", turns)
			}
			if origin == "" {
				if len(turns[0].Reply.Blocks) != 1 {
					t.Fatalf("successful hidden tool became visible: %#v", turns[0].Reply.Blocks)
				}
				return
			}
			if len(turns[0].Reply.Blocks) != 2 || len(turns[0].Reply.Blocks[1].Calls) != 1 {
				t.Fatalf("hidden failure lost its row: %#v", turns[0].Reply.Blocks)
			}
			cv := &viewmodel.Conversation{Turns: turns}
			// A captured message is enough to display the original failure
			// without requesting the raw result.
			root := &Runtime{controller: new(client.Client)}
			root.enrichDetails(cv, toolDetailSources(page), state.Connected)
			call := &cv.Turns[0].Reply.Blocks[1].Calls[0]
			if call.ID != "request/0" || !call.Standalone || call.Load != nil || call.Output == nil || call.Output.Failure != *summary.Error {
				t.Fatalf("failure lost its identity or original message: %+v", call)
			}
			raw := json.RawMessage(`{"error":"original maintenance failure"}`)
			ProjectToolDetail(call, &summary, protocol.ToolDetail{Result: &raw})
			if call.Output == nil || call.Output.Text != "" || call.Output.Failure != *summary.Error || call.Failed || call.Warning || !call.Output.ToolFailure {
				t.Fatalf("original failure output or status lost: %+v", call)
			}
		})
	}
}

func TestToolFailureMessageOrOriginalResult(t *testing.T) {
	const message = "plugin host service failed"
	envelope := json.RawMessage(`{"code":-32000,"data":{"code":"unavailable","details":{"id":"fixture"},"message":"plugin host service failed"},"message":"plugin host service failed"}`)
	unstructured := json.RawMessage(`{"code":-32000,"data":{"code":"unavailable"}}`)
	failure := &protocol.ToolFailure{Origin: protocol.ToolFailureOriginRuntime}
	for _, sample := range []struct {
		name    string
		raw     json.RawMessage
		failure *protocol.ToolFailure
		want    string
	}{
		{"historical RPC failure", envelope, failure, message},
		{"failure without message", unstructured, failure, ""},
		{"success with a message field", envelope, nil, ""},
	} {
		t.Run(sample.name, func(t *testing.T) {
			call := projectCall("review_scope", &protocol.ToolDetailSummary{Failure: sample.failure, HasDetails: true}, "en")
			ProjectToolDetail(&call, &protocol.ToolDetailSummary{Failure: sample.failure, HasDetails: true}, protocol.ToolDetail{Result: &sample.raw}, "en")
			if call.Output == nil || call.Output.Failure != sample.want {
				t.Fatalf("wrong error display: %+v", call.Output)
			}
			if sample.want == "" {
				want, err := json.MarshalIndent(sample.raw, "", "  ")
				if err != nil || call.Output.Text != string(want) {
					t.Fatalf("original output changed: %q", call.Output.Text)
				}
			} else if call.Output.Text != "" {
				t.Fatalf("original envelope was repeated: %q", call.Output.Text)
			}
		})
	}
}

func TestNeutralToolOutcomesDoNotBecomeFailures(t *testing.T) {
	for _, sample := range []struct {
		code     protocol.ErrorCode
		expected *protocol.ToolResultExpected
	}{
		{code: protocol.ErrorCodeCancelled},
		{code: protocol.ErrorCodeNotFound, expected: new(protocol.ToolResultExpectedFileNotFound)},
	} {
		t.Run(string(sample.code), func(t *testing.T) {
			message := "original tool outcome"
			summary := &protocol.ToolDetailSummary{Failure: &protocol.ToolFailure{Code: &sample.code, Origin: protocol.ToolFailureOriginRuntime},
				Error: &message, Expected: sample.expected, HasDetails: true}
			call := projectCall("read_file", summary, "en")
			if call.Failed || call.Warning || call.State != conversation.StateNone || call.Error != "" || call.Output != nil {
				t.Fatalf("tool summary treated the outcome as a failure: %+v", call)
			}
			raw := json.RawMessage(`{"message":"original tool outcome"}`)
			ProjectToolDetail(&call, summary, protocol.ToolDetail{Result: &raw}, "en")
			if call.Failed || call.Warning || call.State != conversation.StateNone || call.Error != "" || call.Output == nil || call.Output.Failure != "" || call.Output.Text == "" {
				t.Fatalf("tool detail treated the outcome as a failure: %+v", call)
			}
		})
	}
}

func TestExternalRuntimeToolFaultsKeepNeutralRowState(t *testing.T) {
	for _, code := range []protocol.ErrorCode{
		protocol.ErrorCodeUnavailable,
		protocol.ErrorCodePermissionDenied,
		protocol.ErrorCodeInvalidRequest,
	} {
		t.Run(string(code), func(t *testing.T) {
			message := "retry after cooldown"
			failure := &protocol.ToolFailure{Origin: protocol.ToolFailureOriginRuntime, Code: &code}
			summary := &protocol.ToolDetailSummary{Failure: failure, Error: &message, HasDetails: true}
			call := projectCall("web_search", summary, "en")
			if call.Failed || call.State != conversation.StateNone || call.Error != message {
				t.Fatalf("external fault rendered as tool failure: %+v", call)
			}
			raw := json.RawMessage(`{"message":"retry after cooldown"}`)
			loaded := protocol.ToolDetail{Result: &raw}
			ProjectToolDetail(&call, summary, loaded, "en")
			if call.Failed || call.State != conversation.StateNone || call.Error != message || call.Output == nil || call.Output.Failure != message || !call.Output.ToolFailure {
				t.Fatalf("detail lost neutral external fault reason: %+v", call)
			}
		})
	}
}

func TestUnknownToolOutcomeMarksRowInterrupted(t *testing.T) {
	code := protocol.ErrorCodeOutcomeUnknown
	message := "Tool call was interrupted before completing"
	summary := &protocol.ToolDetailSummary{Failure: &protocol.ToolFailure{Code: &code, Origin: protocol.ToolFailureOriginRuntime},
		Error: &message, HasDetails: true}
	call := projectCall("run_command", summary, "en")
	if call.Failed || !call.Warning || call.State != conversation.StateInterrupted || call.Error != "" || call.Output != nil {
		t.Fatalf("interrupted call read as a success or a failure: %+v", call)
	}
	raw := json.RawMessage(`{"message":"partial tool output"}`)
	ProjectToolDetail(&call, summary, protocol.ToolDetail{Result: &raw}, "en")
	if call.Failed || !call.Warning || call.State != conversation.StateInterrupted || call.Error != "" {
		t.Fatalf("tool detail lost the interrupted state: %+v", call)
	}
	// The body is the tool's own result, not a written failure line.
	if call.Output == nil || call.Output.Failure != "" || call.Output.Text == "" {
		t.Fatalf("interrupted detail replaced the tool result: %+v", call.Output)
	}
}

func TestMCPHistorySkipsOnlyDuplicateServerPreviews(t *testing.T) {
	for _, tc := range []struct {
		name, preview        string
		diagnostics, details bool
	}{
		{"manage_mcp", "mcp-fixture", false, false},
		{"manage_mcp", "mcp-fixture", true, true},
		{"manage_mcp", "server failed", false, true},
		{"other_tool", "mcp-fixture", false, true},
	} {
		summary := &protocol.ToolDetailSummary{HasDetails: true, Diagnostics: tc.diagnostics, Resolved: &protocol.ToolDetailResolved{
			Input:  protocol.ToolDetailInput{Summary: &protocol.ToolDetailText{Text: "mcp-fixture"}},
			Output: &protocol.ToolDetailOutput{Preview: tc.preview},
		}}
		parts := []protocol.ConversationPart{{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{Name: tc.name, Summary: summary}}}
		var reply conversation.Reply
		projectParts(&reply, &transcriptText{}, parts, "entry", "", "", protocol.TurnID{}, "", toolAssociations{}, nil, nil, "en", 0, nil)
		cv := &viewmodel.Conversation{Turns: []conversation.Turn{{Reply: reply}}}
		sources := toolDetailSources(protocol.ConversationPage{Entries: []protocol.ConversationEntry{{ID: "entry", Parts: parts}}})
		new(Runtime).enrichDetails(cv, sources, true)
		call := cv.Turns[0].Reply.Blocks[0].Calls[0]
		if call.Standalone || call.Detail != "mcp-fixture" || (call.Output != nil) != tc.details || (call.Load != nil) != tc.details {
			t.Fatalf("unexpected tool disclosure for %+v: %+v", tc, call)
		}
	}
}
