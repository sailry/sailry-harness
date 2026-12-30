package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/sdk/kernel"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
	sdkruntime "github.com/sailry/sailry-harness/sdk/runtime"
	"github.com/sailry/sailry-harness/sdk/runtime/loop"
)

type spyTurnSink struct {
	text      strings.Builder
	reasoning strings.Builder
	started   []string
	finished  []ExternalToolResult
}

func (s *spyTurnSink) TextDelta(t string) error      { s.text.WriteString(t); return nil }
func (s *spyTurnSink) ReasoningDelta(t string) error { s.reasoning.WriteString(t); return nil }
func (s *spyTurnSink) ToolStarted(c ExternalToolCall) error {
	s.started = append(s.started, c.Name)
	return nil
}
func (s *spyTurnSink) ToolUpdated(ExternalToolCall) error { return nil }
func (s *spyTurnSink) ToolFinished(r ExternalToolResult) error {
	s.finished = append(s.finished, r)
	return nil
}
func (s *spyTurnSink) RequestPermission(context.Context, ExternalPermissionRequest) (ExternalPermissionDecision, error) {
	return ExternalPermissionDecision{Cancelled: true}, nil
}
func (s *spyTurnSink) Usage(ExternalUsage) {}

func TestAdaptRuntimeBridgesLoopRuntime(t *testing.T) {
	step := 0
	var gotPrompt string
	mod := kernel.Module{ID: "loop-fixture", Register: func(s *kernel.Scope) error {
		if err := kernel.Provide(s, "echo_tool", loop.Tool{
			Definition: loop.Definition{Name: "echo_tool", Schema: `{"type":"object"}`},
			Execute: func(_ context.Context, _ string, call loop.Call) (string, error) {
				return "tool-out:" + call.Arguments, nil
			},
		}); err != nil {
			return err
		}
		return kernel.Provide[loop.Model](s, "scripted", func(_ context.Context, in loop.Input, write func(string) error) (*loop.Call, error) {
			step++
			if step == 1 {
				gotPrompt = in.Messages[0].Text
				return &loop.Call{ID: "c1", Name: "echo_tool", Arguments: `{"k":"v"}`}, write("checking ")
			}
			return nil, write("done")
		})
	}}
	k, err := kernel.Start(t.Context(), loop.Module("turn", loop.Options{
		DefaultModel: "scripted",
		Authorize:    func(context.Context, sdkruntime.Request, loop.Call) error { return nil },
	}), mod)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = k.Close() })
	rt, ok := sdkruntime.Lookup(k, "turn")
	if !ok {
		t.Fatal("missing loop runtime")
	}

	backend := AdaptRuntime(RuntimeAdapterOptions{
		ID:      "loop-adapter",
		Resolve: StaticRuntime(rt),
		FormatPrompt: func(req ExternalTurnRequest) string {
			return "wrapped:" + req.Prompt
		},
	})
	if !errors.Is(backend.Steer(t.Context(), protocol.SessionID{}, protocol.TurnID{}, "hi"), ErrSteerUnsupported) {
		t.Fatal("expected ErrSteerUnsupported from AdaptRuntime.Steer")
	}
	sink := &spyTurnSink{}
	err = backend.Execute(t.Context(), ExternalTurnRequest{
		Context: TurnContext{SessionID: protocol.SessionID{1}},
		Prompt:  "hello",
	}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if gotPrompt != "wrapped:hello" {
		t.Fatalf("prompt = %q, want wrapped:hello", gotPrompt)
	}
	if !strings.Contains(sink.text.String(), "checking ") || !strings.Contains(sink.text.String(), "done") {
		t.Fatalf("unexpected text output: %q", sink.text.String())
	}
	if len(sink.started) != 1 || sink.started[0] != "echo_tool" || len(sink.finished) != 1 || sink.finished[0].IsError {
		t.Fatalf("unexpected tool events: started=%v finished=%+v", sink.started, sink.finished)
	}
}
