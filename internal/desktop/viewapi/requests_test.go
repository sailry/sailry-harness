package viewapi

import (
	"context"
	"errors"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestResolveOrReplay(t *testing.T) {
	target := protocol.NodeID{11}
	failed := &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "conflict"}
	const unknown = protocol.ErrorCodeOutcomeUnknown
	for _, tc := range []struct {
		name, state, kind string
		data              any
		replay            bool
		code              protocol.ErrorCode
	}{
		{"applied", "applied", "", nil, false, ""},
		{"failed", "failed", "", nil, false, failed.Code},
		{"absent", "absent", "", nil, true, ""},
		{"pending", "pending", "", nil, false, unknown},
		{"uncertain", "unknown", "", nil, false, unknown},
		{"replayable", "replayable", "", nil, true, ""},
		{"stored result", "", "completed", &protocol.Result[protocol.Output, protocol.Fault]{Ok: &protocol.Output{}}, false, ""},
		{"stored fault", "", "completed", protocol.Result[protocol.Output, protocol.Fault]{Err: failed}, false, failed.Code},
		{"malformed result", "", "completed", nil, false, unknown},
		{"not admitted", "", "not_admitted", nil, true, ""},
		{"old request", "", "not_admitted", nil, false, unknown},
		{"still running", "", "admitted", nil, false, unknown},
		{"missing record", "", "unrecorded", nil, false, unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := protocol.NewRequest(target, protocol.Command{Kind: "save_reminder"})
			if tc.name == "old request" {
				req.ID = protocol.RequestID{1}
			}
			attempts := 0
			var s Services
			s.SettleOn = func(_ context.Context, node protocol.NodeID, retry protocol.Request) (protocol.Output, error) {
				if node != target || retry != req {
					t.Fatalf("changed request: %v %+v", node, retry)
				}
				attempts++
				return protocol.Output{}, nil
			}
			if tc.state != "" {
				s.ResolveOn = func(context.Context, protocol.NodeID, protocol.Request) (Receipt, error) {
					return Receipt{State: tc.state, Fault: failed}, nil
				}
			} else {
				s.OutcomeOn = func(context.Context, protocol.NodeID, protocol.Request) (protocol.RequestOutcome, error) {
					return protocol.RequestOutcome{Kind: tc.kind, Data: tc.data}, nil
				}
			}
			err := ResolveOrReplay(t.Context(), &s, target, req)
			if tc.code == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if fault, ok := errors.AsType[*protocol.Fault](err); !ok || fault.Code != tc.code {
				t.Fatalf("got %v, want %v", err, tc.code)
			}
			if (attempts == 1) != tc.replay || attempts > 1 {
				t.Fatalf("settled %d times, replay=%v", attempts, tc.replay)
			}
		})
	}
}
