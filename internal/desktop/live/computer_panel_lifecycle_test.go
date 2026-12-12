package live

import (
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
