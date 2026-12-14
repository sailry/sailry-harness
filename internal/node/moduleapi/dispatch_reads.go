package moduleapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// DispatchQuery is bound by each module to its own namespace and invocation.
type DispatchQuery func(context.Context, protocol.DispatchCommand) (protocol.DispatchOutput, error)

func ListDispatchSchedules(ctx context.Context, query DispatchQuery) ([]protocol.DispatchSchedule, error) {
	return readDispatch[[]protocol.DispatchSchedule](ctx, query, protocol.DispatchCommand{Kind: "list_schedules"})
}

func ListDispatchHandlers(ctx context.Context, query DispatchQuery) ([]protocol.DispatchHandler, error) {
	return readDispatch[[]protocol.DispatchHandler](ctx, query, protocol.DispatchCommand{Kind: "list_handlers"})
}

func ListDispatchJobs(ctx context.Context, query DispatchQuery, before *uint64, limit uint16) (protocol.DispatchPage, error) {
	return readDispatch[protocol.DispatchPage](ctx, query, protocol.DispatchCommand{
		Kind: "list_jobs",
		Data: &protocol.DispatchCommandListJobsPayload{Before: before, Limit: limit},
	})
}

func ReadDispatchResult(ctx context.Context, query DispatchQuery, id protocol.JobID) (protocol.RequestOutcome, error) {
	return readDispatch[protocol.RequestOutcome](ctx, query, protocol.DispatchCommand{
		Kind: "read_result",
		Data: &protocol.DispatchCommandReadResultPayload{ID: id},
	})
}

func readDispatch[T any](ctx context.Context, query DispatchQuery, cmd protocol.DispatchCommand) (T, error) {
	var zero T
	out, err := query(ctx, cmd)
	if err != nil {
		return zero, err
	}
	if value, ok := protocol.DataAs[T](out.Data); ok {
		return value, nil
	}
	raw, err := json.Marshal(out.Data)
	if err != nil {
		return zero, err
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return zero, err
	}
	return value, nil
}

// IsDispatchUnavailable reports transient failures for which an entry can
// still be listed without its remote revision.
func IsDispatchUnavailable(err error) bool {
	var f *protocol.Fault
	if !errors.As(err, &f) {
		return false
	}
	switch f.Code {
	case protocol.ErrorCodeUnavailable, protocol.ErrorCodeBusy, protocol.ErrorCodeOutcomeUnknown, protocol.ErrorCodeInternal, protocol.ErrorCodeCancelled:
		return true
	}
	return false
}

// IsDispatchHidden reports records the remote Node can no longer expose.
func IsDispatchHidden(err error) bool {
	var f *protocol.Fault
	if !errors.As(err, &f) {
		return false
	}
	return f.Code == protocol.ErrorCodePermissionDenied || f.Code == protocol.ErrorCodeNotFound
}

// DispatchToolError returns the error payload used by scheduling tools.
func DispatchToolError(err error) toolapi.ToolResult {
	var f *protocol.Fault
	code := string(protocol.ErrorCodeInvalidRequest)
	msg := err.Error()
	if errors.As(err, &f) {
		code = string(f.Code)
		msg = f.Message
	}
	return toolapi.ToolResult{
		ReturnedError: true,
		Value: map[string]any{
			"isError": true,
			"error": map[string]any{
				"code":    code,
				"message": msg,
			},
		},
	}
}
