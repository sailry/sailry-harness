package api

import (
	"context"
	"errors"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
	sdkruntime "github.com/sailry/sailry-harness/sdk/runtime"
)

// RuntimeAdapterOptions configures how a transport-independent sdk/runtime.Runtime
// plugs into Node's TurnBackend SPI.
type RuntimeAdapterOptions struct {
	ID           string
	Match        func(context.Context, TurnContext) bool
	Resolve      func(context.Context, TurnContext) (sdkruntime.Runtime, error)
	FormatPrompt func(ExternalTurnRequest) string
}

// StaticRuntime returns a Resolve function that always yields rt.
func StaticRuntime(rt sdkruntime.Runtime) func(context.Context, TurnContext) (sdkruntime.Runtime, error) {
	return func(context.Context, TurnContext) (sdkruntime.Runtime, error) {
		return rt, nil
	}
}

type runtimeTurnAdapter struct {
	opts RuntimeAdapterOptions
}

// AdaptRuntime bridges a minimal sdk/runtime.Runtime onto TurnBackend so simple
// runtimes (such as sdk/runtime/loop or custom Go agents) can execute inside a
// full Node with durable history, queues, and feeds.
//
// Because sdk/runtime.Runtime is unidirectional and carries opaque per-driver
// event payloads, host interactive approvals and live steering remain outside
// this adapter (Steer always returns ErrSteerUnsupported).
func AdaptRuntime(opts RuntimeAdapterOptions) TurnBackend {
	return &runtimeTurnAdapter{opts: opts}
}

func (a *runtimeTurnAdapter) ID() string { return a.opts.ID }

func (a *runtimeTurnAdapter) Match(ctx context.Context, tc TurnContext) bool {
	if a.opts.Resolve == nil {
		return false
	}
	if a.opts.Match == nil {
		return true
	}
	return a.opts.Match(ctx, tc)
}

func (a *runtimeTurnAdapter) Execute(ctx context.Context, req ExternalTurnRequest, sink TurnSink) error {
	if a.opts.Resolve == nil {
		return errors.New("runtime adapter has no resolver")
	}
	rt, err := a.opts.Resolve(ctx, req.Context)
	if err != nil {
		return err
	}
	if rt == nil {
		return errors.New("runtime adapter resolved a nil runtime")
	}
	prompt := req.Prompt
	if a.opts.FormatPrompt != nil {
		prompt = a.opts.FormatPrompt(req)
	}
	started := make(map[string]bool)
	return rt.Run(ctx, sdkruntime.Request{
		SessionID: req.Context.SessionID.String(),
		Text:      prompt,
		Model:     req.Context.Model,
	}, func(ev sdkruntime.Event) error {
		if sink == nil {
			return nil
		}
		switch ev.Kind {
		case sdkruntime.Text:
			return sink.TextDelta(ev.Text)
		case sdkruntime.Tool:
			status := strings.ToLower(strings.TrimSpace(ev.Status))
			switch status {
			case "completed", "failed", "cancelled", "ok", "error":
				if !started[ev.ID] {
					started[ev.ID] = true
					if err := sink.ToolStarted(ExternalToolCall{CallID: ev.ID, Name: ev.Name, Title: ev.Name}); err != nil {
						return err
					}
				}
				isErr := status == "failed" || status == "error"
				return sink.ToolFinished(ExternalToolResult{
					CallID:  ev.ID,
					Status:  status,
					Output:  string(ev.Data),
					IsError: isErr,
				})
			default:
				if !started[ev.ID] {
					started[ev.ID] = true
					return sink.ToolStarted(ExternalToolCall{CallID: ev.ID, Name: ev.Name, Title: ev.Name})
				}
				return sink.ToolUpdated(ExternalToolCall{CallID: ev.ID, Name: ev.Name, Title: ev.Name})
			}
		case sdkruntime.Update:
			name := strings.ToLower(strings.TrimSpace(ev.Name))
			if (name == "reasoning" || name == "thinking") && ev.Text != "" {
				return sink.ReasoningDelta(ev.Text)
			}
		case sdkruntime.Done:
			return nil
		}
		return nil
	})
}

func (a *runtimeTurnAdapter) Steer(context.Context, protocol.SessionID, protocol.TurnID, string) error {
	return ErrSteerUnsupported
}
