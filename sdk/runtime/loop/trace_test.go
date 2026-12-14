package loop

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/sdk/runtime"
)

func TestTraceOwnershipAndAuthorization(t *testing.T) {
	for _, deny := range []bool{true, false} {
		calls := 0
		model := func(_ context.Context, _ Input, emit func(string) error) (*Call, error) {
			calls++
			if calls == 1 {
				return &Call{ID: "private", Name: "lookup", Arguments: "{}"}, nil
			}
			return nil, emit("private")
		}
		l := start(t, Options{Authorize: func(context.Context, runtime.Request, Call) error {
			if deny {
				return errors.New("private")
			}
			return nil
		}}, model, func(context.Context, string, Call) (string, error) { return "private", nil })
		var phases []string
		err := runtime.TraceTurn(t.Context(), l, "turn", "id", request, func(runtime.Event) error { return nil }, func(s runtime.Step) {
			if s.Turn != "id" || s.Elapsed < 0 || s.Failed != (deny && (s.Phase == "turn" || s.Phase == "authorize")) {
				t.Fatalf("bad step %+v", s)
			}
			phases = append(phases, s.Phase+"-"+s.Owner)
		})
		want := []string{"select-turn", "prompt-fixture", "prompt-fixture", "catalog-turn", "model-fixture", "authorize-turn"}
		if !deny {
			want = append(want, "deliver-turn", "tool-fixture", "deliver-turn", "deliver-turn", "model-fixture", "deliver-turn")
		}
		want = append(want, "turn-turn")
		if !reflect.DeepEqual(phases, want) || errors.Is(err, ErrDenied) != deny || !deny && err != nil {
			t.Fatalf("trace %q, err %v", phases, err)
		}
	}
}
