//go:build !sailry_no_computer

package live

import (
	"context"
	"errors"
	"fmt"
	"image"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/computer"
)

func TestComputerPanelSessionIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app := shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
		app.Page, app.Sidebar.Selected = shell.ConversationPage, "healthy"
		r := &Runtime{ctx: t.Context(), App: app}
		r.bindPanelComputer()
		defer r.closeNativeWindow()
		r.computerSettings.loaded = true
		var mirror computer.Mirror
		blocked := false
		release := make(chan struct{})
		r.SetComputerLocal(nil, &mirror, func() (computer.Invocation, error) {
			if blocked {
				<-release
				return computer.Invocation{}, errors.New("late helper")
			}
			return computer.Invocation{}, nil
		})
		drain := func() {
			synctest.Wait()
			queue := r.queue
			r.queue = nil
			for _, apply := range queue {
				apply(nil)
			}
		}
		r.syncComputerOwner()
		st := r.computerPanel
		st.local, st.enabled, st.visible = true, true, true
		st.setWindowsLocked([]computer.WindowInfo{{ID: "one", App: "Healthy"}})
		r.computerPanelSelectWindow("one")
		st.capture = func(context.Context, computer.Invocation, string, string, computer.CaptureKey) (computer.Frame, error) {
			return computer.Frame{Image: image.NewRGBA(image.Rect(0, 0, 8, 8)), Width: 8, Height: 8}, nil
		}
		mirror.RecordActivity(computer.Activity{SessionID: "dot", TurnID: "d", Tool: "desktop_click", App: "sailry-dot-desktop", WindowID: "two", Active: true})
		drain()
		if st.selectedID != "one" || st.selectedApp != "Healthy" || !st.manualPin || st.aiActive || app.PanelOpen {
			t.Fatal("background activity stole the current panel")
		}
		r.computerPanelCaptureOnce()
		drain()
		snap := r.computerPanelSnapshot()
		if snap.Frame == nil || !r.currentComputerTarget(snap.Generation) {
			t.Fatal("missing live frame")
		}
		r.computerPanelCaptureOnce()
		synctest.Wait()
		if len(r.queue) != 1 {
			t.Fatal("expected a queued frame")
		}
		blocked = true
		r.computerPanelRefreshWindows()
		synctest.Wait()
		pending := st.targetCtx
		app.Sidebar.Selected = "dot"
		if r.currentComputerTarget(snap.Generation) || r.computerPanelSnapshot().Frame != nil {
			t.Fatal("old callback or frame still valid during navigation")
		}
		r.syncComputerOwner()
		if pending.Err() == nil || st.frame != nil || st.selectedID != "two" || st.manualPin || st.listing || len(st.windows) > 0 {
			t.Fatal("owner change retained stale resources")
		}
		close(release)
		drain()
		if st.frameError != "" || st.frame != nil || st.selectedApp != "sailry-dot-desktop" {
			t.Fatal("late catalog or frame crossed sessions")
		}
		app.Sidebar.Selected = "healthy"
		r.syncComputerOwner()
		st.visible = true
		if st.selectedID != "one" || !st.manualPin || r.currentComputerTarget(snap.Generation) || st.aiActive {
			t.Fatal("return failed to restore pin or revived stale input")
		}
		app.Page = shell.SettingsPage
		r.syncComputerOwner()
		if st.owner != "" || st.visible || st.selectedApp != "" {
			t.Fatal("settings inherited a session")
		}
		app.Page = shell.ConversationPage
		for i := range 4096 {
			app.Sidebar.Selected = fmt.Sprint(i)
			r.syncComputerOwner()
			st.selectedID = "fixture"
		}
		time.Sleep(time.Second)
		if len(st.saved) > 128 || st.pollTimer != nil || st.captureCancel != nil || st.targetCtx != nil || st.frame != nil {
			t.Fatal("unbounded parked resources")
		}
	})
}

func TestComputerPanelDoesNotGuessWindow(t *testing.T) {
	r := &Runtime{}
	st := &computerPanelState{}
	st.setWindowsLocked([]computer.WindowInfo{{ID: "one", App: "Browser"}, {ID: "two", App: "Browser"}})
	for _, app := range []string{"", "Browser"} {
		st.selectedApp = app
		r.reconcileSelectedWindowLocked(st)
		if st.selectedID != "" {
			t.Fatalf("auto-picked %q", st.selectedID)
		}
	}
	st.setWindowsLocked(st.windows[:1])
	r.reconcileSelectedWindowLocked(st)
	if st.selectedID != "one" {
		t.Fatal("unique named window not resolved")
	}
}
