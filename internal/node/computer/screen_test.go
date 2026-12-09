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

func TestScreenPauseResumeAndCancel(t *testing.T) {
	var screen Screen
	var observed []bool
	unsub := screen.OnPauseChange(func(p bool) { observed = append(observed, p) })
	defer unsub()

	screen.Pause()
	if !screen.Paused() {
		t.Fatal("expected screen to be paused")
	}

	task := screen.Task("paused-task")
	acquired := make(chan func(), 1)
	go func() {
		done, err := task.Acquire(t.Context(), nil)
		if err != nil {
			t.Errorf("unexpected acquire error: %v", err)
			return
		}
		acquired <- done
	}()

	select {
	case <-acquired:
		t.Fatal("acquire succeeded while screen was paused")
	case <-time.After(25 * time.Millisecond):
	}

	// Canceling while paused must abort promptly.
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := screen.Task("cancelled").Acquire(cancelCtx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled while paused, got %v", err)
	}

	screen.Resume()
	if screen.Paused() {
		t.Fatal("expected screen to be resumed")
	}
	select {
	case done := <-acquired:
		done()
		task.Finish()
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for paused acquire to resume")
	}
	if len(observed) != 2 || !observed[0] || observed[1] {
		t.Fatalf("pause listener events = %v, want [true false]", observed)
	}
}

func TestScreenQueuedWaiterSurvivesPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var screen Screen
		taskA := screen.Task("turn-a")
		relA, err := taskA.Acquire(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		taskC := screen.Task("turn-c")
		taskB := screen.Task("turn-b")
		gotC := make(chan func(), 1)
		gotB := make(chan error, 1)
		go func() {
			rel, err := taskC.Acquire(t.Context(), nil)
			if err != nil {
				t.Errorf("turn C acquire failed: %v", err)
				return
			}
			gotC <- rel
		}()
		synctest.Wait()
		go func() {
			rel, err := taskB.Acquire(t.Context(), nil)
			if err == nil {
				rel()
				taskB.Finish()
			}
			gotB <- err
		}()
		synctest.Wait()
		// A finishes -> C is granted; pause before C finishes so owner becomes nil while paused.
		relA()
		taskA.Finish()
		relC := <-gotC
		screen.Pause()
		relC()
		taskC.Finish()
		synctest.Wait()
		select {
		case err := <-gotB:
			t.Fatalf("turn B should wait while paused, got early result: %v", err)
		default:
		}
		screen.Resume()
		if err := <-gotB; err != nil {
			t.Fatalf("turn B should be granted after resume, got: %v", err)
		}
	})
}
