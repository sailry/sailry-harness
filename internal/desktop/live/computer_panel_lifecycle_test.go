//go:build !sailry_no_computer

package live

import (
	"context"
	"errors"
	"image"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/node/computer"
)

func TestComputerLocalRequiresBoundPanel(t *testing.T) {
	var screen computer.Screen
	var mirror computer.Mirror
	var wakes atomic.Int32
	for range 64 {
		r := &Runtime{invalidate: func() { wakes.Add(1) }}
		r.SetComputerLocal(&screen, &mirror, nil)
		r.closeNativeWindow()
	}
	wakes.Store(0)
	screen.SetPaused(true)
	mirror.RecordActivity(computer.Activity{})
	if got := wakes.Load(); got != 0 {
		t.Fatalf("64 windows without the module retained %d callbacks", got)
	}
}

func TestComputerPanelSlowHelperCadence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &Runtime{ctx: t.Context(), App: &shell.App{Panel: &panel.State{}}}
		r.bindPanelComputer()
		defer r.closeNativeWindow()
		r.SetComputerLocal(nil, &computer.Mirror{}, func() (computer.Invocation, error) { return computer.Invocation{}, nil })
		st := r.computerPanel
		st.local, st.enabled, st.visible, st.selectedID = true, true, true, "window"
		var calls int
		st.capture = func(context.Context, computer.Invocation, string, string, computer.CaptureKey) (computer.Frame, error) {
			calls++
			if calls <= 2 {
				time.Sleep(time.Second)
			}
			if calls == 1 {
				return computer.Frame{Image: image.NewRGBA(image.Rect(0, 0, 8, 8)), Width: 8, Height: 8}, nil
			}
			return computer.Frame{Unchanged: true}, nil
		}
		st.aiActive = true
		r.computerPanelCaptureOnce()
		time.Sleep(time.Second)
		synctest.Wait()
		r.queue[0](nil)
		if got := time.Until(st.pollDue); got != 100*time.Millisecond {
			t.Fatalf("slow changed active frame delay = %v", got)
		}
		st.aiActive = false
		time.Sleep(1100 * time.Millisecond)
		synctest.Wait()
		if got := time.Until(st.pollDue); got != 2500*time.Millisecond || calls != 2 {
			t.Fatalf("static idle delay = %v, calls = %d", got, calls)
		}
		if got := st.nextPollLocked(5*time.Second, true); got != 2*computerMirrorIdleInterval {
			t.Fatalf("unbounded delay = %v", got)
		}
		r.scheduleComputerCapture(50 * time.Millisecond)
		time.Sleep(50 * time.Millisecond)
		synctest.Wait()
		if calls != 3 {
			t.Fatal("explicit activity did not preempt the idle delay")
		}
	})
}

func TestComputerPanelUnchangedCaptureKeepsPendingWake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var wakes, captures atomic.Int32
		r := &Runtime{ctx: t.Context(), App: &shell.App{Panel: &panel.State{}}, invalidate: func() { wakes.Add(1) }}
		r.bindPanelComputer()
		r.SetComputerLocal(nil, &computer.Mirror{}, func() (computer.Invocation, error) { return computer.Invocation{}, nil })
		defer r.closeNativeWindow()
		st := r.computerPanel
		st.local, st.enabled, st.visible, st.selectedID = true, true, true, "window"
		started, release := make(chan struct{}), make(chan struct{})
		st.capture = func(context.Context, computer.Invocation, string, string, computer.CaptureKey) (computer.Frame, error) {
			if captures.Add(1) == 1 {
				close(started)
				<-release
				return computer.Frame{Unchanged: true}, nil
			}
			return computer.Frame{Image: image.NewRGBA(image.Rect(0, 0, 8, 8)), Width: 8, Height: 8}, nil
		}
		wakes.Store(0)
		r.computerPanelCaptureOnce()
		<-started
		r.scheduleComputerCapture(time.Millisecond)
		r.scheduleComputerCapture(time.Hour)
		synctest.Wait()
		close(release)
		synctest.Wait()
		if wakes.Load() != 0 || len(r.queue) != 0 || captures.Load() != 1 {
			t.Fatal("unchanged capture woke the UI or started an overlapping capture")
		}
		time.Sleep(2 * time.Millisecond)
		synctest.Wait()
		if wakes.Load() != 1 || len(r.queue) != 1 || captures.Load() != 2 {
			t.Fatal("pending wake was lost or duplicated")
		}
		r.queue[0](nil)
		if st.frame == nil || st.frameWidth != 8 {
			t.Fatal("changed frame was not presented")
		}
		st.setWindowsLocked([]computer.WindowInfo{{ID: "window"}, {ID: "other", App: "Notes"}})
		frame, generation := st.frame, st.generation
		r.computerPanelSelectWindow("removed")
		if st.selectedID != "window" || st.frame != frame || st.generation != generation {
			t.Fatal("stale menu selection displaced the current target")
		}
		r.computerPanelSelectWindow("other")
		if st.selectedID != "other" || st.selectedApp != "Notes" || st.generation == generation || st.frame != nil || st.frameKey != (computer.CaptureKey{}) {
			t.Fatal("retained old target on selection")
		}
	})
}

func TestComputerPanelReleasesFrameAndCancelsCapture(t *testing.T) {
	r := &Runtime{ctx: t.Context(), App: &shell.App{Panel: &panel.State{}}}
	r.bindPanelComputer()
	var screen computer.Screen
	var mirror computer.Mirror
	started, release := make(chan struct{}), make(chan struct{})
	r.SetComputerLocal(&screen, &mirror, func() (computer.Invocation, error) {
		close(started)
		<-release
		return computer.Invocation{}, errors.New("late capture")
	})
	st := r.computerPanel
	st.local, st.enabled, st.visible, st.selectedID = true, true, true, "window"
	frame := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 160, 100)))
	frame.Update(image.NewRGBA(image.Rect(0, 0, 160, 100)))
	st.frame, st.frameWidth, st.frameHeight = frame, 160, 100
	r.scheduleComputerCapture(time.Hour)
	r.computerPanelCaptureOnce()
	<-started
	r.computerPanelSetVisible(false)
	close(release)
	r.workers.Wait()
	if w, h := frame.Size(); w != 0 || h != 0 || st.frame != nil || st.frameWidth != 0 || st.frameHeight != 0 || st.pollTimer != nil {
		t.Fatalf("hidden panel retained bitmap %dx%d or polling timer", w, h)
	}
	if len(r.queue) != 0 || st.frameError != "" {
		t.Fatal("hidden panel received a cancelled capture")
	}
	screen.SetPaused(true)
	if !st.aiPaused {
		t.Fatal("bound panel lost the pause subscription")
	}
	r.closeNativeWindow()
	screen.SetPaused(false)
	mirror.RecordActivity(computer.Activity{Active: true})
	if !st.aiPaused || st.aiActive || st.unsubMirror != nil || st.unsubPause != nil {
		t.Fatal("closed panel retained local subscriptions")
	}
}

func TestComputerPanelRefreshInvalidatesOldSelection(t *testing.T) {
	for _, wins := range [][]computer.WindowInfo{nil, {{ID: "other", App: "Store"}}, {{ID: "old", App: "Mail"}}} {
		r := &Runtime{}
		st := &computerPanelState{selectedID: "old", selectedApp: "Store", manualPin: true}
		st.setWindowsLocked([]computer.WindowInfo{{ID: "old", App: "Store"}})
		previous := st.windowChoices
		st.setWindowsLocked(wins)
		r.reconcileSelectedWindowLocked(st)
		if !st.windowGone || st.selectedID != "" || st.selectedApp != "" || previous[0].App != "Store" || previous[0].ID != "old" {
			t.Fatal("a changed catalog should invalidate the target without changing previous snapshots")
		}
	}
}

func TestComputerPanelMissingWindowStopsCaptureUntilSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &Runtime{ctx: t.Context(), App: &shell.App{Panel: &panel.State{}}}
		r.bindPanelComputer()
		defer r.closeNativeWindow()
		st := r.computerPanel
		st.local, st.enabled, st.visible = true, true, true
		st.selectedID, st.selectedApp = "old", "Store"
		st.frame = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 20, 20)))
		st.frameID, st.frameApp = st.selectedID, st.selectedApp
		var calls atomic.Int32
		r.SetComputerLocal(nil, &computer.Mirror{}, func() (computer.Invocation, error) {
			calls.Add(1)
			return computer.Invocation{}, computer.ErrWindowNotFound
		})
		r.computerPanelCaptureOnce()
		synctest.Wait()
		if len(r.queue) != 1 {
			t.Fatalf("expected one capture delivery, got %d", len(r.queue))
		}
		r.queue[0](nil)
		synctest.Wait()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if !st.windowGone || st.frame != nil || st.selectedID != "" || st.selectedApp != "" || calls.Load() != 2 {
			t.Fatalf("stale target retained or retried: id=%q, calls=%d", st.selectedID, calls.Load())
		}
		st.windows = []computer.WindowInfo{{ID: "other", App: "Store"}}
		r.reconcileSelectedWindowLocked(st)
		r.computerPanelCaptureOnce()
		synctest.Wait()
		if st.selectedID != "" || calls.Load() != 2 {
			t.Fatal("refresh silently selected a different window or restarted polling")
		}
		r.computerPanelSelectWindow("other")
		if st.windowGone || st.selectedID != "other" || st.frameError != "" || st.pollTimer == nil {
			t.Fatal("explicit selection failed to resume the preview")
		}
	})
}

func TestComputerPanelCaptureReopensWithoutStaleDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &Runtime{ctx: t.Context(), App: &shell.App{Panel: &panel.State{}}}
		r.bindPanelComputer()
		defer r.closeNativeWindow()
		st := r.computerPanel
		st.local, st.enabled, st.selectedID = true, true, "window"
		st.windows = []computer.WindowInfo{{ID: "window"}}
		var mirror computer.Mirror
		r.SetComputerLocal(nil, &mirror, func() (computer.Invocation, error) {
			return computer.Invocation{}, errors.New("capture failed")
		})
		capture := func() func(*ui.Context) {
			t.Helper()
			r.computerPanelSetVisible(true)
			time.Sleep(30 * time.Millisecond)
			synctest.Wait()
			if len(r.queue) != 1 {
				t.Fatalf("queued captures after opening panel = %d", len(r.queue))
			}
			apply := r.queue[0]
			r.queue = nil
			return apply
		}
		first := capture()
		r.computerPanelSetVisible(false)
		second := capture()
		first(nil)
		if st.frameError != "" || st.captureCancel == nil {
			t.Fatal("old frame interfered with the reopened panel")
		}
		second(nil)
		if st.frameError != "capture failed" || st.captureCancel != nil || st.pollTimer == nil {
			t.Fatal("reopened panel did not resume capture")
		}
	})
}
