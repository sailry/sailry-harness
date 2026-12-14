package kernel

import (
	"errors"
	"slices"
	"testing"
)

func TestApplyPublishesCompleteGenerations(t *testing.T) {
	var m Manager
	defer m.Close()
	var closed []string
	makeModule := func(id string, deps ...string) Module {
		return Module{ID: id, Requires: deps, Boot: func(s *Scope) error {
			s.Defer(func() error { closed = append(closed, id); return nil })
			return nil
		}}
	}
	failure := errors.New("bad configuration")
	catalog := []Module{makeModule("ui", "runtime"), makeModule("runtime"), makeModule("unused", "missing"), {ID: "broken", Boot: func(*Scope) error { return failure }}, makeModule("other")}
	for _, name := range []string{"ui", "unused", "broken"} {
		applied, err := m.Apply(t.Context(), catalog, name)
		if applied != (name == "ui") || applied != (err == nil) || name == "broken" && !errors.Is(err, failure) {
			t.Fatalf("%s: %v %v", name, applied, err)
		}
	}
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- m.Use(func(k *Kit) error {
			if info := k.Inspect(); len(info) != 2 || info[0].ID != "runtime" || info[1].ID != "ui" {
				return errors.New("wrong selection")
			}
			close(started)
			<-k.ctx.Done()
			if len(closed) > 0 {
				return errors.New("released active kit")
			}
			close(release)
			return nil
		})
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	}
	if ok, err := m.Apply(t.Context(), catalog, "other"); !ok || err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-release
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(closed, []string{"ui", "runtime", "other"}) {
		t.Fatal(closed)
	}
	if m.Use(nil) != ErrInactive {
		t.Fatal("lease after close")
	}
	if ok, err := m.Apply(t.Context(), catalog, "ui"); ok || !errors.Is(err, ErrInactive) {
		t.Fatal("reopened")
	}
}
