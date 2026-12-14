package computer

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

const (
	screenIdle = time.Minute
	screenWait = 10 * time.Minute
)

var ErrScreenTimeout = errors.New("timed out after 10 minutes waiting for the executor screen")

// Screen is shared by all users and turns on a Node. Operations queue in
// conflict order; a request for an unrelated window can bypass a blocked one.
// Whole-turn reservations retain their original exclusive, idle-expiring gate.
type Screen struct {
	mu             sync.Mutex
	owner          *ScreenTask
	active         int // operations on the whole-turn reservation
	running        []*screenWaiter
	idle           *time.Timer
	queue          []*screenWaiter
	paused         bool
	pauseCh        chan struct{}
	nextListener   uint64
	pauseListeners map[uint64]func(bool)
}

// Pause blocks subsequent computer-use acquisitions until Resume is called.
func (screen *Screen) Pause() { screen.SetPaused(true) }

// Resume unblocks any computer-use acquisitions waiting while paused.
func (screen *Screen) Resume() { screen.SetPaused(false) }

// Paused reports whether computer-use acquisitions are currently paused.
func (screen *Screen) Paused() bool {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	return screen.paused
}

// SetPaused toggles the pause gate and notifies listeners on state change.
func (screen *Screen) SetPaused(paused bool) {
	screen.mu.Lock()
	if screen.paused == paused {
		screen.mu.Unlock()
		return
	}
	screen.paused = paused
	if paused {
		screen.pauseCh = make(chan struct{})
	} else {
		if screen.pauseCh != nil {
			close(screen.pauseCh)
			screen.pauseCh = nil
		}
		screen.advance()
	}
	listeners := make([]func(bool), 0, len(screen.pauseListeners))
	for _, fn := range screen.pauseListeners {
		listeners = append(listeners, fn)
	}
	screen.mu.Unlock()
	for _, fn := range listeners {
		fn(paused)
	}
}

// OnPauseChange registers a callback invoked whenever the pause state changes.
func (screen *Screen) OnPauseChange(fn func(bool)) func() {
	if fn == nil {
		return func() {}
	}
	screen.mu.Lock()
	if screen.pauseListeners == nil {
		screen.pauseListeners = map[uint64]func(bool){}
	}
	screen.nextListener++
	id := screen.nextListener
	screen.pauseListeners[id] = fn
	screen.mu.Unlock()
	return func() {
		screen.mu.Lock()
		delete(screen.pauseListeners, id)
		screen.mu.Unlock()
	}
}

// Zero means a single exclusive operation. Never infer a window from a
// display name or the last session to use the screen.
type screenAccess struct {
	window  string
	read    bool
	reserve bool
}

func (a screenAccess) conflicts(b screenAccess) bool {
	if a.window == "" || b.window == "" {
		return true
	}
	return a.window == b.window && !(a.read && b.read)
}

// Bound simultaneous helper calls (particularly large image replies).
const maxScreenCalls = 8

type screenWaiter struct {
	access  screenAccess
	blocker string
	task    *ScreenTask
	ctx     context.Context
	ready   chan struct{}
	changed chan struct{}
	granted bool
}

// ScreenTask has the lifetime of one captured computer tool set for a turn.
type ScreenTask struct {
	screen  *Screen
	label   string
	windows windowInventory // guarded by screen.mu
	closed  bool            // guarded by screen.mu
	doneCh  chan struct{}   // closed under screen.mu when task.closed becomes true
}

func (screen *Screen) Task(label string) *ScreenTask {
	return &ScreenTask{screen: screen, label: label, doneCh: make(chan struct{})}
}

// Acquire returns the release for this operation. notify scopes a transient
// conversation notice to the time actually spent waiting for another turn.
func (task *ScreenTask) Acquire(ctx context.Context, notify func(string) func()) (func(), error) {
	return task.acquire(ctx, screenAccess{reserve: true}, notify)
}

func (task *ScreenTask) acquire(ctx context.Context, access screenAccess, notify func(string) func()) (func(), error) {
	screen := task.screen
	for {
		screen.mu.Lock()
		if task.closed || ctx.Err() != nil {
			screen.mu.Unlock()
			return nil, context.Canceled
		}
		if !screen.paused {
			break
		}
		ch := screen.pauseCh
		doneCh := task.doneCh
		screen.mu.Unlock()
		select {
		case <-ch:
		case <-doneCh:
			return nil, context.Canceled
		case <-ctx.Done():
			return nil, context.Canceled
		}
	}
	w := &screenWaiter{task: task, access: access}
	w.checkWindow()
	if blocker := screen.blockedBy(w, screen.queue); blocker == nil {
		screen.grant(w)
		screen.mu.Unlock()
		return sync.OnceFunc(w.release), nil
	} else {
		w.blocker = blocker.label
	}
	wait, cancel := context.WithTimeoutCause(ctx, screenWait, ErrScreenTimeout)
	defer cancel()
	w.ctx, w.ready, w.changed = wait, make(chan struct{}), make(chan struct{}, 1)
	screen.queue = append(screen.queue, w)
	label := w.blocker
	screen.mu.Unlock()
	var hide func()
	defer func() {
		if hide != nil {
			hide()
		}
	}()
waiting:
	for {
		if notify != nil && label != "" {
			hide = notify(label)
		}
		select {
		case <-w.ready:
			break waiting
		case <-wait.Done():
			break waiting
		case <-w.changed:
			if hide != nil {
				hide()
				hide = nil
			}
			screen.mu.Lock()
			if w.granted || task.closed {
				screen.mu.Unlock()
				break waiting
			}
			label = w.blocker
			screen.mu.Unlock()
		}
	}
	screen.mu.Lock()
	if !w.granted {
		screen.queue = slices.DeleteFunc(screen.queue, func(item *screenWaiter) bool { return item == w })
		screen.advance()
		screen.mu.Unlock()
		if err := context.Cause(wait); err != nil {
			return nil, err
		}
		return nil, context.Canceled
	}
	closed := task.closed
	screen.mu.Unlock()
	if closed {
		w.release()
		return nil, context.Canceled
	}
	if err := context.Cause(wait); err != nil {
		w.release()
		return nil, err
	}
	return sync.OnceFunc(w.release), nil
}

// All scheduler decisions run under screen.mu. A queued exclusive call is a
// fence: later readers must not keep it waiting indefinitely.
func (screen *Screen) blockedBy(w *screenWaiter, earlier []*screenWaiter) *ScreenTask {
	if screen.owner != nil {
		if w.access.reserve && screen.owner == w.task {
			return nil
		}
		return screen.owner
	}
	for _, active := range screen.running {
		if active.access.conflicts(w.access) {
			return active.task
		}
	}
	if len(screen.running) >= maxScreenCalls {
		return screen.running[0].task
	}
	for _, queued := range earlier {
		if queued.access.conflicts(w.access) {
			return queued.task
		}
	}
	return nil
}

func (screen *Screen) grant(w *screenWaiter) {
	w.granted = true
	if w.access.reserve {
		screen.activate(w.task)
	} else {
		screen.running = append(screen.running, w)
	}
}

func (w *screenWaiter) release() {
	if w.access.reserve {
		w.task.done()
		return
	}
	screen := w.task.screen
	screen.mu.Lock()
	screen.running = slices.DeleteFunc(screen.running, func(item *screenWaiter) bool { return item == w })
	screen.advance()
	screen.mu.Unlock()
}

func (screen *Screen) activate(task *ScreenTask) {
	if screen.idle != nil {
		screen.idle.Stop()
		screen.idle = nil
	}
	screen.owner = task
	screen.active++
}

// A queued observation may outlive its inventory. Downgrade before each
// admission decision so expired targets become exclusive in queue order.
func (w *screenWaiter) checkWindow() {
	if id := w.access.window; id != "" && (!w.task.windows.ids[id] || !time.Now().Before(w.task.windows.until)) {
		w.access = screenAccess{}
	}
}

func (screen *Screen) advance() {
	pending := screen.queue[:0]
	for _, w := range screen.queue {
		if w.task.closed || w.ctx.Err() != nil {
			close(w.ready)
			continue
		}
		w.checkWindow()
		blocker := screen.blockedBy(w, pending)
		if !screen.paused && blocker == nil {
			screen.grant(w)
			close(w.ready)
			continue
		}
		label := ""
		if blocker != nil && !screen.paused {
			label = blocker.label
		}
		if w.blocker != label {
			w.blocker = label
			select {
			case w.changed <- struct{}{}:
			default:
			}
		}
		pending = append(pending, w)
	}
	clear(screen.queue[len(pending):])
	screen.queue = pending
}

func (task *ScreenTask) done() {
	screen := task.screen
	screen.mu.Lock()
	defer screen.mu.Unlock()
	screen.active--
	if screen.active != 0 {
		return
	}
	if task.closed {
		screen.owner = nil
		screen.advance()
		return
	}
	// A stopped timer may already be waiting for the mutex. Only the latest
	// idle period can release this turn's screen.
	var timer *time.Timer
	timer = time.AfterFunc(screenIdle, func() {
		screen.mu.Lock()
		defer screen.mu.Unlock()
		if screen.idle == timer {
			screen.idle = nil
			screen.owner = nil
			screen.advance()
		}
	})
	screen.idle = timer
}

// Finish relinquishes a settled turn. An interrupted MCP call can outlive
// its caller, so the next turn waits for the transport to finish that call.
func (task *ScreenTask) Finish() {
	screen := task.screen
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if !task.closed {
		task.closed = true
		task.windows = windowInventory{}
		if task.doneCh != nil {
			close(task.doneCh)
		}
	}
	if screen.owner == task && screen.active == 0 {
		if screen.idle != nil {
			screen.idle.Stop()
			screen.idle = nil
		}
		screen.owner = nil
	}
	screen.advance()
}
