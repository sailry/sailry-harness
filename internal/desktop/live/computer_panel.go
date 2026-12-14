//go:build !sailry_no_computer

package live

import (
	"cmp"
	"context"
	"errors"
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

	owner          string
	saved          map[string]computerTarget
	generation     uint64
	targetCtx      context.Context
	cancelTarget   context.CancelFunc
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
	windowChoices  []panel.ComputerWindow
	selectedID     string
	selectedApp    string
	frame          *ui.Bitmap
	frameKey       computer.CaptureKey
	frameWidth     int
	frameHeight    int
	frameError     string
	windowGone     bool
	frameID        string
	frameApp       string
	aiActive       bool
	aiPaused       bool
	lastActiveAt   time.Time
	actionPulseAt  time.Time
	highlightX     float32
	highlightY     float32
	highlightUntil time.Time
	highlightUser  bool

	// Keep the earliest requested poll, even when an action completes
	// during capture. Only one helper can run at a time.
	pollTimer *time.Timer
	pollDue   time.Time
	capture   func(context.Context, computer.Invocation, string, string, computer.CaptureKey) (computer.Frame, error)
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
	st.capture = mirror.CaptureWindowSince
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
			r.enqueue(func(*ui.Context) { r.syncComputerActivity(mirror) })
		})
	}
	st.mu.Unlock()
	r.wake()
}

func (r *Runtime) bindPanelComputer() {
	r.computerPanel = &computerPanelState{}
	r.App.Panel.ComputerActions = &panel.ComputerActions{
		State:          r.computerPanelSnapshot,
		Current:        r.currentComputerTarget,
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
	r.syncComputerOwner()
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
	visible := st.owner != "" && r.App.PanelOpen && r.App.Panel.Active.Kind == panel.Computer && r.App.PanelHostOwnsTab(r.App.CapturePanelHost(st.owner), panel.Tab{Kind: panel.Computer})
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
	st.windows, st.windowChoices, st.saved = nil, nil, nil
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
	st.generation++
	if st.cancelTarget != nil {
		st.cancelTarget()
		st.targetCtx, st.cancelTarget = nil, nil
	}
	st.listing = false
	st.pollDue = time.Time{}
	if st.pollTimer != nil {
		st.pollTimer.Stop()
		st.pollTimer = nil
	}
	if st.captureCancel != nil {
		st.captureCancel()
		st.captureCancel = nil
	}
	st.clearFrameLocked()
}

func (st *computerPanelState) clearFrameLocked() {
	st.frameKey = computer.CaptureKey{}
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
	if r.App.Data == nil || r.App.Sidebar == nil {
		return nil
	}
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
	owner := r.computerSession()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.owner == "" || st.owner != owner || !local || st.closed {
		return panel.ComputerSnapshot{Local: local}
	}
	if st.frame != nil && (st.frameID != st.selectedID || st.frameApp != st.selectedApp) {
		st.clearFrameLocked()
	}
	return panel.ComputerSnapshot{
		Generation:            st.generation,
		Available:             available && st.invocation != nil,
		Enabled:               enabled || st.aiActive,
		Local:                 local,
		NeedsScreenPermission: needsScreenPerm,
		Windows:               st.windowChoices,
		SelectedWindowID:      st.selectedID,
		SelectedApp:           st.selectedApp,
		Frame:                 st.frame,
		FrameWidth:            st.frameWidth,
		FrameHeight:           st.frameHeight,
		FrameError:            st.frameError,
		WindowGone:            st.windowGone,
		Listing:               st.listing,
		AIActive:              st.aiActive,
		AIPaused:              st.aiPaused,
		ActionPulseAt:         st.actionPulseAt,
		HighlightX:            st.highlightX,
		HighlightY:            st.highlightY,
		HighlightUntil:        st.highlightUntil,
		HighlightUser:         st.highlightUser,
	}
}

func (r *Runtime) applyComputerActivity(act computer.Activity, allowOpen bool) {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.closed || st.owner == "" || st.owner != act.SessionID {
		st.mu.Unlock()
		return
	}
	oldID, oldApp := st.selectedID, st.selectedApp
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
	if !st.manualPin && (!st.windowGone || act.Active) {
		if act.WindowID != "" && act.WindowID != st.selectedID {
			st.windowGone, st.frameError = false, ""
			st.selectedID, st.selectedApp = act.WindowID, act.App
			if w, ok := r.selectedComputerWindowLocked(st); ok && st.selectedApp == "" {
				st.selectedApp = w.App
			}
		} else if act.WindowID == "" && act.App != "" && !strings.EqualFold(act.App, st.selectedApp) {
			st.windowGone, st.frameError = false, ""
			st.selectedApp = act.App
			st.selectedID = ""
			r.reconcileSelectedWindowLocked(st)
		}
	}
	if oldID != st.selectedID || oldApp != st.selectedApp {
		st.stopCaptureLocked()
	}
	shouldAutoOpen := allowOpen && act.Active && shouldAutoOpenComputerTool(act.Tool) && turnKey != "" && st.dismissedTurn != turnKey
	needRefresh := (act.App != "" || act.WindowID != "") && !hasWindowMatchLocked(st, act.WindowID, act.App)
	visible := st.visible
	st.mu.Unlock()

	if shouldAutoOpen {
		if r.App.CanHostModulePanel() && r.computerSession() == act.SessionID && !visible {
			r.App.OpenScopedPanel(r.App.CapturePanelHost(act.SessionID), func(p *panel.State) { p.Show(panel.Tab{Kind: panel.Computer}) })
		}
	}
	if needRefresh && visible {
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
		if windowID != "" && w.ID == windowID && (app == "" || strings.EqualFold(w.App, app)) {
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
			st.dismissedTurn = st.lastTurnKey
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
	due := time.Now().Add(delay)
	if st.pollDue.IsZero() || due.Before(st.pollDue) {
		st.pollDue = due
	} else if st.pollTimer != nil {
		return
	}
	if st.captureCancel != nil {
		return // Completion arms the earliest pending poll.
	}
	if st.pollTimer != nil {
		st.pollTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Until(st.pollDue), func() {
		st.mu.Lock()
		if st.pollTimer != timer {
			st.mu.Unlock()
			return
		}
		r.startComputerCaptureLocked(st)
	})
	st.pollTimer = timer
}

// A slow helper may already have spent the whole active interval on a
// changed frame. Keep a short gap rather than adding another full interval.
// Conversely, let a slow, unchanged idle target rest for up to one extra
// interval. Explicit activity always preempts this delay via pollDue.
func (st *computerPanelState) nextPollLocked(elapsed time.Duration, unchanged bool) time.Duration {
	if st.aiActive || time.Since(st.lastActiveAt) < computerMirrorActiveWindow {
		if unchanged {
			return computerMirrorActiveInterval
		}
		return max(computerMirrorActiveInterval/4, computerMirrorActiveInterval-elapsed)
	}
	if unchanged && elapsed > computerMirrorActiveInterval {
		return computerMirrorIdleInterval + min(elapsed, computerMirrorIdleInterval)
	}
	return computerMirrorIdleInterval
}

// Snapshots for the tab title, busy indicator and canvas share one immutable
// projection. Rebuild only when a fresh window catalog arrives.
func (st *computerPanelState) setWindowsLocked(wins []computer.WindowInfo) {
	st.windows = wins
	st.windowChoices = make([]panel.ComputerWindow, len(wins))
	for i, w := range wins {
		st.windowChoices[i] = panel.ComputerWindow{
			ID: w.ID, App: w.App, Title: w.Title, Minimized: w.Minimized,
			Width: int(w.Bounds.Width), Height: int(w.Bounds.Height),
		}
	}
}

func (r *Runtime) computerPanelRefreshWindows() {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.listing || !st.canInteractLocked() {
		st.mu.Unlock()
		return
	}
	st.listing = true
	ctx := st.contextLocked(r.ctx)
	requestedID, requestedApp := st.selectedID, st.selectedApp
	mirror := st.mirror
	invFn := st.invocation
	st.mu.Unlock()
	r.wake()

	if !r.async(func() {
		defer func() {
			st.mu.Lock()
			if ctx.Err() == nil {
				st.listing = false
			}
			st.mu.Unlock()
			r.wake()
		}()
		inv, err := invFn()
		var wins []computer.WindowInfo
		if err == nil && ctx.Err() == nil {
			wins, err = mirror.ListWindows(ctx, inv)
		}
		st.mu.Lock()
		if ctx.Err() != nil {
			st.mu.Unlock()
			return
		}
		if err != nil {
			st.frameError = err.Error()
		} else {
			st.setWindowsLocked(wins)
			if st.selectedID == requestedID && st.selectedApp == requestedApp {
				st.frameError = ""
				r.reconcileSelectedWindowLocked(st)
			}
		}
		resume := st.visible && !st.closed && st.selectedID != "" && hasWindowMatchLocked(st, st.selectedID, st.selectedApp)
		st.mu.Unlock()
		if resume {
			r.scheduleComputerCapture(20 * time.Millisecond)
		}
	}) {
		st.mu.Lock()
		if ctx.Err() == nil {
			st.listing = false
		}
		st.mu.Unlock()
	}
}

func (r *Runtime) reconcileSelectedWindowLocked(st *computerPanelState) {
	// Refreshing the list must not silently switch to another window when
	// the selected target closes, even if the same app has more windows.
	if st.windowGone {
		return
	}
	if st.selectedID != "" {
		for _, w := range st.windows {
			if w.ID == st.selectedID && (st.selectedApp == "" || strings.EqualFold(st.selectedApp, w.App)) {
				st.selectedApp = w.App
				return
			}
		}
		st.selectedID, st.selectedApp, st.windowGone = "", "", true
		return
	}
	if len(st.windows) == 0 {
		return
	}
	// Never guess a target from the first OS window or an ambiguous app.
	if st.selectedApp == "" {
		return
	}
	var match *computer.WindowInfo
	for i := range st.windows {
		w := &st.windows[i]
		if strings.EqualFold(w.App, st.selectedApp) && !w.Minimized {
			if match != nil {
				return
			}
			match = w
		}
	}
	if match != nil {
		st.selectedID, st.selectedApp = match.ID, match.App
	}
}

func (r *Runtime) computerPanelSelectWindow(windowID string) {
	st := r.computerPanel
	if st == nil {
		return
	}
	st.mu.Lock()
	if !st.canInteractLocked() || windowID == "" || !hasWindowMatchLocked(st, windowID, "") {
		st.mu.Unlock()
		return
	}
	st.stopCaptureLocked()
	st.selectedID = windowID
	st.selectedApp = ""
	st.windowGone = false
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
	r.startComputerCaptureLocked(st)
}

// startComputerCaptureLocked consumes the timer under the lock and unlocks
// before invoking the helper. A replaced timer cannot start a stale capture.
func (r *Runtime) startComputerCaptureLocked(st *computerPanelState) {
	if st.pollTimer != nil {
		st.pollTimer.Stop()
		st.pollTimer = nil
	}
	st.pollDue = time.Time{}
	if st.closed || !st.visible || st.captureCancel != nil || st.mirror == nil || st.invocation == nil || !st.local || (!st.enabled && !st.aiActive) {
		st.mu.Unlock()
		return
	}
	winID, app := st.selectedID, st.selectedApp
	if winID == "" || st.listing || st.owner != "" && !hasWindowMatchLocked(st, winID, app) {
		// An empty list is a valid result, not a reason to spawn another
		// list-windows process every 20 ms. Refresh on activity or request.
		st.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	st.captureCancel = cancel
	previous := st.frameKey
	capture := st.capture
	invFn := st.invocation
	st.mu.Unlock()

	if !r.async(func() {
		var frame computer.Frame
		started := time.Now()
		inv, err := invFn()
		if err == nil && ctx.Err() == nil {
			frame, err = capture(ctx, inv, winID, app, previous)
		}
		if ctx.Err() != nil {
			return
		}
		elapsed := time.Since(started)
		// An identical frame needs neither the UI queue nor a redraw.
		if err == nil && frame.Unchanged {
			st.mu.Lock()
			if ctx.Err() != nil {
				st.mu.Unlock()
				return
			}
			cancel()
			st.captureCancel = nil
			delay := st.nextPollLocked(elapsed, true)
			if st.frameKey != previous || winID != st.selectedID || app != st.selectedApp {
				delay = 10 * time.Millisecond
			}
			st.mu.Unlock()
			r.scheduleComputerCapture(delay)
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
				elapsed = 0 // Do not accelerate retries on failure.
				st.frameError = err.Error()
				st.stopCaptureLocked()
				if errors.Is(err, computer.ErrWindowNotFound) {
					st.selectedID, st.selectedApp, st.windowGone = "", "", true
					st.mu.Unlock()
					r.computerPanelRefreshWindows()
					return
				}
			} else if frame.Image != nil {
				st.frameError = ""
				st.frameKey = frame.Key
				st.frameID, st.frameApp = winID, app
				st.frameWidth, st.frameHeight = frame.Width, frame.Height
				if st.frame == nil {
					st.frame = ui.NewBitmap(frame.Image)
				} else {
					st.frame.Update(frame.Image)
				}
			}
			delay := st.nextPollLocked(elapsed, false)
			st.mu.Unlock()
			r.scheduleComputerCapture(delay)
		})
	}) {
		st.mu.Lock()
		if ctx.Err() == nil {
			st.captureCancel = nil
		}
		cancel()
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
	if !st.canInteractLocked() {
		st.mu.Unlock()
		return
	}
	win, ok := r.selectedComputerWindowLocked(st)
	if !ok || st.frame == nil || st.frameID != win.ID || st.frameApp != st.selectedApp {
		st.mu.Unlock()
		return
	}
	st.highlightX = float32(normX)
	st.highlightY = float32(normY)
	st.highlightUntil = time.Now().Add(computerHighlightDuration)
	st.highlightUser = true
	st.lastActiveAt = time.Now()
	st.actionPulseAt = st.lastActiveAt
	ctx := st.contextLocked(r.ctx)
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
		if ctx.Err() != nil {
			return
		}
		wins, listErr := mirror.ListWindows(ctx, inv)
		if ctx.Err() != nil {
			return
		}
		if listErr != nil {
			r.Report(listErr)
			return
		}
		st.mu.Lock()
		if ctx.Err() != nil || !st.canInteractLocked() || st.selectedID != win.ID || st.frame == nil || st.frameID != win.ID || st.frameApp != win.App {
			st.mu.Unlock()
			return
		}
		st.setWindowsLocked(wins)
		fresh, found := r.selectedComputerWindowLocked(st)
		if !found || fresh.App != win.App || fresh.Minimized {
			st.selectedID, st.selectedApp, st.windowGone = "", "", true
			st.mu.Unlock()
			r.wake()
			return
		}
		win = fresh
		st.mu.Unlock()
		if err := mirror.ClickWindow(ctx, inv, win, normX, normY); err != nil && ctx.Err() == nil {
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
	if !st.canInteractLocked() {
		st.mu.Unlock()
		return
	}
	winID, app := st.selectedID, st.selectedApp
	if winID == "" || st.listing || !hasWindowMatchLocked(st, winID, app) {
		st.mu.Unlock()
		return
	}
	ctx := st.contextLocked(r.ctx)
	mirror := st.mirror
	invFn := st.invocation
	st.mu.Unlock()
	r.async(func() {
		inv, err := invFn()
		if err != nil {
			r.Report(err)
			return
		}
		if ctx.Err() != nil {
			return
		}
		if err := mirror.FocusWindow(ctx, inv, winID, app); err != nil && ctx.Err() == nil {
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
