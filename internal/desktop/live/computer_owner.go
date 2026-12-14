//go:build !sailry_no_computer

package live

import (
	"context"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/node/computer"
)

type computerTarget struct {
	id, app, turn, dismissed string
	pinned, gone             bool
}

func (r *Runtime) computerSession() string {
	a := r.App
	if a.Page != shell.ConversationPage || a.Sidebar == nil || a.Sidebar.Selected == "" || a.PanelOwner() != a.Sidebar.Selected || r.activeComputerOwner() != r {
		return ""
	}
	return a.Sidebar.Selected
}

// Only small selection records survive a switch. A bitmap, catalog, input
// callback or helper request must never move with the shared panel host.
func (r *Runtime) syncComputerOwner() {
	st := r.computerPanel
	owner := r.computerSession()
	st.mu.Lock()
	if st.closed || st.owner == owner {
		st.mu.Unlock()
		return
	}
	if st.owner != "" && (st.selectedID != "" || st.selectedApp != "" || st.dismissedTurn != "" || st.windowGone) {
		if st.saved == nil {
			st.saved = make(map[string]computerTarget)
		}
		if len(st.saved) >= 128 {
			for id := range st.saved {
				if id != owner {
					delete(st.saved, id)
					break
				}
			}
		}
		st.saved[st.owner] = computerTarget{st.selectedID, st.selectedApp, st.lastTurnKey, st.dismissedTurn, st.manualPin, st.windowGone}
	}
	st.stopCaptureLocked()
	st.owner, st.visible, st.aiActive = owner, false, false
	st.windows, st.windowChoices = nil, nil
	target := st.saved[owner]
	delete(st.saved, owner)
	st.selectedID, st.selectedApp = target.id, target.app
	st.manualPin, st.windowGone = target.pinned, target.gone
	st.lastTurnKey, st.dismissedTurn = target.turn, target.dismissed
	st.frameError, st.frameID, st.frameApp = "", "", ""
	st.lastActiveAt, st.actionPulseAt, st.highlightUntil = time.Time{}, time.Time{}, time.Time{}
	st.highlightX, st.highlightY, st.highlightUser = 0, 0, false
	mirror := st.mirror
	st.mu.Unlock()
	r.App.Panel.ComputerView = panel.ComputerCanvasView{}
	if act := mirror.SessionActivity(owner); act.Active {
		r.applyComputerActivity(act, false)
	}
}

// Mirror callbacks run off-thread. Resolve the selected conversation only
// on the UI thread, including when a switch overtook a queued notification.
func (r *Runtime) syncComputerActivity(mirror *computer.Mirror) {
	st := r.computerPanel
	st.mu.Lock()
	valid := !st.closed && st.mirror == mirror
	st.mu.Unlock()
	if !valid {
		return
	}
	r.syncComputerOwner()
	act := mirror.SessionActivity(st.owner)
	if act.SessionID == "" {
		st.mu.Lock()
		st.aiActive = false
		st.mu.Unlock()
		return
	}
	r.applyComputerActivity(act, true)
}

func (r *Runtime) currentComputerTarget(generation uint64) bool {
	owner := r.computerSession()
	st := r.computerPanel
	st.mu.Lock()
	defer st.mu.Unlock()
	return owner != "" && owner == st.owner && generation == st.generation && st.canInteractLocked()
}

func (st *computerPanelState) canInteractLocked() bool {
	return st.visible && !st.closed && st.local && (st.enabled || st.aiActive) && st.invocation != nil && st.mirror != nil
}

func (st *computerPanelState) contextLocked(parent context.Context) context.Context {
	if st.targetCtx == nil {
		st.targetCtx, st.cancelTarget = context.WithCancel(parent)
	}
	return st.targetCtx
}
