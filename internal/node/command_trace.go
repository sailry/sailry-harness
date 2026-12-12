package node

import (
	"errors"
	"log/slog"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// commandTrace belongs to one dispatch. A worker writes before sending its
// response. Dispatch reads after receiving it. Never retain the original error
// in a response, protocol fault, or receipt.
type commandTrace struct {
	stage    string
	cause    string
	stack    slog.Attr
	replayed bool
}

func (trace *commandTrace) capture(stage string, err error) {
	if trace == nil || err == nil {
		return
	}
	// These rollbacks hand control back to the worker for another attempt.
	// They must never supply the stage or stack for the terminal result.
	if _, need := errors.AsType[*store.TaskWorktreeRequired](err); need || errors.Is(err, store.ErrSessionRemovalActive) {
		return
	}
	if step := store.CommandFailureStage(err); step != "" {
		stage = step
	}
	cause := store.CommandFailureCause(err)
	if f, ok := errors.AsType[*protocol.Fault](err); ok && f.Code != protocol.ErrorCodeInternal && cause == "" {
		// Leave routine protocol refusals to their dedicated classifiers.
		return
	}
	trace.stage, trace.cause = stage, cause
	trace.stack = logging.StackAttr(logging.WrapStack(err))
}

func (trace *commandTrace) apply(span *logging.Span) {
	if trace.stage != "" {
		span.Set(slog.String("stage", trace.stage))
		span.Set(trace.stack)
	}
	if trace.cause != "" {
		span.Set(slog.String("cause_code", trace.cause))
	}
}

// OutcomeUnknown can indicate an interruption or work still running, so
// there may be no earlier report for it.
func (trace *commandTrace) replay(fault *protocol.Fault) {
	if trace != nil && fault != nil && fault.Code != protocol.ErrorCodeOutcomeUnknown {
		trace.replayed = true
	}
}
