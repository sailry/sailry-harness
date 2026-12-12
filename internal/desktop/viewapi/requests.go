package viewapi

import (
	"context"
	"errors"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// PrepareCommand prefers the target-aware service and falls back to a single-node host.
func PrepareCommand(s *Services, node protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
	if s.PrepareOn != nil {
		return s.PrepareOn(node, cmd)
	}
	if s.Prepare != nil {
		req := s.Prepare(cmd)
		if req.ID != (protocol.RequestID{}) {
			return req, nil
		}
	}
	return protocol.Request{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "request preparation unavailable"}
}

func ExecuteCommand(ctx context.Context, s *Services, node protocol.NodeID, cmd protocol.Command) (protocol.Output, error) {
	req, err := PrepareCommand(s, node, cmd)
	if err != nil {
		return protocol.Output{}, err
	}
	return executeRequest(ctx, s, node, req)
}

func executeRequest(ctx context.Context, s *Services, node protocol.NodeID, req protocol.Request) (protocol.Output, error) {
	if s.ExecuteOn != nil {
		return s.ExecuteOn(ctx, node, req)
	}
	if s.Execute != nil {
		return s.Execute(ctx, req)
	}
	return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "execution service unavailable"}
}

func SettleRequest(ctx context.Context, s *Services, node protocol.NodeID, req protocol.Request) (protocol.Output, error) {
	if s.SettleOn != nil {
		return s.SettleOn(ctx, node, req)
	}
	if s.Settle != nil {
		return s.Settle(ctx, req)
	}
	return executeRequest(ctx, s, node, req)
}

// ResolveOrReplay reconciles a pending mutation before retrying it. Retain
// the original target and request ID, including on older hosts using OutcomeOn.
func ResolveOrReplay(ctx context.Context, s *Services, target protocol.NodeID, req protocol.Request) error {
	unknown := &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "request outcome is still unknown"}
	if s.ResolveOn != nil {
		receipt, err := s.ResolveOn(ctx, target, req)
		if err != nil {
			return err
		}
		switch receipt.State {
		case "applied":
			return nil
		case "failed":
			if receipt.Fault != nil {
				return receipt.Fault
			}
			return &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "request failed"}
		case "absent", "replayable":
		default:
			return unknown
		}
	} else if s.OutcomeOn != nil {
		outcome, err := s.OutcomeOn(ctx, target, req)
		if err != nil {
			return err
		}
		switch outcome.Kind {
		case "completed":
			result, ok := protocol.DataAs[protocol.Result[protocol.Output, protocol.Fault]](outcome.Data)
			if !ok || (result.Ok == nil) == (result.Err == nil) {
				return unknown
			}
			if result.Err != nil {
				return result.Err
			}
			return nil
		case "not_admitted":
			// Older Nodes also report not_admitted after pruning a receipt.
			if created, known := req.ID.CreatedAt(); !known || time.Since(created) >= protocol.RequestRetention {
				return unknown
			}
		case "replayable":
		default:
			// An unrecorded request might have run before its receipt expired.
			return unknown
		}
	}
	_, err := SettleRequest(ctx, s, target, req)
	return err
}

func IsUncertainError(err error, code protocol.ErrorCode) bool {
	if errors.Is(err, context.Canceled) {
		return true
	}
	switch code {
	case "", protocol.ErrorCodeUnavailable, protocol.ErrorCodeBusy, protocol.ErrorCodeOutcomeUnknown, protocol.ErrorCodeInternal, protocol.ErrorCodeCancelled:
		return true
	}
	return false
}
