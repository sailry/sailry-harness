package live

import (
	"cmp"
	"context"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/node/computer"
)

const (
	computerMirrorActiveInterval = 400 * time.Millisecond
	computerMirrorIdleInterval   = 1500 * time.Millisecond
	computerMirrorActiveWindow   = 5 * time.Second
	computerHighlightDuration    = 1200 * time.Millisecond
)

type computerPanelState struct {
	mu sync.Mutex

	screen     *computer.Screen
	mirror     *computer.Mirror
	invocation func() (computer.Invocation, error)

	unsubMirror func()
	unsubPause  func()

	visible        bool
	closed         bool
	local          bool
	enabled        bool
	captureCancel  context.CancelFunc
	listing        bool
	manualPin      bool
	lastTurnKey    string
	dismissedTurn  string
	windows        []computer.WindowInfo
	selectedID     string
	selectedApp    string
	frame          *ui.Bitmap
	frameWidth     int
	frameHeight    int
	frameError     string
	aiActive       bool
	aiPaused       bool
	lastActiveAt   time.Time
	actionPulseAt  time.Time
	highlightX     float32
	highlightY     float32
	highlightUntil time.Time
	highlightUser  bool

	pollTimer *time.Timer
}

// SetComputerLocal connects the local Node's computer-use screen gate, mirror,
// and helper invocation to this window's Computer right-sidebar panel.
func (r *Runtime) SetComputerLocal(screen *computer.Screen, mirror *computer.Mirror, inv func() (computer.Invocation, error)) {
	// Local services are offered to every window. Only a bound panel has
	// a window resource that will unsubscribe when the window closes.
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return
	}
	if st.unsubMirror != nil {
		st.unsubMirror()
		st.unsubMirror = nil
	}
	if st.unsubPause != nil {
		st.unsubPause()
		st.unsubPause = nil
	}
	st.screen = screen
	st.mirror = mirror
	st.invocation = inv
	if screen != nil {
		st.aiPaused = screen.Paused()
		st.unsubPause = screen.OnPauseChange(func(paused bool) {
			st.mu.Lock()
			st.aiPaused = paused
			st.mu.Unlock()
			r.wake()
		})
	}
	if mirror != nil {
		st.unsubMirror = mirror.Subscribe(func() {
			r.onComputerActivity(mirror.CurrentActivity())
		})
	}
	st.mu.Unlock()
	r.wake()
}

func (r *Runtime) bindPanelComputer() {
	r.computerPanel = &computerPanelState{}
	r.App.Panel.ComputerActions = &panel.ComputerActions{
		State:          r.computerPanelSnapshot,
		RefreshWindows: r.computerPanelRefreshWindows,
		SelectWindow:   r.computerPanelSelectWindow,
		ClickAt:        r.computerPanelClickAt,
		FocusWindow:    r.computerPanelFocusWindow,
		TogglePause:    r.computerPanelTogglePause,
		OpenSettings:   r.computerPanelOpenSettings,
		SetVisible:     r.computerPanelSetVisible,
	}
	r.nativeWindowResources = append(r.nativeWindowResources, nativeWindowResource{
		beforeFrame: r.computerPanelBeforeFrame,
		close:       r.closePanelComputer,
	})
}

func (r *Runtime) computerPanelBeforeFrame() {
	st := r.computerPanel
	if st == nil {
		return
	}
	local, enabled, _, _ := r.computerPanelLocalEnabled()
	st.mu.Lock()
	wasEligible := st.local && (st.enabled || st.aiActive)
	st.local = local
	st.enabled = enabled
	nowEligible := local && (enabled || st.aiActive)
	shouldResume := st.visible && !st.closed && !wasEligible && nowEligible
	if wasEligible && !nowEligible {
		st.stopCaptureLocked()
	}
	st.mu.Unlock()
	if shouldResume {
		r.scheduleComputerCapture(20 * time.Millisecond)
	}
	visible := r.App.PanelOpen && r.App.Panel.Active.Kind == panel.Computer
	r.computerPanelSetVisible(visible)
}

func (r *Runtime) closePanelComputer() {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	st.closed = true
	st.visible = false
	st.stopCaptureLocked()
	if st.unsubMirror != nil {
		st.unsubMirror()
		st.unsubMirror = nil
	}
	if st.unsubPause != nil {
		st.unsubPause()
		st.unsubPause = nil
	}
	st.mu.Unlock()
}

// The UI thread owns the bitmap. Invalidate a queued result as well as a
// capture still running, even when the panel reopens before delivery.
func (st *computerPanelState) stopCaptureLocked() {
	if st.pollTimer != nil {
		st.pollTimer.Stop()
		st.pollTimer = nil
	}
	if st.captureCancel != nil {
		st.captureCancel()
		st.captureCancel = nil
	}
	releaseAttachmentBitmap(st.frame)
	st.frame, st.frameWidth, st.frameHeight = nil, 0, 0
}

func (r *Runtime) computerPanelLocalEnabled() (local, enabled, available, needsScreenPerm bool) {
	owner := r.activeComputerOwner()
	local = owner == r
	if owner == nil {
		return false, false, false, false
	}
	cs := &owner.computerSettings
	if !cs.loaded && !cs.loading && !cs.loadFailed {
		owner.readComputerSettings()
	}
	enabled = cs.enabled.Saved
	available = cs.available
	if !cs.loaded && r.computerPanel != nil {
		r.computerPanel.mu.Lock()
		hasInv := r.computerPanel.invocation != nil
		r.computerPanel.mu.Unlock()
		if hasInv {
			available = true
			enabled = true
		}
	}
	for _, perm := range cs.permissions {
		if perm.Resource == "permission_screen_capture" && perm.Status != "permission_granted" && perm.Status != "permission_not_needed" {
			needsScreenPerm = true
			break
		}
	}
	return local, enabled, available, needsScreenPerm
}

func (r *Runtime) activeComputerOwner() *Runtime {
	if cv := r.App.Data.Find(r.App.Sidebar.Selected); cv != nil && cv.Node != "" {
		return r.runtimeFor(cv.Node)
	}
	return r
}

func (r *Runtime) computerPanelSnapshot() panel.ComputerSnapshot {
	local, enabled, available, needsScreenPerm := r.computerPanelLocalEnabled()
	st := r.computerPanel
	if st == nil {
		return panel.ComputerSnapshot{Local: local, Enabled: enabled, Available: available, NeedsScreenPermission: needsScreenPerm}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	wins := make([]panel.ComputerWindow, 0, len(st.windows))
	for _, w := range st.windows {
		wins = append(wins, panel.ComputerWindow{
			ID:        w.ID,
			App:       w.App,
			Title:     w.Title,
			Width:     int(w.Bounds.Width),
			Height:    int(w.Bounds.Height),
			Minimized: w.Minimized,
		})
	}
	return panel.ComputerSnapshot{
		Available:             available && st.invocation != nil,
		Enabled:               enabled || st.aiActive,
		Local:                 local,
		NeedsScreenPermission: needsScreenPerm,
		Windows:               wins,
		SelectedWindowID:      st.selectedID,
		SelectedApp:           st.selectedApp,
		Frame:                 st.frame,
		FrameWidth:            st.frameWidth,
		FrameHeight:           st.frameHeight,
		FrameError:            st.frameError,
		AIActive:              st.aiActive,
		AIPaused:              st.aiPaused,
		ActionPulseAt:         st.actionPulseAt,
		HighlightX:            st.highlightX,
		HighlightY:            st.highlightY,
		HighlightUntil:        st.highlightUntil,
		HighlightUser:         st.highlightUser,
	}
}

func (r *Runtime) onComputerActivity(act computer.Activity) {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return
	}
	turnKey := cmp.Or(act.TurnID, act.SessionID)
	if turnKey != "" && turnKey != st.lastTurnKey {
		st.lastTurnKey = turnKey
		st.manualPin = false
	}
	st.aiActive = act.Active
	st.lastActiveAt = time.Now()
	if act.Active {
		st.actionPulseAt = st.lastActiveAt
	}
	if !st.manualPin {
		if act.WindowID != "" && act.WindowID != st.selectedID {
			st.selectedID = act.WindowID
			if act.App != "" {
				st.selectedApp = act.App
			}
		} else if act.App != "" && !strings.EqualFold(act.App, st.selectedApp) {
			st.selectedApp = act.App
			st.selectedID = ""
		}
	}
	shouldAutoOpen := act.Active && shouldAutoOpenComputerTool(act.Tool) && turnKey != "" && st.dismissedTurn != turnKey
	needRefresh := (act.App != "" || act.WindowID != "") && !hasWindowMatchLocked(st, act.WindowID, act.App)
	visible := st.visible
	st.mu.Unlock()

	if shouldAutoOpen {
		r.enqueue(func(*ui.Context) {
			if !r.App.CanHostModulePanel() {
				return
			}
			if r.App.Page == shell.ConversationPage && act.SessionID != "" && r.App.Sidebar.Selected != act.SessionID {
				return
			}
			if !r.App.PanelOpen || r.App.Panel.Active.Kind != panel.Computer {
				r.App.RevealPanel()
				r.App.Panel.Show(panel.Tab{Kind: panel.Computer})
			}
		})
	}
	if needRefresh {
		r.computerPanelRefreshWindows()
	}
	if visible || shouldAutoOpen {
		r.scheduleComputerCapture(50 * time.Millisecond)
	}
	r.wake()
}

func shouldAutoOpenComputerTool(tool string) bool {
	switch tool {
	case "", "desktop_permissions", "desktop_version", "desktop_skills_get", "desktop_skills_list", "desktop_skills_path":
		return false
	default:
		return true
	}
}

func hasWindowMatchLocked(st *computerPanelState, windowID, app string) bool {
	if len(st.windows) == 0 {
		return false
	}
	for _, w := range st.windows {
		if windowID != "" && w.ID == windowID {
			return true
		}
		if windowID == "" && app != "" && strings.EqualFold(w.App, app) {
			return true
		}
	}
	return false
}

func (r *Runtime) computerPanelSetVisible(visible bool) {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed || st.visible == visible {
		st.mu.Unlock()
		return
	}
	wasVisible := st.visible
	st.visible = visible
	if !visible {
		st.stopCaptureLocked()
		if wasVisible && st.aiActive {
			if cur := st.mirror; cur != nil {
				act := cur.CurrentActivity()
				st.dismissedTurn = cmp.Or(act.TurnID, act.SessionID)
			}
		}
		st.mu.Unlock()
		return
	}
	st.dismissedTurn = ""
	needList := len(st.windows) == 0
	st.mu.Unlock()

	if needList {
		r.computerPanelRefreshWindows()
	}
	r.scheduleComputerCapture(20 * time.Millisecond)
}

func (r *Runtime) scheduleComputerCapture(delay time.Duration) {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed || !st.visible {
		return
	}
	if st.pollTimer != nil {
		st.pollTimer.Stop()
	}
	st.pollTimer = time.AfterFunc(delay, r.computerPanelCaptureOnce)
}

func (r *Runtime) nextComputerPollInterval() time.Duration {
	st := r.computerPanel
	if st == nil {
		return computerMirrorIdleInterval
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.aiActive || time.Since(st.lastActiveAt) < computerMirrorActiveWindow {
		return computerMirrorActiveInterval
	}
	return computerMirrorIdleInterval
}

func (r *Runtime) computerPanelRefreshWindows() {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed || st.listing || st.mirror == nil || st.invocation == nil {
		st.mu.Unlock()
		return
	}
	st.listing = true
	mirror := st.mirror
	invFn := st.invocation
	st.mu.Unlock()
	r.wake()

	if !r.async(func() {
		defer func() {
			st.mu.Lock()
			st.listing = false
			st.mu.Unlock()
			r.wake()
		}()
		inv, err := invFn()
		if err != nil {
			st.mu.Lock()
			st.frameError = err.Error()
			st.mu.Unlock()
			return
		}
		wins, err := mirror.ListWindows(r.ctx, inv)
		st.mu.Lock()
		if err != nil {
			st.frameError = err.Error()
		} else {
			st.windows = wins
			st.frameError = ""
			r.reconcileSelectedWindowLocked(st)
		}
		visible := st.visible && !st.closed
		st.mu.Unlock()
		if visible {
			r.scheduleComputerCapture(20 * time.Millisecond)
		}
	}) {
		st.mu.Lock()
		st.listing = false
		st.mu.Unlock()
	}
}

func (r *Runtime) reconcileSelectedWindowLocked(st *computerPanelState) {
	if len(st.windows) == 0 {
		return
	}
	if st.selectedID != "" {
		for _, w := range st.windows {
			if w.ID == st.selectedID {
				st.selectedApp = w.App
				return
			}
		}
	}
	if st.selectedApp != "" {
		for _, w := range st.windows {
			if strings.EqualFold(w.App, st.selectedApp) && !w.Minimized {
				st.selectedID = w.ID
				st.selectedApp = w.App
				return
			}
		}
	}
	// Default to the first visible non-Sailry window if available.
	for _, w := range st.windows {
		if !w.Minimized && !strings.Contains(strings.ToLower(w.App), "sailry") {
			st.selectedID = w.ID
			st.selectedApp = w.App
			return
		}
	}
	w := st.windows[0]
	st.selectedID = w.ID
	st.selectedApp = w.App
}

func (r *Runtime) computerPanelSelectWindow(windowID string) {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	st.selectedID = windowID
	st.manualPin = true
	st.frameError = ""
	for _, w := range st.windows {
		if w.ID == windowID {
			st.selectedApp = w.App
			break
		}
	}
	st.lastActiveAt = time.Now()
	st.mu.Unlock()
	r.wake()
	r.scheduleComputerCapture(10 * time.Millisecond)
}

func (r *Runtime) computerPanelCaptureOnce() {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed || !st.visible || st.captureCancel != nil || st.mirror == nil || st.invocation == nil || !st.local || (!st.enabled && !st.aiActive) {
		st.mu.Unlock()
		return
	}
	winID, app := st.selectedID, st.selectedApp
	if winID == "" && app == "" {
		st.mu.Unlock()
		r.computerPanelRefreshWindows()
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	st.captureCancel = cancel
	mirror := st.mirror
	invFn := st.invocation
	st.mu.Unlock()

	if !r.async(func() {
		var frame computer.Frame
		inv, err := invFn()
		if err == nil && ctx.Err() == nil {
			frame, err = mirror.CaptureWindow(ctx, inv, winID, app)
		}
		if ctx.Err() != nil {
			return
		}
		// Close waits for workers on the UI thread, so the worker must
		// never wait for that thread to accept its frame.
		r.enqueue(func(*ui.Context) {
			st.mu.Lock()
			if ctx.Err() != nil {
				st.mu.Unlock()
				return
			}
			cancel()
			st.captureCancel = nil
			if winID != st.selectedID || app != st.selectedApp {
				st.mu.Unlock()
				r.scheduleComputerCapture(10 * time.Millisecond)
				return
			}
			if err != nil {
				st.frameError = err.Error()
			} else if frame.Image != nil {
				st.frameError = ""
				st.frameWidth, st.frameHeight = frame.Width, frame.Height
				if st.frame == nil {
					st.frame = ui.NewBitmap(frame.Image)
				} else {
					st.frame.Update(frame.Image)
				}
			}
			st.mu.Unlock()
			r.scheduleComputerCapture(r.nextComputerPollInterval())
		})
	}) {
		cancel()
		st.mu.Lock()
		st.captureCancel = nil
		st.mu.Unlock()
	}
}

func (r *Runtime) selectedComputerWindowLocked(st *computerPanelState) (computer.WindowInfo, bool) {
	for _, w := range st.windows {
		if w.ID == st.selectedID {
			return w, true
		}
	}
	return computer.WindowInfo{}, false
}

func (r *Runtime) computerPanelClickAt(normX, normY float64) {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed || st.mirror == nil || st.invocation == nil {
		st.mu.Unlock()
		return
	}
	win, ok := r.selectedComputerWindowLocked(st)
	if !ok {
		st.mu.Unlock()
		return
	}
	st.highlightX = float32(normX)
	st.highlightY = float32(normY)
	st.highlightUntil = time.Now().Add(computerHighlightDuration)
	st.highlightUser = true
	st.lastActiveAt = time.Now()
	st.actionPulseAt = st.lastActiveAt
	mirror := st.mirror
	invFn := st.invocation
	st.mu.Unlock()
	r.wake()

	r.async(func() {
		inv, err := invFn()
		if err != nil {
			r.Report(err)
			return
		}
		// Refresh window bounds before clicking so moved windows stay accurate.
		if wins, listErr := mirror.ListWindows(r.ctx, inv); listErr == nil {
			for _, fresh := range wins {
				if fresh.ID == win.ID {
					win = fresh
					break
				}
			}
			st.mu.Lock()
			st.windows = wins
			st.mu.Unlock()
		}
		if err := mirror.ClickWindow(r.ctx, inv, win, normX, normY); err != nil {
			r.Report(err)
			return
		}
		r.scheduleComputerCapture(120 * time.Millisecond)
	})
}

func (r *Runtime) computerPanelFocusWindow() {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed || st.mirror == nil || st.invocation == nil {
		st.mu.Unlock()
		return
	}
	winID, app := st.selectedID, st.selectedApp
	mirror := st.mirror
	invFn := st.invocation
	st.mu.Unlock()
	if winID == "" && app == "" {
		return
	}

	r.async(func() {
		inv, err := invFn()
		if err != nil {
			r.Report(err)
			return
		}
		if err := mirror.FocusWindow(r.ctx, inv, winID, app); err != nil {
			r.Report(err)
		}
	})
}

func (r *Runtime) computerPanelTogglePause() {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	screen := st.screen
	st.mu.Unlock()
	if screen == nil {
		return
	}
	screen.SetPaused(!screen.Paused())
	r.wake()
}

func (r *Runtime) computerPanelOpenSettings() {
	r.App.Navigate(shell.SettingsPage)
	r.App.Settings.Open(settings.Computer)
	r.wake()
}
