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

// Screen is shared by all users and turns on a Node. Admission is FIFO between
// turns. Calls from the owning turn may reuse it until settlement or idle expiry.
type Screen struct {
	mu             sync.Mutex
	owner          *ScreenTask
	active         int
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
		if screen.owner == nil && len(screen.queue) > 0 {
			screen.advance()
		}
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

type screenWaiter struct {
	task    *ScreenTask
	ctx     context.Context
	ready   chan struct{}
	changed chan struct{}
	granted bool
}

// ScreenTask has the lifetime of one captured computer tool set for a turn.
type ScreenTask struct {
	screen *Screen
	label  string
	closed bool          // guarded by screen.mu
	doneCh chan struct{} // closed under screen.mu when task.closed becomes true
}

func (screen *Screen) Task(label string) *ScreenTask {
	return &ScreenTask{screen: screen, label: label, doneCh: make(chan struct{})}
}

// Acquire returns the release for this operation. notify scopes a transient
// conversation notice to the time actually spent waiting for another turn.
func (task *ScreenTask) Acquire(ctx context.Context, notify func(string) func()) (func(), error) {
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
	if screen.owner == nil || screen.owner == task {
		screen.activate(task)
		screen.mu.Unlock()
		return sync.OnceFunc(task.done), nil
	}
	wait, cancel := context.WithTimeoutCause(ctx, screenWait, ErrScreenTimeout)
	defer cancel()
	w := &screenWaiter{task: task, ctx: wait, ready: make(chan struct{}), changed: make(chan struct{}, 1)}
	screen.queue = append(screen.queue, w)
	label := screen.owner.label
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
			if w.granted || task.closed || (screen.owner == nil && !screen.paused) {
				screen.mu.Unlock()
				break waiting
			}
			label = ""
			if screen.owner != nil {
				label = screen.owner.label
			}
			screen.mu.Unlock()
		}
	}
	screen.mu.Lock()
	if !w.granted {
		screen.queue = slices.DeleteFunc(screen.queue, func(item *screenWaiter) bool { return item == w })
		screen.mu.Unlock()
		if err := context.Cause(wait); err != nil {
			return nil, err
		}
		return nil, context.Canceled
	}
	closed := task.closed
	screen.mu.Unlock()
	if closed {
		task.done()
		return nil, context.Canceled
	}
	if err := context.Cause(wait); err != nil {
		task.done()
		return nil, err
	}
	return sync.OnceFunc(task.done), nil
}

// activate and advance run under the screen mutex.
func (screen *Screen) activate(task *ScreenTask) {
	if screen.idle != nil {
		screen.idle.Stop()
		screen.idle = nil
	}
	screen.owner = task
	screen.active++
}

func (screen *Screen) advance() {
	screen.owner = nil
	if screen.paused {
		return
	}
	screen.queue = slices.DeleteFunc(screen.queue, func(w *screenWaiter) bool {
		switch {
		case w.task.closed || w.ctx.Err() != nil:
		case screen.owner == nil || screen.owner == w.task:
			screen.activate(w.task)
			w.granted = true
		default:
			select {
			case w.changed <- struct{}{}:
			default:
			}
			return false
		}
		close(w.ready)
		return true
	})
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
		if task.doneCh != nil {
			close(task.doneCh)
		}
	}
	if screen.owner == task {
		if screen.active == 0 {
			if screen.idle != nil {
				screen.idle.Stop()
				screen.idle = nil
			}
			screen.advance()
		}
		return
	}
	screen.queue = slices.DeleteFunc(screen.queue, func(w *screenWaiter) bool {
		if w.task != task {
			return false
		}
		close(w.ready)
		return true
	})
}
