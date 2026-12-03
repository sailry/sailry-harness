package computer

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestScreenLeasesQueueByTurnAndRelabelWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var screen Screen
		first, second, third := screen.Task("A #1"), screen.Task("B #2"), screen.Task("C #3")
		current, err := first.Acquire(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		type queued struct {
			owner    chan string
			admitted chan func()
		}
		start := func(task *ScreenTask) queued {
			q := queued{make(chan string, 8), make(chan func(), 1)}
			go func() {
				done, err := task.Acquire(t.Context(), func(label string) func() {
					q.owner <- label
					return func() { q.owner <- "" }
				})
				if err != nil {
					t.Error(err)
					return
				}
				q.admitted <- done
			}()
			if got := <-q.owner; got != "A #1" {
				t.Fatal(got)
			}
			return q
		}
		b, c := start(second), start(third)
		// The elapsed minute does not expire an operation still using the screen.
		time.Sleep(2 * time.Minute)
		select {
		case <-b.admitted:
			t.Fatal("a live operation lost its screen")
		default:
		}
		current()
		more, err := first.Acquire(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		first.Finish()
		select {
		case <-b.admitted:
			t.Fatal("settlement admitted a turn before the transport drained")
		default:
		}
		more()
		bDone := <-b.admitted
		if got := <-b.owner; got != "" {
			t.Fatal(got)
		}
		if got := <-c.owner; got != "" {
			t.Fatal(got)
		}
		if got := <-c.owner; got != "B #2" {
			t.Fatal(got)
		}
		bDone()
		time.Sleep(screenIdle - time.Nanosecond)
		select {
		case <-c.admitted:
			t.Fatal("idle timer released too soon")
		default:
		}
		time.Sleep(time.Nanosecond)
		cDone := <-c.admitted
		cDone()
		third.Finish()
	})
}

func TestScreenTimeoutCancellationAndTurnSettlement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var screen Screen
		first, second := screen.Task("first"), screen.Task("other")
		release, err := first.Acquire(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := second.Acquire(t.Context(), nil); !errors.Is(err, ErrScreenTimeout) {
			t.Fatalf("timeout: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		if _, err := second.Acquire(ctx, func(string) func() { cancel(); return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
		canceled := make(chan error, 1)
		go func() {
			_, err := second.Acquire(t.Context(), func(string) func() { second.Finish(); return nil })
			canceled <- err
		}()
		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Fatalf("settled waiter: %v", err)
		}
		release()
		first.Finish()
		third := screen.Task("next")
		done, err := third.Acquire(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		done()
		third.Finish()
	})
}
