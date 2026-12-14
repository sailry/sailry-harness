package loop

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/sdk/kernel"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

func start(t *testing.T, options Options, model Model, execute func(context.Context, string, Call) (string, error)) *Loop {
	t.Helper()
	m := kernel.Module{ID: "fixture", Register: func(s *kernel.Scope) error {
		for _, id := range []string{"z", "a"} {
			if err := kernel.Provide[Prompt](s, id, func(context.Context, runtime.Request) (string, error) { return id, nil }); err != nil {
				return err
			}
		}
		if execute != nil {
			if err := kernel.Provide(s, "lookup", Tool{Definition: Definition{Name: "lookup", Schema: `{"type":"object"}`}, Execute: execute}); err != nil {
				return err
			}
		}
		if model != nil {
			return kernel.Provide(s, "test", model)
		}
		return nil
	}}
	options.DefaultModel = "test"
	k, err := kernel.Start(t.Context(), Module("turn", options), m)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := k.Close(); err != nil {
			t.Error(err)
		}
		if _, ok := runtime.Lookup(k, "turn"); ok {
			t.Error("closed binding retained")
		}
	})
	r, ok := runtime.Lookup(k, "turn")
	if !ok {
		t.Fatal("no runtime")
	}
	return r.(*Loop)
}

var request = runtime.Request{SessionID: "one", Text: "input"}

func discard(runtime.Event) error                        { return nil }
func allow(context.Context, runtime.Request, Call) error { return nil }

func TestProviderToolHistory(t *testing.T) {
	count := 0
	var received []runtime.Event
	call := Call{"id", "lookup", `{"key":"k"}`}
	authorized := false
	l := start(t, Options{Authorize: func(_ context.Context, r runtime.Request, c Call) error {
		if r.Model != "test" || c != call {
			t.Fatal(r, c)
		}
		authorized = true
		return nil
	}}, func(ctx context.Context, in Input, write func(string) error) (*Call, error) {
		count++
		if !slices.Equal(in.Prompts, []string{"a", "z"}) || len(in.Tools) != 1 || in.Tools[0].Name != "lookup" {
			t.Fatal(in)
		}
		if in.Messages[0].Text != "input" {
			t.Fatal(in)
		}
		switch count {
		case 1:
			in.Messages[0].Text = "modified"
			in.Prompts[0] = "modified"
			in.Tools[0].Name = "modified"
			return &call, write("start")
		case 2:
			if len(in.Messages) != 3 || in.Messages[1].Arguments != call.Arguments || in.Messages[2].Text != "value" {
				t.Fatal(in)
			}
		case 3:
			if len(in.Messages) != 5 || in.Messages[3].Text != "ok" {
				t.Fatal(in)
			}
		default:
			if len(in.Messages) != 1 {
				t.Fatal(in)
			}
		}
		return nil, write("ok")
	}, func(ctx context.Context, id string, c Call) (string, error) {
		if !authorized || c != call || id != "one" {
			t.Fatal(id, c)
		}
		return "value", nil
	})
	if err := l.Run(t.Context(), request, func(e runtime.Event) error { received = append(received, e); return nil }); err != nil {
		t.Fatal(err)
	}
	want := []runtime.Event{{Kind: runtime.Text, Text: "start"}, {Kind: runtime.Tool, ID: "id", Name: "lookup", Status: "running"}, {Kind: runtime.Tool, ID: "id", Name: "lookup", Status: "completed"}, {Kind: runtime.Text, Text: "ok"}, {Kind: runtime.Done, Status: "end_turn"}}
	if !reflect.DeepEqual(received, want) {
		t.Fatal(received)
	}
	if err := l.Run(t.Context(), request, discard); err != nil {
		t.Fatal(err)
	}
	if err := l.Forget("one"); err != nil {
		t.Fatal(err)
	}
	if err := l.Run(t.Context(), request, discard); err != nil {
		t.Fatal(err)
	}
}

func TestRejectBeforeSideEffects(t *testing.T) {
	if err := start(t, Options{}, nil, nil).Run(t.Context(), request, discard); !errors.Is(err, ErrNoModel) {
		t.Fatal(err)
	}
	denied := errors.New("policy")
	for _, tc := range []struct {
		name string
		opts Options
		args string
		want error
	}{
		{"no policy", Options{}, "{}", ErrDenied},
		{"denied", Options{Authorize: func(context.Context, runtime.Request, Call) error { return denied }}, "{}", denied},
		{"limit", Options{MaxSteps: 1, Authorize: allow}, "{}", ErrLimit},
		{"malformed", Options{Authorize: allow}, "{", nil},
		{"scalar", Options{Authorize: allow}, "null", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := start(t, tc.opts, func(context.Context, Input, func(string) error) (*Call, error) {
				return &Call{"x", "lookup", tc.args}, nil
			}, func(context.Context, string, Call) (string, error) { t.Fatal("unexpected execution"); return "", nil })
			err := l.Run(t.Context(), request, discard)
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}

func TestRepeatedCallRetainsExecutedAction(t *testing.T) {
	executed := 0
	l := start(t, Options{Authorize: allow}, func(_ context.Context, in Input, write func(string) error) (*Call, error) {
		if in.Messages[len(in.Messages)-1].Text == "retry" {
			if len(in.Messages) != 4 || in.Messages[2].Text != "result" {
				t.Fatal(in)
			}
			return nil, nil
		}
		return &Call{"same", "lookup", "{}"}, nil
	}, func(context.Context, string, Call) (string, error) { executed++; return "result", nil })
	if err := l.Run(t.Context(), request, discard); err == nil || executed != 1 {
		t.Fatal(err, executed)
	}
	r := request
	r.Text = "retry"
	if err := l.Run(t.Context(), r, discard); err != nil {
		t.Fatal(err)
	}
}

func TestSessionExclusionAndClose(t *testing.T) {
	started := make(chan struct{}, 2)
	l := start(t, Options{}, func(ctx context.Context, in Input, write func(string) error) (*Call, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil)
	result := make(chan error, 2)
	for _, id := range []string{"one", "two"} {
		go func() { result <- l.Run(t.Context(), runtime.Request{SessionID: id}, discard) }()
		<-started
	}
	if err := l.Run(t.Context(), request, discard); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if err := l.Forget("one"); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if err := l.Run(t.Context(), request, discard); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}
func TestDeliveryErrorStopsTurn(t *testing.T) {
	interrupted := errors.New("interrupted")
	l := start(t, Options{Authorize: allow}, func(_ context.Context, in Input, write func(string) error) (*Call, error) {
		_ = write("partial")
		return &Call{"x", "lookup", "{}"}, nil
	}, func(context.Context, string, Call) (string, error) { t.Fatal("unexpected execution"); return "", nil })
	if err := l.Run(t.Context(), request, func(runtime.Event) error { return interrupted }); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
}
