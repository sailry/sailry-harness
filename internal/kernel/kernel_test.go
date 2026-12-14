package kernel

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidateBeforeRegister(t *testing.T) {
	for _, tt := range []struct {
		modules []Module
		part    string
	}{
		{[]Module{{ID: "one"}, {ID: "one"}}, "duplicate"},
		{[]Module{{ID: "one", Requires: []string{"unknown"}}}, "unknown"},
		{[]Module{{ID: "a", Requires: []string{"b"}}, {ID: "b", Requires: []string{"a"}}}, "a -> b -> a"},
		{[]Module{{ID: " "}}, "invalid"},
	} {
		tt.modules[0].Register = func(*Scope) error { t.Fatal("register before validation"); return nil }
		if _, err := Start(t.Context(), tt.modules...); err == nil || !strings.Contains(err.Error(), tt.part) {
			t.Fatal(err)
		}
	}
}
func TestOrderAndRollback(t *testing.T) {
	var log []string
	failure, release := errors.New("boot"), errors.New("cleanup")
	makeModule := func(id string, requires ...string) Module {
		return Module{ID: id, Requires: requires, Register: func(s *Scope) error {
			log = append(log, "register "+id)
			s.Defer(func() error { log = append(log, "release "+id); return nil })
			return Provide(s, id, id)
		}, Boot: func(s *Scope) error {
			if got := Names[string](s.Kit()); !slices.Equal(got, []string{"a", "b"}) {
				t.Fatal(got)
			}
			if err := Provide(s, "late", 1); err == nil {
				t.Fatal("accepted late registration")
			}
			log = append(log, "boot "+id)
			s.Defer(func() error {
				if s.Context().Err() == nil {
					t.Fatal("not canceled")
				}
				log = append(log, "close "+id)
				return release
			})
			if id == "a" {
				return failure
			}
			return nil
		}}
	}
	_, err := Start(t.Context(), makeModule("a", "b"), makeModule("b"))
	if !errors.Is(err, failure) || !errors.Is(err, release) {
		t.Fatal(err)
	}
	if want := []string{"register b", "register a", "boot b", "boot a", "close a", "release a", "close b", "release b"}; !slices.Equal(log, want) {
		t.Fatal(log)
	}
}
func TestHandlersAndScopedEvents(t *testing.T) {
	var received []int
	m := Module{ID: "math", Register: func(s *Scope) error {
		if err := Handle(s, "double", func(_ context.Context, i int) (int, error) { return 2 * i, nil }); err != nil {
			return err
		}
		if err := Provide(s, "double", 5); err != nil {
			return err
		}
		if err := Provide(s, "double", 6); err == nil {
			t.Fatal("duplicate value")
		}
		if err := On(s, "notify", func(_ context.Context, v int) error { received = append(received, v); return nil }); err != nil {
			return err
		}
		if err := On(s, "notify", func(context.Context, int) error { return nil }); err == nil {
			t.Fatal("duplicate listener")
		}
		return nil
	}}
	k, err := Start(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if got, err := Request[int, int](t.Context(), k, "double", 42); err != nil || got != 84 {
		t.Fatal(got, err)
	}
	if _, err := Request[int, string](t.Context(), k, "double", 42); !errors.Is(err, ErrNoHandler) {
		t.Fatal(err)
	}
	if err := k.Events().Emit(t.Context(), "notify", "bad"); err == nil {
		t.Fatal("accepted wrong type")
	}
	if err := k.Events().Emit(t.Context(), "notify", 123); err != nil {
		t.Fatal(err)
	}
	if err := k.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Request[int, int](t.Context(), k, "double", 42); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := k.Events().Emit(t.Context(), "notify", 456); err != nil || !slices.Equal(received, []int{123}) {
		t.Fatal(received, err)
	}
}

func TestDrainBeforeCleanup(t *testing.T) {
	entered := make(chan struct{})
	var calls atomic.Int32
	k, err := Start(t.Context(), Module{ID: "worker", Register: func(s *Scope) error {
		s.Defer(func() error {
			if calls.Add(1) != 2 {
				return errors.New("listener still running")
			}
			return nil
		})
		return On(s, "work", func(ctx context.Context, _ int) error {
			close(entered)
			<-ctx.Done()
			calls.Add(1)
			return ctx.Err()
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- k.Events().Emit(t.Context(), "work", 1) }()
	<-entered
	if err := k.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := k.Close(); err != nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
}

func TestValidateFrozenGraphBeforeBoot(t *testing.T) {
	failure := errors.New("missing backend")
	var closed bool
	a := Module{ID: "a", Register: func(s *Scope) error {
		s.Defer(func() error { closed = true; return nil })
		return Provide(s, "source", "sensitive value")
	}, Boot: func(*Scope) error { t.Fatal("boot before validation"); return nil }}
	b := Module{ID: "b", Requires: []string{"a"}, Validate: func(k *Kit) error {
		info := k.Inspect()
		if len(info) != 2 || !slices.Equal(info[0].Provides, []Contribution{{"string", "source"}}) {
			t.Fatal(info)
		}
		info[1].Requires[0] = "corrupt"
		if k.Inspect()[1].Requires[0] != "a" {
			t.Fatal("exposed mutable dependencies")
		}
		return failure
	}}
	if _, err := Start(t.Context(), b, a); !errors.Is(err, failure) || !closed {
		t.Fatal(err, closed)
	}
}
