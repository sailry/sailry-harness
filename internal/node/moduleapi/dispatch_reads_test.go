package moduleapi

import (
	"context"
	"errors"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDispatchReads(t *testing.T) {
	before, id := uint64(42), protocol.JobID{7}
	cursor := uint64(31)
	page := protocol.DispatchPage{NextBefore: &cursor}
	result := protocol.RequestOutcome{Kind: "admitted"}
	for _, tc := range []struct {
		name         string
		page, result any
	}{
		{"value", page, result},
		{"pointer", &page, &result},
		{"decoded", map[string]any{"jobs": []any{}, "next_before": cursor}, map[string]any{"kind": "admitted"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := func(_ context.Context, cmd protocol.DispatchCommand) (protocol.DispatchOutput, error) {
				switch cmd.Kind {
				case "list_jobs":
					p := cmd.Data.(*protocol.DispatchCommandListJobsPayload)
					if p.Before == nil || *p.Before != before || p.Limit != 10 {
						t.Fatalf("pagination: %+v", p)
					}
					return protocol.DispatchOutput{Data: tc.page}, nil
				case "read_result":
					if cmd.Data.(*protocol.DispatchCommandReadResultPayload).ID != id {
						t.Fatal("wrong job ID")
					}
					return protocol.DispatchOutput{Data: tc.result}, nil
				default:
					t.Fatalf("unexpected query: %s", cmd.Kind)
					return protocol.DispatchOutput{}, nil
				}
			}
			got, err := ListDispatchJobs(t.Context(), query, &before, 10)
			if err != nil || got.NextBefore == nil || *got.NextBefore != cursor {
				t.Fatalf("page: %+v %v", got, err)
			}
			status, err := ReadDispatchResult(t.Context(), query, id)
			if err != nil || status.Kind != result.Kind {
				t.Fatalf("outcome: %+v %v", status, err)
			}
		})
	}
	offline := errors.New("offline")
	if _, err := ReadDispatchResult(t.Context(), func(context.Context, protocol.DispatchCommand) (protocol.DispatchOutput, error) {
		return protocol.DispatchOutput{}, offline
	}, id); !errors.Is(err, offline) {
		t.Fatalf("got %v, want query failure", err)
	}
}

func TestDispatchFaultClassification(t *testing.T) {
	for _, test := range []struct {
		code                protocol.ErrorCode
		hidden, unavailable bool
	}{
		{protocol.ErrorCodePermissionDenied, true, false},
		{protocol.ErrorCodeNotFound, true, false},
		{protocol.ErrorCodeUnavailable, false, true},
		{protocol.ErrorCodeBusy, false, true},
		{protocol.ErrorCodeOutcomeUnknown, false, true},
		{protocol.ErrorCodeInternal, false, true},
		{protocol.ErrorCodeCancelled, false, true},
		{protocol.ErrorCodeInvalidRequest, false, false},
	} {
		err := errors.Join(errors.New("dispatch"), &protocol.Fault{Code: test.code, Message: "test"})
		if IsDispatchUnavailable(err) != test.unavailable || IsDispatchHidden(err) != test.hidden {
			t.Errorf("misclassified %v", err)
		}
		result := DispatchToolError(err)
		payload := result.Value.(map[string]any)["error"].(map[string]any)
		if !result.ReturnedError || payload["code"] != string(test.code) || payload["message"] != "test" {
			t.Errorf("unexpected tool failure: %v", result)
		}
	}
}
