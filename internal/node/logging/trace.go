package logging

import (
	"errors"
	"log/slog"
	"runtime"
	"slices"
)

// stackPCsAttrKey carries origin program counters through slog into the
// in-process telemetry callback. It is intentionally absent from known fields,
// so it is never written to local log files, Fields, Tail or Remote payloads.
const stackPCsAttrKey = "_stack_pcs"

type stackError struct {
	err error
	pcs []uintptr
}

func (e *stackError) Error() string         { return e.err.Error() }
func (e *stackError) Unwrap() error         { return e.err }
func (e *stackError) StackPCs() []uintptr   { return slices.Clone(e.pcs) }
func (e *stackError) StackTrace() []uintptr { return slices.Clone(e.pcs) }

// WrapStack attaches the caller's stacktrace to err if it does not already
// carry one. Nil errors are returned unchanged.
func WrapStack(err error) error {
	if err == nil || len(StackPCs(err)) > 0 {
		return err
	}
	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	if n == 0 {
		return err
	}
	return &stackError{err: err, pcs: slices.Clone(pcs[:n])}
}

// StackPCs extracts captured program counters from err when present.
func StackPCs(err error) []uintptr {
	if err == nil {
		return nil
	}
	var withPCs interface{ StackPCs() []uintptr }
	if errors.As(err, &withPCs) && withPCs != nil {
		if pcs := withPCs.StackPCs(); len(pcs) > 0 {
			return slices.Clone(pcs)
		}
	}
	var withTrace interface{ StackTrace() []uintptr }
	if errors.As(err, &withTrace) && withTrace != nil {
		if pcs := withTrace.StackTrace(); len(pcs) > 0 {
			return slices.Clone(pcs)
		}
	}
	return nil
}

// StackAttr returns an internal slog attribute carrying err's origin stack
// counters, or an empty attribute when err carries none.
func StackAttr(err error) slog.Attr {
	if pcs := StackPCs(err); len(pcs) > 0 {
		return slog.Any(stackPCsAttrKey, pcs)
	}
	return slog.Attr{}
}

func extractStackPCs(record slog.Record) []uintptr {
	var pcs []uintptr
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != stackPCsAttrKey {
			return true
		}
		if raw, ok := attr.Value.Any().([]uintptr); ok && len(raw) > 0 {
			pcs = slices.Clone(raw)
		}
		return false
	})
	return pcs
}
