package runtime

import (
	"context"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/kernel"
)

// Step contains only host-assigned diagnostic IDs, timings and outcomes.
// Never use a prompt, credential, session ID or model output as a trace ID.
type Step = kernel.TraceStep

type traceKey struct{}
type observer struct {
	mu   sync.Mutex
	turn string
	sink func(Step)
}

// TraceTurn runs one turn and reports synchronous observations in completion
// order. Observers must return promptly. Timings include nested steps, such as
// delivery inside a model call. A nil observer bypasses instrumentation.
func TraceTurn(ctx context.Context, backend Runtime, owner, turn string, req Request, emit Emit, sink func(Step)) (err error) {
	if sink == nil || emit == nil {
		return backend.Run(ctx, req, emit)
	}
	ctx = context.WithValue(ctx, traceKey{}, &observer{turn: turn, sink: sink})
	finish := BeginStep(ctx, "turn", owner)
	defer func() { finish(err) }()
	return backend.Run(ctx, req, func(e Event) error {
		done := BeginStep(ctx, "deliver", owner)
		eerr := emit(e)
		done(eerr)
		return eerr
	})
}

// BeginStep is for runtime adapters. Use static phase names and registered
// module IDs. The observer only learns whether an error occurred.
func BeginStep(ctx context.Context, phase, owner string) func(error) {
	o, _ := ctx.Value(traceKey{}).(*observer)
	if o == nil {
		return ignoreStep
	}
	start := time.Now()
	return func(err error) {
		s := Step{Turn: o.turn, Phase: phase, Owner: owner, Elapsed: time.Since(start), Failed: err != nil}
		o.mu.Lock()
		defer o.mu.Unlock()
		o.sink(s)
	}
}
func ignoreStep(error) {}
