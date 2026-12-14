package client

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestToolRowOnlyFailsForInternalFaults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure protocol.ToolFailure
		state   any
	}{
		{"cooldown", protocol.ToolFailure{Origin: protocol.ToolFailureOriginRuntime, Code: new(protocol.ErrorCodeUnavailable)}, nil},
		{"invalid request", protocol.ToolFailure{Origin: protocol.ToolFailureOriginRuntime, Code: new(protocol.ErrorCodeInvalidRequest)}, nil},
		{"unclassified", protocol.ToolFailure{Origin: protocol.ToolFailureOriginRuntime}, nil},
		{"tool result", protocol.ToolFailure{Origin: protocol.ToolFailureOriginTool}, nil},
		{"internal fault", protocol.ToolFailure{Origin: protocol.ToolFailureOriginRuntime, Code: new(protocol.ErrorCodeInternal)}, "failed"},
		{"interrupted", protocol.ToolFailure{Origin: protocol.ToolFailureOriginRuntime, Code: new(protocol.ErrorCodeOutcomeUnknown)}, "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message := "search drivers are cooling down; retry at 2026-12-14T08:00:00Z"
			call := ToolCall{State: "returned", Summary: &protocol.ToolDetailSummary{Failure: &tc.failure, Error: &message, HasDetails: true}}
			view := projectToolCall(protocol.DefaultConversationPage(), call)
			row := view["row"].(map[string]any)
			if row["state"] != tc.state || row["failed"] != (tc.state == "failed") || row["warning"] != (tc.state == "interrupted") {
				t.Fatalf("unexpected severity: %v", row)
			}
			if view["error"] != message || view["failure"] != &tc.failure || row["has_details"] != true {
				t.Fatalf("diagnostic dropped: %v", view)
			}
		})
	}
}
